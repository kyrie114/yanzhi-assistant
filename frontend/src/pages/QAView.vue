<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';
import {
  activateQAChatModel,
  confirmPreference,
  createQASession,
  deletePreference,
  deleteQASession,
  getQASession,
  listDocuments,
  listKBs,
  listPreferences,
  listQAChatModels,
  listQASessions,
  listTags,
  getSuggestedQuestions,
  patchQASession,
  putTurnFeedback,
  resumeQATurnStream,
  startQATurnStream,
  stopQASession,
} from '../api/endpoints';
import { ApiError } from '../api/http';
import type { ChatModelOption, Doc, FeedbackReason, KB, ModelProtocol, QAFeedback, QAScope, QASession, RetrievalItem, Tag, UserPreference } from '../api/types';
import CitationList from '../components/CitationList.vue';
import UserAvatarMenu from '../components/UserAvatarMenu.vue';
import QATurnCard from '../components/qa/QATurnCard.vue';
import { useAuth } from '../auth';
import { preferenceKindLabel } from '../lib/preferences';
import { parseSSE } from '../lib/sse';
import { useTheme } from '../lib/theme';
import {
  applyEvent,
  createInitialTurnState,
  failTurnState,
  type ProgressStage,
  type TurnState,
} from '../lib/turn';

const route = useRoute();
const router = useRouter();
const { emailVerified } = useAuth();
const { isDark, toggleTheme } = useTheme();
const inspectorOpen = ref(true);

const chatModels = ref<ChatModelOption[]>([]);
const modelMenuOpen = ref(false);
const switchingModel = ref(false);
const modelMenuWrap = ref<HTMLElement | null>(null);

const activeChatModel = computed(
  () => chatModels.value.find((m) => m.isActive) ?? chatModels.value[0] ?? null,
);

function protocolBadgeLabel(protocol: ModelProtocol): string {
  switch (protocol) {
    case 'anthropic':
      return 'Anthropic';
    case 'gemini':
      return 'Gemini';
    case 'ollama':
      return 'Ollama';
    default:
      return 'OpenAI';
  }
}

async function refreshChatModels(): Promise<void> {
  try {
    chatModels.value = await listQAChatModels();
  } catch {
    // Non-blocking fallback when connected to backends without /api/v1/qa/models
  }
}

async function onSelectChatModel(model: ChatModelOption): Promise<void> {
  if (model.isActive || switchingModel.value || isStreaming.value) {
    modelMenuOpen.value = false;
    return;
  }
  switchingModel.value = true;
  askError.value = '';
  try {
    const activated = await activateQAChatModel(model.id);
    chatModels.value = chatModels.value.map((item) => ({
      ...item,
      isActive: item.id === activated.id,
    }));
    modelMenuOpen.value = false;
  } catch (err) {
    askError.value = err instanceof ApiError ? err.message : '切换模型失败，请稍后重试';
  } finally {
    switchingModel.value = false;
  }
}

function onDocMouseDown(e: MouseEvent): void {
  if (!modelMenuOpen.value) return;
  const target = e.target as Node | null;
  if (modelMenuWrap.value && target && !modelMenuWrap.value.contains(target)) {
    modelMenuOpen.value = false;
  }
}

function onDocEscape(e: KeyboardEvent): void {
  if (e.key === 'Escape' && modelMenuOpen.value) {
    modelMenuOpen.value = false;
  }
}

function compactRelativeTime(iso: string): string {
  const ts = Date.parse(iso);
  if (Number.isNaN(ts)) return '';
  const diffMin = Math.floor((Date.now() - ts) / 60000);
  if (diffMin < 1) return '刚刚';
  if (diffMin < 60) return `${diffMin}m`;
  const diffHr = Math.floor(diffMin / 60);
  if (diffHr < 24) return `${diffHr}h`;
  return `${Math.floor(diffHr / 24)}d`;
}

function toggleScopeId(list: string[], id: string): string[] {
  return list.includes(id) ? list.filter((item) => item !== id) : [...list, id];
}

function onKeyShortcut(e: KeyboardEvent): void {
  if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'n' && !isStreaming.value) {
    e.preventDefault();
    void onCreateSession();
  }
}

const sessionIdParam = computed(() => {
  const raw = route.params.sessionId;
  return typeof raw === 'string' && raw ? raw : null;
});

const sessions = ref<QASession[]>([]);
const activeSession = ref<QASession | null>(null);
const kbs = ref<KB[]>([]);
const tags = ref<Tag[]>([]);
const allDocs = ref<Doc[]>([]);

const sidebarError = ref('');
const sessionError = ref('');
const askError = ref('');

const renamingId = ref<string | null>(null);
const renameText = ref('');
const deletingId = ref<string | null>(null);
const creatingSession = ref(false);

type ScopeType = QAScope['type'];
const scopeType = ref<ScopeType>('all');
const selectedKbId = ref('');
const selectedTagIds = ref<string[]>([]);
const selectedDocIds = ref<string[]>([]);

const questionInput = ref('');
const questionEl = ref<HTMLTextAreaElement | null>(null);
const threadEl = ref<HTMLElement | null>(null);
const webSearch = ref(false);
const suggestions = ref<string[]>([]);
const suggestionsUnsupported = ref(false);
const askedQuestion = ref('');

const FALLBACK_STARTERS = [
  { title: '梳理核心观点与方法', prompt: '请总结当前知识库文献的核心研究方法与主要结论，并标明页码依据。' },
  { title: '对比不同实验结果', prompt: '对比所选资料中的实验设计与评估指标差异。' },
  { title: '定位术语与关键定义', prompt: '检索文献中关于关键概念的定义并给出原始出处。' },
  { title: '检查方法局限性', prompt: '汇总所选论文中作者提到的局限性与未来改进方向。' },
];

interface LiveTurnView {
  question: string;
  state: TurnState;
}

