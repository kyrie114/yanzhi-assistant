<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue';
import { RouterLink } from 'vue-router';
import {
  createResearchTask,
  getResearchTask,
  listKBs,
  listResearchTasks,
  listTags,
  openResearchEvents,
  stopResearchTask,
} from '../api/endpoints';
import { ApiError } from '../api/http';
import {
  parseResearchCitation,
  parseResearchStep,
  type KB,
  type QAScope,
  type ResearchTask,
  type Tag,
} from '../api/types';
import CitationList from '../components/CitationList.vue';
import {
  mergeResearchStep,
  researchActionLabel,
  researchStatusBadgeClass,
  researchStatusLabel,
  toQACitations,
} from '../lib/research';
import { parseSSE } from '../lib/sse';
import { formatBeijingTime } from '../lib/time';

const kbs = ref<KB[]>([]);
const tags = ref<Tag[]>([]);
const history = ref<ResearchTask[]>([]);
const activeTask = ref<ResearchTask | null>(null);

const scopeMode = ref<'all' | 'kb' | 'tags'>('all');
const selectedKbId = ref('');
const selectedTagIds = ref<string[]>([]);
const question = ref('');

const loadingInit = ref(true);
const submitting = ref(false);
const stopping = ref(false);
const errorMsg = ref('');

let streamAbort: AbortController | null = null;

function stopStream(): void {
  if (streamAbort) {
    streamAbort.abort();
    streamAbort = null;
  }
}

function buildScope(): QAScope {
  if (scopeMode.value === 'kb' && selectedKbId.value) {
    return { type: 'kb', kbId: selectedKbId.value };
  }
  if (scopeMode.value === 'tags' && selectedTagIds.value.length > 0) {
    return { type: 'tags', tagIds: [...selectedTagIds.value] };
  }
  return { type: 'all' };
}

const activeCitations = computed(() =>
  activeTask.value ? toQACitations(activeTask.value.citations) : [],
);

async function streamTaskEvents(taskId: string): Promise<void> {
  stopStream();
  streamAbort = new AbortController();
  const signal = streamAbort.signal;
  try {
    const conn = await openResearchEvents(taskId, signal);
    for await (const evt of parseSSE(conn.stream)) {
      if (signal.aborted || !activeTask.value || activeTask.value.id !== taskId) {
        break;
      }
      if (evt.event === 'step') {
        const parsedStep = parseResearchStep(JSON.parse(evt.data));
        activeTask.value = {
          ...activeTask.value,
          steps: mergeResearchStep(activeTask.value.steps, parsedStep),
        };
      } else if (evt.event === 'answer') {
        const payload = JSON.parse(evt.data) as { answer?: string; citations?: unknown[] };
        const parsedCits = Array.isArray(payload.citations)
          ? payload.citations.map(parseResearchCitation)
          : [];
        activeTask.value = {
          ...activeTask.value,
          answer: typeof payload.answer === 'string' ? payload.answer : '',
          citations: parsedCits,
        };
      } else if (evt.event === 'done') {
        const latest = await getResearchTask(taskId);
        activeTask.value = latest;
        history.value = await listResearchTasks();
        break;
      }
    }
  } catch (err) {
    if (!signal.aborted) {
      errorMsg.value = err instanceof ApiError ? err.message : '深度查阅流连接中断';
    }
  }
}

async function onSelectTask(taskId: string): Promise<void> {
  errorMsg.value = '';
  stopStream();
  try {
    const detail = await getResearchTask(taskId);
    activeTask.value = detail;
    if (detail.status === 'running') {
      void streamTaskEvents(detail.id);
    }
  } catch (err) {
    errorMsg.value = err instanceof ApiError ? err.message : '加载查阅记录失败';
  }
}

async function onStartResearch(): Promise<void> {
  errorMsg.value = '';
  const cleanQ = question.value.trim();
  if (!cleanQ) {
    errorMsg.value = '请输入深度查阅问题';
    return;
  }
  if (scopeMode.value === 'kb' && !selectedKbId.value) {
    errorMsg.value = '请选择目标知识库';
    return;
  }
  if (scopeMode.value === 'tags' && selectedTagIds.value.length === 0) {
    errorMsg.value = '请至少选择一个标签';
    return;
  }
  submitting.value = true;
  stopStream();
  try {
    const created = await createResearchTask({
      question: cleanQ,
      scope: buildScope(),
    });
    activeTask.value = created;
    history.value = await listResearchTasks();
    void streamTaskEvents(created.id);
  } catch (err) {
    errorMsg.value = err instanceof ApiError ? err.message : '发起深度查阅失败';
  } finally {
    submitting.value = false;
  }
}

