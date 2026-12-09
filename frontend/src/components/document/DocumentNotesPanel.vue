<script setup lang="ts">
import { ref, watch } from 'vue';
import { RouterLink } from 'vue-router';
import {
  generateNoteDraft,
  getDocumentNote,
  listNoteVersions,
  saveDocumentNote,
} from '../../api/endpoints';
import { ApiError } from '../../api/http';
import type { DocumentNote, NoteDraft, NoteVersion } from '../../api/types';
import { formatNoteCitationLabel, readingPageTarget } from '../../lib/notes';
import { formatBeijingTime } from '../../lib/time';

const props = defineProps<{
  docId: string;
  docStatus: string;
}>();

const savedNote = ref<DocumentNote | null>(null);
const noteDraft = ref<NoteDraft | null>(null);
const noteLoading = ref(false);
const noteGenerating = ref(false);
const noteSaving = ref(false);
const noteError = ref('');
const noteMsg = ref('');
const showNoteHistory = ref(false);
const noteVersions = ref<NoteVersion[]>([]);
const noteVersionsLoading = ref(false);

async function loadNote(): Promise<void> {
  if (props.docStatus !== '已完成') {
    return;
  }
  noteLoading.value = true;
  noteError.value = '';
  try {
    savedNote.value = await getDocumentNote(props.docId);
  } catch (err) {
    noteError.value = err instanceof ApiError ? err.message : '加载阅读要点失败';
  } finally {
    noteLoading.value = false;
  }
}

watch(
  () => [props.docId, props.docStatus] as const,
  ([, status]) => {
    noteDraft.value = null;
    showNoteHistory.value = false;
    noteVersions.value = [];
    if (status === '已完成') {
      void loadNote();
    } else {
      savedNote.value = null;
    }
  },
  { immediate: true },
);

async function onGenerateNoteDraft(): Promise<void> {
  noteGenerating.value = true;
  noteError.value = '';
  noteMsg.value = '';
  try {
    noteDraft.value = await generateNoteDraft(props.docId);
  } catch (err) {
    noteError.value = err instanceof ApiError ? err.message : '生成阅读要点失败';
  } finally {
    noteGenerating.value = false;
  }
}

async function onSaveNoteDraft(): Promise<void> {
  if (!noteDraft.value) {
    return;
  }
  noteSaving.value = true;
  noteError.value = '';
  noteMsg.value = '';
  try {
    const saved = await saveDocumentNote(props.docId, noteDraft.value.sections);
    savedNote.value = saved;
    noteDraft.value = null;
    noteMsg.value = `阅读要点已保存为 v${saved.versionNo}`;
    if (showNoteHistory.value) {
      noteVersions.value = await listNoteVersions(saved.id);
    }
  } catch (err) {
    noteError.value = err instanceof ApiError ? err.message : '保存阅读要点失败';
  } finally {
    noteSaving.value = false;
  }
}

function onDiscardNoteDraft(): void {
  noteDraft.value = null;
  noteError.value = '';
}

async function toggleNoteHistory(): Promise<void> {
  if (!savedNote.value) {
    return;
  }
  if (showNoteHistory.value) {
    showNoteHistory.value = false;
    return;
  }
  showNoteHistory.value = true;
  noteVersionsLoading.value = true;
  noteError.value = '';
  try {
    noteVersions.value = await listNoteVersions(savedNote.value.id);
  } catch (err) {
    noteError.value = err instanceof ApiError ? err.message : '加载要点历史版本失败';
  } finally {
    noteVersionsLoading.value = false;
  }
}
</script>