const liveTurn = ref<LiveTurnView | null>(null);
const showRetrieval = ref(true);
const retrievalHistory = ref<Record<string, RetrievalItem[]>>({});
const stopping = ref(false);
const feedbackSavingTurnId = ref<string | null>(null);
const downEditingTurnId = ref<string | null>(null);
const feedbackError = ref('');
const feedbackErrorTurnId = ref<string | null>(null);
const pendingPreferences = ref<UserPreference[]>([]);
const prefActingId = ref<string | null>(null);

async function refreshPendingPreferences(): Promise<void> {
  try {
    const list = await listPreferences();
    pendingPreferences.value = list.filter((p) => p.status === 'pending');
  } catch {
    // Non-blocking in QA workspace
  }
}

async function onConfirmPendingPref(id: string): Promise<void> {
  prefActingId.value = id;
  try {
    await confirmPreference(id);
    pendingPreferences.value = pendingPreferences.value.filter((p) => p.id !== id);
  } finally {
    prefActingId.value = null;
  }
}

async function onDismissPendingPref(id: string): Promise<void> {
  prefActingId.value = id;
  try {
    await deletePreference(id);
    pendingPreferences.value = pendingPreferences.value.filter((p) => p.id !== id);
  } finally {
    prefActingId.value = null;
  }
}

let streamController: AbortController | null = null;

const isStreaming = computed(() => liveTurn.value?.state.phase === 'streaming');

const STAGE_LABELS: Readonly<Record<ProgressStage, string>> = {
  rewrite: '正在改写问题…',
  search: '正在检索资料…',
  graph: '正在补充知识图谱…',
  generate: '正在生成回答…',
};

const stageText = computed(() => {
  const st = liveTurn.value?.state.stage;
  return st ? STAGE_LABELS[st] : '正在准备检索…';
});

const readyDocs = computed(() => allDocs.value.filter((d) => d.status === '已完成'));

const activeKbName = computed(() => {
  if (scopeType.value === 'kb' && selectedKbId.value) {
    return kbs.value.find((k) => k.id === selectedKbId.value)?.name ?? '指定知识库';
  }
  if (scopeType.value === 'tags') return '按标签检索';
  if (scopeType.value === 'documents') return '按资料检索';
  return '全部课程资料';
});

const latestRetrievalItems = computed<RetrievalItem[]>(() => {
  if (liveTurn.value?.state.retrieval.length) return liveTurn.value.state.retrieval;
  const turns = activeSession.value?.turns ?? [];
  for (let i = turns.length - 1; i >= 0; i -= 1) {
    const t = turns[i];
    if (t && retrievalHistory.value[t.id]?.length) {
      return retrievalHistory.value[t.id] ?? [];
    }
  }
  return [];
});

const inspectorDocs = computed(() => {
  if (scopeType.value === 'kb' && selectedKbId.value) {
    return readyDocs.value.filter((d) => d.kbId === selectedKbId.value);
  }
  return readyDocs.value;
});

const suggestScope = computed(() => {
  if (scopeType.value === 'kb' && selectedKbId.value) {
    return { kind: 'kb' as const, id: selectedKbId.value };
  }
  const onlyDoc = selectedDocIds.value[0];
  if (scopeType.value === 'documents' && selectedDocIds.value.length === 1 && onlyDoc) {
    return { kind: 'document' as const, id: onlyDoc };
  }
  return null;
});

watch([suggestScope, askedQuestion], () => {
  void loadSuggestions();
});

async function loadSuggestions(): Promise<void> {
  const scope = suggestScope.value;
  if (!scope || suggestionsUnsupported.value) {
    suggestions.value = [];
    return;
  }
  try {
    const result = await getSuggestedQuestions(scope, askedQuestion.value);
    if (suggestScope.value?.id !== scope.id || suggestScope.value.kind !== scope.kind) {
      return;
    }
    suggestions.value = result.questions;
  } catch (err) {
    if (err instanceof ApiError && err.status === 404 && err.code === 'HTTP_404') {
      suggestionsUnsupported.value = true;
    }
    if (suggestScope.value?.id === scope.id) {
      suggestions.value = [];
    }
  }
}

function useSuggestion(question: string): void {
  questionInput.value = question;
  void nextTick(() => {
    questionEl.value?.focus();
  });
}

function onComposerKeydown(event: KeyboardEvent): void {
  if (event.key === 'Enter' && !event.shiftKey && !event.isComposing) {
    event.preventDefault();
    void onAsk();
  }
}

function scrollThreadToBottom(): void {
  void nextTick(() => {
    if (threadEl.value) {
      threadEl.value.scrollTop = threadEl.value.scrollHeight;
    }
  });
}

async function refreshSessions(): Promise<void> {
  try {
    const res = await listQASessions(1, 50);
    sessions.value = res.items;
  } catch (err) {
    sidebarError.value = err instanceof ApiError ? err.message : '加载会话列表失败';
  }
}

async function loadResources(): Promise<void> {
  try {
    const [kbList, tagList, docPage] = await Promise.all([
      listKBs(),
      listTags(),
      listDocuments({ page: 1, pageSize: 100 }),
    ]);
    kbs.value = kbList;
    tags.value = tagList;
    allDocs.value = docPage.items;

    const queryKbId = typeof route.query.kbId === 'string' ? route.query.kbId : '';
    if (queryKbId && kbList.some((k) => k.id === queryKbId)) {
      scopeType.value = 'kb';
      selectedKbId.value = queryKbId;
    } else if (!selectedKbId.value && kbList[0]) {
      selectedKbId.value = kbList[0].id;
    }
  } catch (err) {
    sessionError.value = err instanceof ApiError ? err.message : '加载知识库范围失败';
  }
}

async function loadSessionDetail(id: string | null): Promise<void> {
  sessionError.value = '';
  if (!id) {
    activeSession.value = null;
    return;
  }
  try {
    activeSession.value = await getQASession(id);
  } catch (err) {
    activeSession.value = null;
    sessionError.value = err instanceof ApiError ? err.message : '加载会话内容失败';
  }
}