async function onStopResearch(): Promise<void> {
  if (!activeTask.value) {
    return;
  }
  stopping.value = true;
  errorMsg.value = '';
  try {
    await stopResearchTask(activeTask.value.id);
    const latest = await getResearchTask(activeTask.value.id);
    activeTask.value = latest;
    history.value = await listResearchTasks();
  } catch (err) {
    errorMsg.value = err instanceof ApiError ? err.message : '停止查阅失败';
  } finally {
    stopping.value = false;
  }
}

function toggleTag(tagId: string): void {
  if (selectedTagIds.value.includes(tagId)) {
    selectedTagIds.value = selectedTagIds.value.filter((id) => id !== tagId);
  } else {
    selectedTagIds.value = [...selectedTagIds.value, tagId];
  }
}

onMounted(async () => {
  loadingInit.value = true;
  try {
    const [kbList, tagList, taskList] = await Promise.all([
      listKBs(),
      listTags(),
      listResearchTasks(),
    ]);
    kbs.value = kbList;
    tags.value = tagList;
    history.value = taskList;
    if (kbList[0]) {
      selectedKbId.value = kbList[0].id;
    }
    if (taskList[0]) {
      await onSelectTask(taskList[0].id);
    }
  } catch (err) {
    errorMsg.value = err instanceof ApiError ? err.message : '初始化深度查阅页面失败';
  } finally {
    loadingInit.value = false;
  }
});

onUnmounted(() => {
  stopStream();
});
</script>

