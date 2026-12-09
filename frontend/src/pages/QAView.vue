<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';
import {
  confirmPreference,
  createQASession,
  deletePreference,
  deleteQASession,
  getQASession,
  listDocuments,
  listKBs,
  listPreferences,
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
import type { Doc, FeedbackReason, KB, QAFeedback, QAScope, QASession, RetrievalItem, Tag, UserPreference } from '../api/types';
import CitationList from '../components/CitationList.vue';
import QAScopeBar from '../components/qa/QAScopeBar.vue';
import QATurnCard from '../components/qa/QATurnCard.vue';
import { preferenceKindLabel } from '../lib/preferences';
import { parseSSE } from '../lib/sse';
import { formatBeijingTime } from '../lib/time';
import {
  applyEvent,
  createInitialTurnState,
  failTurnState,
  type ProgressStage,
  type TurnState,
} from '../lib/turn';

const route = useRoute();
const router = useRouter();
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
  if (typeof route.query.q === 'string' && route.query.q.trim()) {
    questionInput.value = route.query.q.trim();
  }
  await Promise.all([
    refreshSessions(),
    loadResources(),
    loadSessionDetail(sessionIdParam.value),
    refreshPendingPreferences(),
  ]);
  scrollThreadToBottom();
});

onBeforeUnmount(() => {
  streamController?.abort();
  streamController = null;
});
</script>

<template>
  <div class="qa-layout">
    <aside class="qa-sidebar">
      <button
        type="button"
        class="btn btn-primary"
        style="width: 100%"
        :disabled="creatingSession"
        @click="onCreateSession"
      >
        <svg width="15" height="15" viewBox="0 0 24 24" fill="none" aria-hidden="true">
          <path d="M12 5v14M5 12h14" stroke="currentColor" stroke-width="2" stroke-linecap="round" />
        </svg>
        <span>{{ creatingSession ? '创建中…' : '新建对话' }}</span>
      </button>

      <div v-if="sidebarError" class="alert alert-error" style="margin-bottom: 0">{{ sidebarError }}</div>

      <div v-if="sessions.length === 0" class="empty-state">暂无历史对话</div>
      <div v-else class="qa-session-list">
        <div
          v-for="s in sessions"
          :key="s.id"
          class="qa-session-item"
          :class="{ active: sessionIdParam === s.id }"
        >
          <template v-if="renamingId === s.id">
            <input v-model="renameText" class="input" maxlength="80" style="margin-bottom: 6px" />
            <div class="form-inline">
              <button type="button" class="btn btn-primary btn-sm" @click="onSaveRename(s.id)">保存</button>
              <button type="button" class="btn btn-ghost btn-sm" @click="renamingId = null">取消</button>
            </div>
          </template>
          <template v-else-if="deletingId === s.id">
            <div class="muted" style="margin-bottom: 6px">确认删除此会话？</div>
            <div class="form-inline">
              <button type="button" class="btn btn-danger btn-sm" @click="onConfirmDelete(s.id)">确认</button>
              <button type="button" class="btn btn-ghost btn-sm" @click="deletingId = null">取消</button>
            </div>
          </template>
          <template v-else>
            <RouterLink class="qa-session-title" :to="`/qa/${s.id}`">{{ s.title }}</RouterLink>
            <div class="form-inline" style="justify-content: space-between; gap: 6px">
              <span class="muted">{{ formatBeijingTime(s.updatedAt) }}</span>
              <div class="form-inline qa-session-actions" style="gap: 2px">
                <button type="button" class="btn btn-ghost btn-sm" @click="startRename(s)">重命名</button>
                <button type="button" class="btn btn-ghost btn-sm" style="color: var(--danger)" @click="deletingId = s.id">
                  删除
                </button>
              </div>
            </div>
          </template>
        </div>
      </div>
    </aside>

    <section class="qa-main">
      <QAScopeBar
        v-model:scope-type="scopeType"
        v-model:selected-kb-id="selectedKbId"
        v-model:selected-tag-ids="selectedTagIds"
        v-model:selected-doc-ids="selectedDocIds"
        :kbs="kbs"
        :tags="tags"
        :ready-docs="readyDocs"
      />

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
              <svg width="24" height="24" viewBox="0 0 24 24" fill="none">
                <path
                  d="M12 3l2.2 5.4L20 10.6l-5.8 2.2L12 18.2l-2.2-5.4L4 10.6l5.8-2.2L12 3Z"
                  stroke="currentColor"
                  stroke-width="1.8"
                  stroke-linejoin="round"
                />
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
                <svg width="16" height="16" viewBox="0 0 24 24" fill="none">
                  <path
                    d="M12 3l2.2 5.4L20 10.6l-5.8 2.2L12 18.2l-2.2-5.4L4 10.6l5.8-2.2L12 3Z"
                    stroke="currentColor"
                    stroke-width="1.8"
                    stroke-linejoin="round"
                  />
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
            <label class="composer-toggle" :class="{ active: webSearch }">
              <input v-model="webSearch" type="checkbox" :disabled="isStreaming" />
              <svg width="14" height="14" viewBox="0 0 24 24" fill="none" aria-hidden="true">
                <circle cx="12" cy="12" r="9" stroke="currentColor" stroke-width="1.7" />
                <path d="M3 12h18M12 3a13.5 13.5 0 0 1 0 18M12 3a13.5 13.5 0 0 0 0 18" stroke="currentColor" stroke-width="1.6" />
              </svg>
              <span>补充公开网页检索</span>
            </label>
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
                <svg width="15" height="15" viewBox="0 0 24 24" fill="none" aria-hidden="true">
                  <path d="M12 19V5M6 11l6-6 6 6" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" />
                </svg>
                <span>{{ isStreaming ? '生成中…' : '发送提问' }}</span>
              </button>
            </div>
          </div>
        </form>
      </div>
    </section>
  </div>
</template>