async function onCreateSession(): Promise<void> {
  sidebarError.value = '';
  creatingSession.value = true;
  try {
    const created = await createQASession('');
    await refreshSessions();
    await router.push(`/qa/${created.id}`);
  } catch (err) {
    sidebarError.value = err instanceof ApiError ? err.message : '新建会话失败';
  } finally {
    creatingSession.value = false;
  }
}

function startRename(s: QASession): void {
  sidebarError.value = '';
  deletingId.value = null;
  renamingId.value = s.id;
  renameText.value = s.title;
}

async function onSaveRename(id: string): Promise<void> {
  const title = renameText.value.trim();
  if (!title || Array.from(title).length > 80) {
    sidebarError.value = '会话标题需要 1 到 80 个字符';
    return;
  }
  try {
    const updated = await patchQASession(id, title);
    renamingId.value = null;
    if (activeSession.value?.id === id) {
      activeSession.value = updated;
    }
    await refreshSessions();
  } catch (err) {
    sidebarError.value = err instanceof ApiError ? err.message : '重命名会话失败';
  }
}

async function onConfirmDelete(id: string): Promise<void> {
  sidebarError.value = '';
  try {
    await deleteQASession(id);
    deletingId.value = null;
    await refreshSessions();
    if (sessionIdParam.value === id) {
      activeSession.value = null;
      await router.push('/qa');
    }
  } catch (err) {
    sidebarError.value = err instanceof ApiError ? err.message : '删除会话失败';
  }
}

function updateTurnFeedbackLocal(turnId: string, feedback: QAFeedback): void {
  if (!activeSession.value) {
    return;
  }
  activeSession.value = {
    ...activeSession.value,
    turns: activeSession.value.turns.map((turn) =>
      turn.id === turnId ? { ...turn, feedback } : turn,
    ),
  };
}

async function onUpvoteTurn(turnId: string): Promise<void> {
  feedbackError.value = '';
  feedbackErrorTurnId.value = null;
  feedbackSavingTurnId.value = turnId;
  try {
    const saved = await putTurnFeedback(turnId, { rating: 'up' });
    updateTurnFeedbackLocal(turnId, saved);
    if (downEditingTurnId.value === turnId) {
      downEditingTurnId.value = null;
    }
  } catch (err) {
    feedbackError.value = err instanceof ApiError ? err.message : '保存反馈失败';
    feedbackErrorTurnId.value = turnId;
  } finally {
    feedbackSavingTurnId.value = null;
  }
}

function onToggleDownPicker(turnId: string): void {
  feedbackError.value = '';
  feedbackErrorTurnId.value = null;
  downEditingTurnId.value = downEditingTurnId.value === turnId ? null : turnId;
}

async function onDownvoteTurn(turnId: string, reason: FeedbackReason | ''): Promise<void> {
  feedbackError.value = '';
  feedbackErrorTurnId.value = null;
  feedbackSavingTurnId.value = turnId;
  try {
    const saved = await putTurnFeedback(turnId, { rating: 'down', reason });
    updateTurnFeedbackLocal(turnId, saved);
    downEditingTurnId.value = null;
  } catch (err) {
    feedbackError.value = err instanceof ApiError ? err.message : '保存反馈失败';
    feedbackErrorTurnId.value = turnId;
  } finally {
    feedbackSavingTurnId.value = null;
  }
}

function buildScope(): { ok: true; scope: QAScope } | { ok: false; message: string } {
  switch (scopeType.value) {
    case 'all':
      return { ok: true, scope: { type: 'all' } };
    case 'kb':
      if (!selectedKbId.value) {
        return { ok: false, message: '请选择一个知识库' };
      }
      return { ok: true, scope: { type: 'kb', kbId: selectedKbId.value } };
    case 'tags':
      if (selectedTagIds.value.length === 0) {
        return { ok: false, message: '请至少选择一个标签' };
      }
      return { ok: true, scope: { type: 'tags', tagIds: selectedTagIds.value } };
    case 'documents':
      if (selectedDocIds.value.length === 0) {
        return { ok: false, message: '请至少选择一篇已完成资料' };
      }
      return { ok: true, scope: { type: 'documents', documentIds: selectedDocIds.value } };
  }
}

async function consumeSSEStream(stream: ReadableStream<Uint8Array>): Promise<void> {
  for await (const msg of parseSSE(stream)) {
    if (!liveTurn.value) {
      return;
    }
    liveTurn.value = {
      ...liveTurn.value,
      state: applyEvent(liveTurn.value.state, msg),
    };
  }
}