<template>
  <div>
    <div class="page-head">
      <div>
        <h1 class="page-title">深度查阅</h1>
        <p class="muted">围绕多份资料执行多步检索、阅读与图谱/Wiki 查证，步骤实时可见且支持随时停止。</p>
      </div>
    </div>

    <div class="grid-2" style="grid-template-columns: minmax(230px, 280px) 1fr; align-items: start">
      <aside class="card">
        <h2 class="card-title">历史查阅（{{ history.length }}）</h2>
        <div v-if="loadingInit" class="muted">正在加载…</div>
        <div v-else-if="history.length === 0" class="muted">暂无历史查阅记录。</div>
        <div v-else style="display: flex; flex-direction: column; gap: 8px">
          <button
            v-for="item in history"
            :key="item.id"
            type="button"
            class="btn btn-sm"
            :class="{ 'btn-primary': activeTask?.id === item.id }"
            style="flex-direction: column; align-items: flex-start; gap: 4px; text-align: left"
            @click="onSelectTask(item.id)"
          >
            <span style="max-width: 100%; overflow: hidden; text-overflow: ellipsis; white-space: nowrap">
              {{ item.question }}
            </span>
            <span class="muted" style="font-size: 12px">
              {{ researchStatusLabel(item.status) }} · {{ formatBeijingTime(item.createdAt) }}
            </span>
          </button>
        </div>
      </aside>

      <div style="display: flex; flex-direction: column; gap: 16px">
        <section class="card">
          <h2 class="card-title">发起深度查阅</h2>
          <div v-if="errorMsg" class="alert alert-error">{{ errorMsg }}</div>

          <form @submit.prevent="onStartResearch">
            <div class="form-row">
              <label for="research-scope">资料范围</label>
              <div class="form-inline" style="flex-wrap: wrap; gap: 8px">
                <select id="research-scope" v-model="scopeMode" class="input" style="max-width: 180px">
                  <option value="all">全部知识库</option>
                  <option value="kb">指定知识库</option>
                  <option value="tags">按标签筛选</option>
                </select>
                <select
                  v-if="scopeMode === 'kb'"
                  v-model="selectedKbId"
                  aria-label="选择知识库"
                  class="input"
                  style="max-width: 260px"
                >
                  <option v-for="kb in kbs" :key="kb.id" :value="kb.id">{{ kb.name }}</option>
                </select>
              </div>
              <div v-if="scopeMode === 'tags'" class="form-inline" style="flex-wrap: wrap; gap: 6px; margin-top: 8px">
                <label
                  v-for="tag in tags"
                  :key="tag.id"
                  class="badge"
                  style="cursor: pointer; display: inline-flex; align-items: center; gap: 4px"
                >
                  <input
                    type="checkbox"
                    :checked="selectedTagIds.includes(tag.id)"
                    @change="toggleTag(tag.id)"
                  />
                  <span>{{ tag.name }}</span>
                </label>
                <span v-if="tags.length === 0" class="muted">暂无可用标签。</span>
              </div>
            </div>

            <div class="form-row">
              <label for="research-question">查阅问题</label>
              <textarea
                id="research-question"
                v-model="question"
                class="input"
                rows="3"
                maxlength="1000"
                placeholder="例如：比较所选论文的实验设置与评估指标，并标明页码出处"
                :disabled="submitting"
              />
            </div>

            <div class="form-inline">
              <button
                id="research-start-btn"
                type="submit"
                class="btn btn-primary"
                :disabled="submitting || activeTask?.status === 'running'"
              >
                {{ submitting ? '启动中…' : '开始深度查阅' }}
              </button>
              <button
                v-if="activeTask?.status === 'running'"
                id="research-stop-btn"
                type="button"
                class="btn btn-danger-outline"
                :disabled="stopping"
                @click="onStopResearch"
              >
                {{ stopping ? '停止中…' : '停止查阅' }}
              </button>
            </div>
          </form>
        </section>

        <section v-if="activeTask" class="card">
          <div class="page-head" style="margin-bottom: 12px">
            <div>
              <h2 class="card-title" style="margin-bottom: 4px">{{ activeTask.question }}</h2>
              <span class="muted">
                步数上限 {{ activeTask.stepLimit }} 步 · 已记录 {{ activeTask.steps.length }} 步
              </span>
            </div>
            <span :class="['badge', researchStatusBadgeClass(activeTask.status)]">
              {{ researchStatusLabel(activeTask.status) }}
            </span>
          </div>

          <div v-if="activeTask.failedStep" class="alert alert-error">
            第 {{ activeTask.failedStep }} 步执行失败，已完成的前置步骤保留如下。如需重查请发起新任务。
          </div>

          <div v-if="activeTask.steps.length === 0" class="muted">等待执行首个查阅步骤…</div>
          <div v-else style="display: flex; flex-direction: column; gap: 10px">
            <div
              v-for="step in activeTask.steps"
              :key="step.id"
              style="padding: 10px 12px; border: 1px solid var(--border); border-radius: 6px"
            >
              <div class="form-inline" style="justify-content: space-between; margin-bottom: 6px">
                <div>
                  <strong>第 {{ step.position }} 步 · {{ step.actionLabel || researchActionLabel(step.action) }}</strong>
                  <span v-if="step.elapsedMs !== null" class="muted" style="margin-left: 8px">
                    {{ step.elapsedMs }} ms
                  </span>
                </div>
                <span :class="['badge', researchStatusBadgeClass(step.status)]">
                  {{ researchStatusLabel(step.status) }}
                </span>
              </div>
              <div v-if="step.resultRefs.length > 0" class="form-inline" style="flex-wrap: wrap; gap: 6px">
                <template v-for="(ref, idx) in step.resultRefs" :key="`${step.id}-${idx}`">
                  <RouterLink
                    v-if="ref.documentId"
                    class="badge"
                    :to="{ path: `/documents/${ref.documentId}/reading`, query: { page: String(Math.max(1, ref.pageStart || 1)) } }"
                  >
                    {{ ref.alias ? `[${ref.alias}] ` : '' }}{{ ref.title }}{{ ref.pageStart > 0 ? ` · 第 ${ref.pageStart} 页` : '' }}
                  </RouterLink>
                  <span v-else class="badge">{{ ref.title }}</span>
                </template>
              </div>
            </div>
          </div>

          <div v-if="activeTask.answer" style="margin-top: 16px; padding-top: 14px; border-top: 1px solid var(--border)">
            <h3 class="card-title">最终整理回答</h3>
            <div style="white-space: pre-wrap; line-height: 1.7">{{ activeTask.answer }}</div>
            <CitationList v-if="activeCitations.length > 0" :citations="activeCitations" />
          </div>
        </section>
      </div>
    </div>
  </div>
</template>