<template>
  <section id="notes" class="card">
    <div class="page-head" style="margin-bottom: 12px">
      <div class="form-inline" style="gap: 10px">
        <h2 class="card-title" style="margin: 0">阅读要点</h2>
        <span v-if="savedNote" class="badge badge-success">v{{ savedNote.versionNo }}</span>
      </div>
      <div class="form-inline" style="gap: 8px">
        <button
          v-if="props.docStatus !== '已完成'"
          type="button"
          class="btn"
          disabled
          title="资料尚未完成，暂不可生成阅读要点"
        >
          生成要点（未就绪）
        </button>
        <template v-else>
          <button
            type="button"
            class="btn btn-primary"
            :disabled="noteGenerating || noteSaving"
            @click="onGenerateNoteDraft"
          >
            {{ noteGenerating ? '正在生成要点…' : savedNote ? '重新生成' : '生成要点' }}
          </button>
          <button
            v-if="savedNote"
            type="button"
            class="btn btn-sm"
            :disabled="noteVersionsLoading"
            @click="toggleNoteHistory"
          >
            {{ showNoteHistory ? '收起历史' : '历史版本' }}
          </button>
        </template>
      </div>
    </div>

    <div v-if="noteError" class="alert alert-error">{{ noteError }}</div>
    <div v-if="noteMsg" class="alert alert-success">{{ noteMsg }}</div>

    <div v-if="props.docStatus !== '已完成'" class="empty-state">
      资料尚未完成，完成后可生成研究问题、方法、实验设置、主要结论与局限性五小节阅读要点。
    </div>
    <p v-else-if="noteLoading" class="muted">正在加载已保存的阅读要点…</p>

    <template v-else-if="noteDraft">
      <div class="alert alert-info form-inline" style="justify-content: space-between; gap: 12px">
        <span>
          已生成五小节草稿（未保存）{{ noteDraft.segmented ? '· 已自动分段汇总长文' : '' }}
        </span>
        <div class="form-inline" style="gap: 8px">
          <button
            type="button"
            class="btn btn-primary btn-sm"
            :disabled="noteSaving"
            @click="onSaveNoteDraft"
          >
            {{ noteSaving ? '保存中…' : '保存要点' }}
          </button>
          <button
            type="button"
            class="btn btn-sm"
            :disabled="noteSaving"
            @click="onDiscardNoteDraft"
          >
            放弃草稿
          </button>
        </div>
      </div>

      <div class="panel-stack">
        <article v-for="sec in noteDraft.sections" :key="sec.key" class="chunk-card">
          <div class="chunk-meta">
            <strong>{{ sec.title }}</strong>
            <div class="form-inline" style="gap: 6px">
              <RouterLink
                v-for="(cite, idx) in sec.citations"
                :key="`${cite.chunkId}-${idx}`"
                class="citation-btn"
                :to="readingPageTarget(props.docId, cite.pageStart)"
              >
                {{ formatNoteCitationLabel(cite.pageStart) }}
              </RouterLink>
            </div>
          </div>
          <div class="chunk-body">{{ sec.content }}</div>
        </article>
      </div>
    </template>

    <template v-else-if="savedNote">
      <div class="meta-row" style="margin-bottom: 12px">
        <span>当前版本 v{{ savedNote.versionNo }}</span>
        <span>·</span>
        <span>保存于 {{ formatBeijingTime(savedNote.updatedAt) }}</span>
      </div>
      <div class="panel-stack">
        <article v-for="sec in savedNote.sections" :key="sec.key" class="chunk-card">
          <div class="chunk-meta">
            <strong>{{ sec.title }}</strong>
            <div class="form-inline" style="gap: 6px">
              <RouterLink
                v-for="(cite, idx) in sec.citations"
                :key="`${cite.chunkId}-${idx}`"
                class="citation-btn"
                :to="readingPageTarget(props.docId, cite.pageStart)"
              >
                {{ formatNoteCitationLabel(cite.pageStart) }}
              </RouterLink>
            </div>
          </div>
          <div class="chunk-body">{{ sec.content }}</div>
        </article>
      </div>
    </template>

    <div v-else class="empty-state">
      点击「生成要点」提取研究问题、方法、实验设置、主要结论与局限性。
    </div>

    <div v-if="showNoteHistory && savedNote" class="chunk-revision-list" style="margin-top: 14px">
      <p v-if="noteVersionsLoading" class="muted">正在加载历史版本…</p>
      <div
        v-for="ver in noteVersions"
        v-else
        :key="ver.id"
        class="chunk-revision-item"
      >
        <div class="meta-row" style="margin-bottom: 6px">
          <span>v{{ ver.versionNo }}</span>
          <span>·</span>
          <span>{{ formatBeijingTime(ver.createdAt) }}</span>
        </div>
        <div v-for="sec in ver.sections" :key="sec.key" style="margin-bottom: 6px">
          <strong>{{ sec.title }}：</strong>{{ sec.content }}
          <span v-for="(c, idx) in sec.citations" :key="`${c.chunkId}-${idx}`" class="muted">
            [{{ formatNoteCitationLabel(c.pageStart) }}]
          </span>
        </div>
      </div>
    </div>
  </section>
</template>