async function onAsk(): Promise<void> {
  askError.value = '';
  if (isStreaming.value) {
    return;
  }

  const question = questionInput.value.trim();
  if (!question || Array.from(question).length > 4000) {
    askError.value = '问题需要 1 到 4000 个字符';
    return;
  }

  const scopeResult = buildScope();
  if (!scopeResult.ok) {
    askError.value = scopeResult.message;
    return;
  }

  let targetSessionId = sessionIdParam.value;
  if (!targetSessionId) {
    try {
      const created = await createQASession('');
      targetSessionId = created.id;
      await refreshSessions();
      await router.replace(`/qa/${created.id}`);
    } catch (err) {
      askError.value = err instanceof ApiError ? err.message : '创建会话失败';
      return;
    }
  }

  streamController?.abort();
  streamController = new AbortController();
  const signal = streamController.signal;

  let turnId: string | null = null;
  liveTurn.value = {
    question,
    state: createInitialTurnState(null),
  };

  const useWebSearch = webSearch.value;
  webSearch.value = false;

  try {
    const conn = await startQATurnStream(
      targetSessionId,
      { question, scope: scopeResult.scope, webSearch: useWebSearch },
      signal,
    );
    turnId = conn.turnId;
    if (liveTurn.value) {
      liveTurn.value = {
        ...liveTurn.value,
        state: { ...liveTurn.value.state, turnId },
      };
    }
    questionInput.value = '';

    try {
      await consumeSSEStream(conn.stream);
    } catch (streamErr) {
      if (signal.aborted) {
        return;
      }
      if (!turnId) {
        throw streamErr;
      }
    }

    if (
      !signal.aborted &&
      liveTurn.value &&
      liveTurn.value.state.phase === 'streaming' &&
      turnId
    ) {
      try {
        const resumed = await resumeQATurnStream(
          targetSessionId,
          turnId,
          liveTurn.value.state.lastEventId,
          signal,
        );
        await consumeSSEStream(resumed.stream);
      } catch (resumeErr) {
        if (resumeErr instanceof ApiError && resumeErr.status === 409 && resumeErr.code === 'STREAM_CLOSED') {
          await loadSessionDetail(targetSessionId);
          await refreshSessions();
          liveTurn.value = null;
          return;
        }
        throw resumeErr;
      }
    }

    if (liveTurn.value) {
      const finalPhase = liveTurn.value.state.phase;
      if (finalPhase === 'done' || finalPhase === 'refused') {
        askedQuestion.value = question;
        if (turnId && liveTurn.value.state.retrieval.length > 0) {
          retrievalHistory.value = {
            ...retrievalHistory.value,
            [turnId]: liveTurn.value.state.retrieval,
          };
        }
        await loadSessionDetail(targetSessionId);
        await Promise.all([refreshSessions(), refreshPendingPreferences()]);
        liveTurn.value = null;
      } else if (finalPhase === 'streaming') {
        liveTurn.value = {
          ...liveTurn.value,
          state: failTurnState(liveTurn.value.state, '流式连接已断开，请刷新会话查看结果'),
        };
      }
    }
  } catch (err) {
    if (signal.aborted) {
      return;
    }
    const msg = err instanceof ApiError ? err.message : '提问失败，请稍后重试';
    if (liveTurn.value) {
      if (!turnId) {
        liveTurn.value = null;
      } else if (liveTurn.value.state.phase === 'streaming') {
        liveTurn.value = {
          ...liveTurn.value,
          state: failTurnState(
            liveTurn.value.state,
            msg,
            err instanceof ApiError ? err.code : 'STREAM_INTERRUPTED',
          ),
        };
      }
    }
    askError.value = msg;
  }
}

async function onStop(): Promise<void> {
  if (!sessionIdParam.value || stopping.value) {
    return;
  }
  stopping.value = true;
  try {
    await stopQASession(sessionIdParam.value);
  } catch (err) {
    askError.value = err instanceof ApiError ? err.message : '停止生成失败';
  } finally {
    stopping.value = false;
  }
}

watch(sessionIdParam, (nextId, prevId) => {
  if (nextId !== prevId) {
    if (streamController && prevId) {
      streamController.abort();
      streamController = null;
      liveTurn.value = null;
    }
    void loadSessionDetail(nextId);
  }
});

watch(
  () => [activeSession.value?.turns.length ?? 0, liveTurn.value?.state.answer ?? ''] as const,
  () => {
    scrollThreadToBottom();
  },
);

onMounted(async () => {
  window.addEventListener('keydown', onKeyShortcut);
  document.addEventListener('mousedown', onDocMouseDown);
  document.addEventListener('keydown', onDocEscape);
  if (typeof route.query.q === 'string' && route.query.q.trim()) {
    questionInput.value = route.query.q.trim();
  }
  await Promise.all([
    refreshSessions(),
    loadResources(),
    loadSessionDetail(sessionIdParam.value),
    refreshPendingPreferences(),
    refreshChatModels(),
  ]);
  scrollThreadToBottom();
});

onBeforeUnmount(() => {
  window.removeEventListener('keydown', onKeyShortcut);
  document.removeEventListener('mousedown', onDocMouseDown);
  document.removeEventListener('keydown', onDocEscape);
  streamController?.abort();
  streamController = null;
});
</script>

<template>
  <div class="qa-ide-layout" :class="{ 'inspector-collapsed': !inspectorOpen }">
    <!-- Left Unified Navigation & Grouped Session Sidebar -->
    <aside class="qa-ide-sidebar" aria-label="工作空间与会话导航">
      <div class="qa-ide-brandbar">
        <RouterLink class="brand" to="/">
          <span class="brand-mark" aria-hidden="true">
            <svg width="18" height="18" viewBox="0 0 24 24" fill="none">
              <path d="M12 2.5v19M2.5 12h19M5.28 5.28l13.44 13.44M18.72 5.28 5.28 18.72" stroke="currentColor" stroke-width="2.1" stroke-linecap="round" />
            </svg>
          </span>
          <span>研智助手</span>
        </RouterLink>
        <button
          type="button"
          class="icon-btn"
          data-testid="theme-toggle"
          :aria-label="isDark ? '切换为浅色模式' : '切换为深色模式'"
          :title="isDark ? '切换为浅色模式' : '切换为深色模式'"
          @click="toggleTheme"
        >
          <svg v-if="isDark" width="15" height="15" viewBox="0 0 24 24" fill="none" aria-hidden="true">
            <circle cx="12" cy="12" r="4" stroke="currentColor" stroke-width="1.8" />
            <path d="M12 2v2m0 16v2M4.93 4.93l1.41 1.41m11.32 11.32 1.41 1.41M2 12h2m16 0h2M4.93 19.07l1.41-1.41m11.32-11.32 1.41-1.41" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" />
          </svg>
          <svg v-else width="15" height="15" viewBox="0 0 24 24" fill="none" aria-hidden="true">
            <path d="M20.5 14.5A8.5 8.5 0 0 1 9.5 3.5a7.5 7.5 0 1 0 11 11Z" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round" />
          </svg>
        </button>
      </div>

      <div class="qa-ide-actions">
        <button
          type="button"
          class="qa-ide-action-btn"
          :disabled="creatingSession"
          @click="onCreateSession"
        >
          <svg width="14" height="14" viewBox="0 0 24 24" fill="none" aria-hidden="true">
            <path d="M12 5v14M5 12h14" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" />
          </svg>
          <span>{{ creatingSession ? '创建中…' : '新建会话' }}</span>
          <kbd class="kbd-hint">Ctrl+N</kbd>
        </button>
        <RouterLink class="qa-ide-action-btn" to="/kbs">
          <svg width="14" height="14" viewBox="0 0 24 24" fill="none" aria-hidden="true">
            <path d="M4 5.5A2.5 2.5 0 0 1 6.5 3H12v17H6.5A2.5 2.5 0 0 0 4 22V5.5Zm16 0A2.5 2.5 0 0 0 17.5 3H12v17h5.5a2.5 2.5 0 0 1 2.5 2V5.5Z" stroke="currentColor" stroke-width="1.7" stroke-linejoin="round" />
          </svg>
          <span>知识库</span>
        </RouterLink>
        <RouterLink class="qa-ide-action-btn" to="/research">
          <svg width="14" height="14" viewBox="0 0 24 24" fill="none" aria-hidden="true">
            <circle cx="11" cy="11" r="6.5" stroke="currentColor" stroke-width="1.7" />
            <path d="m16 16 4.5 4.5" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" />
          </svg>
          <span>深度查阅</span>
        </RouterLink>
        <RouterLink class="qa-ide-action-btn" to="/graph">
          <svg width="14" height="14" viewBox="0 0 24 24" fill="none" aria-hidden="true">
            <circle cx="6" cy="12" r="2.5" stroke="currentColor" stroke-width="1.7" />
            <circle cx="18" cy="6" r="2.5" stroke="currentColor" stroke-width="1.7" />
            <circle cx="18" cy="18" r="2.5" stroke="currentColor" stroke-width="1.7" />
            <path d="M8.3 10.9 15.7 7.1M8.3 13.1l7.4 3.8" stroke="currentColor" stroke-width="1.5" />
          </svg>
          <span>知识图谱</span>
        </RouterLink>
      </div>

      <div class="qa-ide-group-head">
        <span>课程会话</span>
        <span>{{ sessions.length }}</span>
      </div>
      <div class="qa-ide-group-sub">
        <svg width="13" height="13" viewBox="0 0 24 24" fill="none" aria-hidden="true">
          <path d="M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V7Z" stroke="currentColor" stroke-width="1.7" stroke-linejoin="round" />
        </svg>
        <span style="white-space: nowrap; overflow: hidden; text-overflow: ellipsis">{{ activeKbName }}</span>
      </div>

      <div v-if="sidebarError" class="alert alert-error" style="margin: 4px 0">{{ sidebarError }}</div>

      <div v-if="sessions.length === 0" class="muted" style="padding: 10px 8px; font-size: 12.5px">
        暂无历史会话
      </div>
      <div v-else class="qa-session-list">
        <div
          v-for="s in sessions"
          :key="s.id"
          class="qa-session-item"
          :class="{ active: sessionIdParam === s.id, 'is-editing': renamingId === s.id || deletingId === s.id }"
        >
          <template v-if="renamingId === s.id">
            <input v-model="renameText" class="input" maxlength="80" style="min-height: 28px; padding: 3px 7px; margin-bottom: 5px; font-size: 12.5px" />
            <div class="form-inline" style="gap: 4px">
              <button type="button" class="btn btn-primary btn-sm" @click="onSaveRename(s.id)">保存</button>
              <button type="button" class="btn btn-ghost btn-sm" @click="renamingId = null">取消</button>
            </div>
          </template>
          <template v-else-if="deletingId === s.id">
            <div class="muted" style="margin-bottom: 5px; font-size: 12px">确认删除此会话？</div>
            <div class="form-inline" style="gap: 4px">
              <button type="button" class="btn btn-danger btn-sm" @click="onConfirmDelete(s.id)">确认</button>
              <button type="button" class="btn btn-ghost btn-sm" @click="deletingId = null">取消</button>
            </div>
          </template>
          <template v-else>
            <RouterLink class="qa-session-title" :to="`/qa/${s.id}`" :title="s.title">{{ s.title }}</RouterLink>
            <span class="qa-session-time">{{ compactRelativeTime(s.updatedAt) }}</span>
            <div class="qa-session-actions">
              <button
                type="button"
                class="qa-row-icon-btn"
                aria-label="重命名"
                title="重命名"
                @click.stop="startRename(s)"
              >
                <svg width="12" height="12" viewBox="0 0 24 24" fill="none" aria-hidden="true">
                  <path d="M4 20h4l10.5-10.5a2.12 2.12 0 0 0-3-3L5 17v3Z" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round" />
                </svg>
              </button>
              <button
                type="button"
                class="qa-row-icon-btn is-danger"
                aria-label="删除"
                title="删除"
                @click.stop="deletingId = s.id"
              >
                <svg width="12" height="12" viewBox="0 0 24 24" fill="none" aria-hidden="true">
                  <path d="M4 7h16M9 7V5h6v2M6 7l1 12a2 2 0 0 0 2 2h6a2 2 0 0 0 2-2l1-12" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" />
                </svg>
              </button>
            </div>
          </template>
        </div>
      </div>

      <div class="qa-ide-footer">
        <UserAvatarMenu compact />
      </div>
    </aside>

    <!-- Center Conversation Stage -->
    <section class="qa-main">
      <div v-if="!emailVerified" class="verify-strip">
        <span>当前邮箱未验证，请查收邮件或前往</span>
        <RouterLink to="/settings">账号设置</RouterLink>
        <span>重发验证邮件</span>
      </div>

      <header class="qa-topbar">
        <div class="qa-breadcrumb">
          <span class="qa-breadcrumb-kb">{{ activeKbName }}</span>
          <span class="qa-breadcrumb-sep">/</span>
          <span class="qa-breadcrumb-title">{{ activeSession?.title || '新对话' }}</span>
        </div>
        <button
          type="button"
          class="icon-btn"
          :aria-label="inspectorOpen ? '收起概览栏' : '展开概览栏'"
          :title="inspectorOpen ? '收起概览栏' : '展开概览栏'"
          @click="inspectorOpen = !inspectorOpen"
        >
          <svg width="16" height="16" viewBox="0 0 24 24" fill="none" aria-hidden="true">
            <rect x="3" y="4" width="18" height="16" rx="2.5" stroke="currentColor" stroke-width="1.7" />
            <path d="M15 4v16" stroke="currentColor" stroke-width="1.7" />
          </svg>
        </button>
      </header>

      <div ref="threadEl" class="qa-thread">
        <div class="qa-thread-inner">
          <div
            v-if="pendingPreferences.length > 0"
            class="alert alert-info"
            data-testid="qa-pending-prefs"
            style="margin-bottom: 0"
          >
            <div style="font-weight: 600; margin-bottom: 6px">检测到可复用的使用偏好（确认后才会在后续会话生效）：</div>
            <div style="display: flex; flex-direction: column; gap: 6px">
              <div
                v-for="pref in pendingPreferences"
                :key="pref.id"
                class="form-inline"
                style="justify-content: space-between"
              >
                <span>{{ preferenceKindLabel(pref.kind) }}：<strong>{{ pref.value }}</strong></span>
                <div class="form-inline" style="gap: 6px">
                  <button
                    type="button"
                    class="btn btn-primary btn-sm"
                    :disabled="prefActingId === pref.id"
                    @click="onConfirmPendingPref(pref.id)"
                  >
                    确认生效
                  </button>
                  <button
                    type="button"
                    class="btn btn-sm"
                    :disabled="prefActingId === pref.id"
                    @click="onDismissPendingPref(pref.id)"
                  >
                    忽略删除
                  </button>
                </div>
              </div>
            </div>
          </div>

          <div v-if="sessionError" class="alert alert-error" style="margin-bottom: 0">{{ sessionError }}</div>

          <div
            v-if="(!activeSession || activeSession.turns.length === 0) && !liveTurn"
            class="qa-welcome"
          >
            <div class="qa-welcome-emblem" aria-hidden="true">
              <svg width="34" height="34" viewBox="0 0 24 24" fill="none">
                <path d="M12 2.2v19.6M2.2 12h19.6M5.07 5.07l13.86 13.86M18.93 5.07 5.07 18.93" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" />
              </svg>
            </div>
            <h1 class="qa-welcome-title">
              {{ activeSession ? activeSession.title : '有什么科研问题，直接问我' }}
            </h1>
            <p class="qa-welcome-sub">
              基于当前检索范围内的知识库原文与 FAQ 生成回答，每条结论均附原始页码出处；在下方对话框输入即可开启多轮对话。
            </p>
            <div v-if="suggestions.length > 0" class="qa-starter-grid">
              <button
                v-for="item in suggestions"
                :key="item"
                type="button"
                class="qa-starter-card"
                :disabled="isStreaming"
                @click="useSuggestion(item)"
              >
                <span class="qa-starter-title">{{ item }}</span>
                <span class="qa-starter-hint">点击填入下方提问框</span>
              </button>
            </div>
            <div v-else class="qa-starter-grid">
              <button
                v-for="starter in FALLBACK_STARTERS"
                :key="starter.title"
                type="button"
                class="qa-starter-card"
                :disabled="isStreaming"
                @click="useSuggestion(starter.prompt)"
              >
                <span class="qa-starter-title">{{ starter.title }}</span>
                <span class="qa-starter-hint">{{ starter.prompt }}</span>
              </button>
            </div>
          </div>

          <template v-if="activeSession && activeSession.turns.length > 0">
            <QATurnCard
              v-for="turn in activeSession.turns"
              :key="turn.id"
              v-model:show-retrieval="showRetrieval"
              :turn="turn"
              :retrieval-items="retrievalHistory[turn.id]"
              :saving-feedback="feedbackSavingTurnId === turn.id"
              :down-editing="downEditingTurnId === turn.id"
              :feedback-error="feedbackErrorTurnId === turn.id ? feedbackError : ''"
              @upvote="onUpvoteTurn"
              @toggle-down="onToggleDownPicker"
              @downvote="onDownvoteTurn"
              @cancel-down="downEditingTurnId = null"
            />
          </template>

          <article v-if="liveTurn" class="qa-turn-card">
            <div class="chat-msg-user">
              <div class="chat-bubble-user">{{ liveTurn.question }}</div>
            </div>

            <div class="chat-msg-assistant">
              <div class="chat-avatar" aria-hidden="true">
                <svg width="15" height="15" viewBox="0 0 24 24" fill="none">
                  <path d="M12 2.8v18.4M2.8 12h18.4M5.5 5.5l13 13M18.5 5.5l-13 13" stroke="currentColor" stroke-width="2" stroke-linecap="round" />
                </svg>
              </div>
              <div class="chat-assistant-body">
                <div v-if="liveTurn.state.phase === 'streaming'" class="alert alert-info" style="margin-bottom: 10px">
                  {{ stageText }}
                </div>

                <div v-if="liveTurn.state.retrieval.length > 0" class="retrieval-box">
                  <button
                    type="button"
                    class="btn btn-ghost btn-sm"
                    style="margin-bottom: 6px; padding-left: 4px"
                    @click="showRetrieval = !showRetrieval"
                  >
                    本次检索（{{ liveTurn.state.retrieval.length }} 条候选）{{ showRetrieval ? '▾' : '▸' }}
                  </button>
                  <ul v-if="showRetrieval" style="margin: 0; padding-left: 18px">
                    <li
                      v-for="item in liveTurn.state.retrieval"
                      :key="item.alias + (item.chunkId || item.url || '')"
                    >
                      <span>[{{ item.alias }}] {{ item.label }}</span>
                      <span v-if="item.origin === 'web'" class="badge badge-info" style="margin-left: 6px">
                        公开网页
                      </span>
                      <span v-if="item.graphSupplement" class="badge badge-warn" style="margin-left: 6px">
                        图谱补充
                      </span>
                    </li>
                  </ul>
                </div>

                <div v-if="liveTurn.state.answer" class="qa-answer">{{ liveTurn.state.answer }}</div>

                <div v-if="liveTurn.state.phase === 'cancelled'" class="alert alert-warn" style="margin-top: 10px; margin-bottom: 0">
                  {{ liveTurn.state.error?.message || '已停止生成' }}
                </div>
                <div v-else-if="liveTurn.state.phase === 'failed'" class="alert alert-error" style="margin-top: 10px; margin-bottom: 0">
                  {{ liveTurn.state.error?.message || '生成失败' }}
                  <span v-if="liveTurn.state.error?.requestId" class="muted" style="margin-left: 8px">
                    请求 ID：{{ liveTurn.state.error.requestId }}
                  </span>
                </div>

                <CitationList
                  :citations="liveTurn.state.citations"
                  :external-sources="liveTurn.state.externalSources"
                />
              </div>
            </div>
          </article>

          <div v-if="suggestions.length > 0 && activeSession && activeSession.turns.length > 0 && !liveTurn" class="tag-chip-list">
            <button
              v-for="item in suggestions"
              :key="item"
              type="button"
              class="btn btn-sm"
              :disabled="isStreaming"
              @click="useSuggestion(item)"
            >
              {{ item }}
            </button>
          </div>
        </div>
      </div>

      <div class="qa-composer-dock">
        <form class="qa-composer" @submit.prevent="onAsk">
          <div v-if="askError" class="alert alert-error" style="margin-bottom: 8px">{{ askError }}</div>
          <label for="qa-question" style="position: absolute; width: 1px; height: 1px; overflow: hidden; clip: rect(0 0 0 0)">
            输入问题
          </label>
          <textarea
            id="qa-question"
            ref="questionEl"
            v-model="questionInput"
            class="qa-composer-input"
            maxlength="4000"
            placeholder="向科研资料提问…（Enter 发送，Shift + Enter 换行）"
            :disabled="isStreaming"
            @keydown="onComposerKeydown"
          />
          <div class="qa-composer-toolbar">
            <div class="form-inline" style="gap: 6px">
              <select
                v-if="scopeType === 'kb' && kbs.length > 0"
                v-model="selectedKbId"
                class="qa-composer-scope-select"
                aria-label="选择知识库"
              >
                <option v-for="kb in kbs" :key="kb.id" :value="kb.id">{{ kb.name }}</option>
              </select>
              <label class="composer-toggle" :class="{ active: webSearch }">
                <input v-model="webSearch" type="checkbox" :disabled="isStreaming" />
                <svg width="13" height="13" viewBox="0 0 24 24" fill="none" aria-hidden="true">
                  <circle cx="12" cy="12" r="9" stroke="currentColor" stroke-width="1.7" />
                  <path d="M3 12h18M12 3a13.5 13.5 0 0 1 0 18M12 3a13.5 13.5 0 0 0 0 18" stroke="currentColor" stroke-width="1.6" />
                </svg>
                <span>公开网页</span>
              </label>

              <div v-if="chatModels.length > 0" ref="modelMenuWrap" class="qa-model-switcher">
                <button
                  type="button"
                  class="composer-model-btn"
                  :class="{ active: modelMenuOpen }"
                  data-testid="qa-model-switcher"
                  :disabled="isStreaming || switchingModel"
                  :aria-expanded="modelMenuOpen"
                  aria-haspopup="listbox"
                  :title="activeChatModel ? `${activeChatModel.name} (${activeChatModel.modelName})` : '切换对话模型'"
                  @click="modelMenuOpen = !modelMenuOpen"
                >
                  <svg width="13" height="13" viewBox="0 0 24 24" fill="none" aria-hidden="true">
                    <path d="M12 3 14.5 9.5 21 12l-6.5 2.5L12 21l-2.5-6.5L3 12l6.5-2.5L12 3Z" stroke="currentColor" stroke-width="1.7" stroke-linejoin="round" />
                  </svg>
                  <span class="composer-model-name">{{ switchingModel ? '切换中…' : activeChatModel?.name || '切换模型' }}</span>
                  <span v-if="activeChatModel && !switchingModel" class="composer-model-proto">{{ protocolBadgeLabel(activeChatModel.protocol) }}</span>
                  <svg class="composer-model-chevron" :class="{ open: modelMenuOpen }" width="12" height="12" viewBox="0 0 24 24" fill="none" aria-hidden="true">
                    <path d="m6 15 6-6 6 6" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round" />
                  </svg>
                </button>

                <div
                  v-if="modelMenuOpen"
                  class="qa-model-menu"
                  role="listbox"
                  aria-label="切换对话模型"
                  data-testid="qa-model-menu"
                >
                  <div class="qa-model-menu-head">切换对话模型（运行期热切换）</div>
                  <button
                    v-for="m in chatModels"
                    :key="m.id"
                    type="button"
                    class="qa-model-option"
                    :class="{ active: m.isActive }"
                    role="option"
                    :aria-selected="m.isActive"
                    :disabled="switchingModel"
                    @click="onSelectChatModel(m)"
                  >
                    <span class="qa-model-option-main">
                      <span class="qa-model-option-name">{{ m.name }}</span>
                      <span class="qa-model-option-sub">{{ protocolBadgeLabel(m.protocol) }} · {{ m.modelName }}</span>
                    </span>
                    <svg v-if="m.isActive" class="qa-model-check" width="14" height="14" viewBox="0 0 24 24" fill="none" aria-hidden="true">
                      <path d="m5 12 4.5 4.5L19 7" stroke="currentColor" stroke-width="2.1" stroke-linecap="round" stroke-linejoin="round" />
                    </svg>
                  </button>
                </div>
              </div>
            </div>
            <div class="form-inline">
              <button
                v-if="isStreaming"
                type="button"
                class="btn btn-danger-outline btn-sm"
                :disabled="stopping"
                @click="onStop"
              >
                {{ stopping ? '正在停止…' : '停止生成' }}
              </button>
              <button type="submit" class="btn btn-primary" :disabled="isStreaming">
                <svg width="14" height="14" viewBox="0 0 24 24" fill="none" aria-hidden="true">
                  <path d="M12 19V5M6 11l6-6 6 6" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" />
                </svg>
                <span>{{ isStreaming ? '生成中…' : '发送提问' }}</span>
              </button>
            </div>
          </div>
        </form>
      </div>
    </section>

    <!-- Right Floating Inspector Card -->
    <aside v-if="inspectorOpen" class="qa-inspector-wrap" aria-label="会话概览">
      <div class="qa-inspector-card">
        <div class="qa-inspector-section">
          <div class="qa-inspector-head">
            <span>概览</span>
          </div>
          <div class="qa-inspector-pill-grid" role="radiogroup" aria-label="检索范围">
            <button type="button" class="qa-inspector-pill" :class="{ active: scopeType === 'all' }" @click="scopeType = 'all'">全部资料</button>
            <button type="button" class="qa-inspector-pill" :class="{ active: scopeType === 'kb' }" @click="scopeType = 'kb'">知识库</button>
            <button type="button" class="qa-inspector-pill" :class="{ active: scopeType === 'tags' }" @click="scopeType = 'tags'">标签</button>
            <button type="button" class="qa-inspector-pill" :class="{ active: scopeType === 'documents' }" @click="scopeType = 'documents'">指定资料</button>
          </div>
          <select v-if="scopeType === 'kb'" v-model="selectedKbId" class="select" style="min-height: 30px; padding: 3px 8px; font-size: 12.5px">
            <option value="">请选择知识库</option>
            <option v-for="kb in kbs" :key="kb.id" :value="kb.id">{{ kb.name }}（{{ kb.readyCount }}/{{ kb.documentCount }}）</option>
          </select>
          <div v-else-if="scopeType === 'tags'" class="tag-chip-list">
            <span v-if="tags.length === 0" class="muted" style="font-size: 12px">暂无标签</span>
            <label v-for="t in tags" :key="t.id" class="checkbox-chip" :class="{ active: selectedTagIds.includes(t.id) }" style="font-size: 12px; padding: 2px 8px">
              <input type="checkbox" :checked="selectedTagIds.includes(t.id)" @change="selectedTagIds = toggleScopeId(selectedTagIds, t.id)" />
              <span>{{ t.name }}</span>
            </label>
          </div>
          <div v-else-if="scopeType === 'documents'" class="tag-chip-list">
            <span v-if="readyDocs.length === 0" class="muted" style="font-size: 12px">暂无已完成资料</span>
            <label v-for="d in readyDocs" :key="d.id" class="checkbox-chip" :class="{ active: selectedDocIds.includes(d.id) }" style="font-size: 12px; padding: 2px 8px">
              <input type="checkbox" :checked="selectedDocIds.includes(d.id)" @change="selectedDocIds = toggleScopeId(selectedDocIds, d.id)" />
              <span>{{ d.title }}</span>
            </label>
          </div>
        </div>

        <div class="qa-inspector-section">
          <div class="qa-inspector-head">
            <span>检索依据</span>
            <span class="qa-inspector-count">{{ latestRetrievalItems.length }}</span>
          </div>
          <div v-if="latestRetrievalItems.length === 0" class="muted" style="font-size: 12px">
            提问后将在此展示命中出处
          </div>
          <div v-else style="display: flex; flex-direction: column; gap: 3px">
            <div v-for="item in latestRetrievalItems" :key="item.alias + (item.chunkId || item.url || '')" class="qa-inspector-row" :title="item.label">
              <svg width="13" height="13" viewBox="0 0 24 24" fill="none" style="flex-shrink: 0; color: var(--primary)" aria-hidden="true">
                <path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8l-6-6Z" stroke="currentColor" stroke-width="1.7" stroke-linejoin="round" />
                <path d="M14 2v6h6M8 13h8M8 17h5" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" />
              </svg>
              <span class="qa-inspector-row-text">[{{ item.alias }}] {{ item.label }}</span>
            </div>
          </div>
        </div>

        <div class="qa-inspector-section">
          <div class="qa-inspector-head">
            <span>课程资料</span>
            <span class="qa-inspector-count">{{ inspectorDocs.length }}</span>
          </div>
          <div v-if="inspectorDocs.length === 0" class="muted" style="font-size: 12px">暂无已完成资料</div>
          <div v-else style="display: flex; flex-direction: column; gap: 3px">
            <RouterLink v-for="d in inspectorDocs" :key="d.id" class="qa-inspector-row" :to="`/documents/${d.id}`" :title="d.title">
              <svg width="13" height="13" viewBox="0 0 24 24" fill="none" style="flex-shrink: 0; color: var(--text-faint)" aria-hidden="true">
                <path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8l-6-6Z" stroke="currentColor" stroke-width="1.6" stroke-linejoin="round" />
                <path d="M14 2v6h6" stroke="currentColor" stroke-width="1.6" stroke-linejoin="round" />
              </svg>
              <span class="qa-inspector-row-text">{{ d.title }}</span>
            </RouterLink>
          </div>
        </div>
      </div>
    </aside>
  </div>
</template>
