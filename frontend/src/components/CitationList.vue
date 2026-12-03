<script setup lang="ts">
import { computed, reactive, ref } from 'vue';
import { RouterLink } from 'vue-router';
import { getChunkDetail } from '../api/endpoints';
import { ApiError } from '../api/http';
import type { ChunkDetail, Citation, ExternalSource } from '../api/types';

const props = withDefaults(
  defineProps<{
    citations: Citation[];
    externalSources?: ExternalSource[];
  }>(),
  {
    externalSources: () => [],
  },
);

function isSafeHttpUrl(raw: string): boolean {
  try {
    const parsed = new URL(raw);
    return parsed.protocol === 'http:' || parsed.protocol === 'https:';
  } catch {
    return false;
  }
}

const selectedKey = ref<string | null>(null);
const loadingKey = ref<string | null>(null);
const cache = reactive<Record<string, ChunkDetail>>({});
const errors = reactive<Record<string, string>>({});

const selectedCitation = computed(() => {
  if (!selectedKey.value) {
    return null;
  }
  return props.citations.find((c, idx) => keyOf(c, idx) === selectedKey.value) ?? null;
});
const selectedDetail = computed(() =>
  selectedKey.value ? (cache[selectedKey.value] ?? null) : null,
);
const selectedError = computed(() =>
  selectedKey.value ? (errors[selectedKey.value] ?? null) : null,
);

function isDeleted(c: Citation): boolean {
  return !c.documentId || !c.chunkId || c.label === '来源已删除';
}

function keyOf(c: Citation, idx: number): string {
  if (!c.documentId || !c.chunkId) {
    return `deleted-${idx}`;
  }
  return `${c.documentId}:${c.chunkId}`;
}

async function toggleCitation(c: Citation, idx: number): Promise<void> {
  if (isDeleted(c) || !c.documentId || !c.chunkId) {
    return;
  }
  const key = keyOf(c, idx);
  if (selectedKey.value === key) {
    selectedKey.value = null;
    return;
  }
  selectedKey.value = key;
  if (cache[key]) {
    return;
  }
  delete errors[key];
  loadingKey.value = key;
  try {
    cache[key] = await getChunkDetail(c.documentId, c.chunkId);
  } catch (err) {
    errors[key] = err instanceof ApiError ? err.message : '加载切块详情失败';
  } finally {
    if (loadingKey.value === key) {
      loadingKey.value = null;
    }
  }
}
</script>

<template>
  <div v-if="citations.length > 0 || externalSources.length > 0" class="citation-section">
    <template v-if="citations.length > 0">
      <div class="muted" style="margin-bottom: 6px; font-weight: 600">库内出处</div>
      <div class="tag-chip-list">
        <template v-for="(c, idx) in citations" :key="keyOf(c, idx)">
          <span v-if="c.origin === 'faq'" class="badge badge-info">{{ c.label || '来自 FAQ' }}</span>
          <span v-else-if="isDeleted(c)" class="badge">来源已删除</span>
          <button
            v-else
            type="button"
            class="citation-btn"
            :class="{ active: selectedKey === keyOf(c, idx) }"
            @click="toggleCitation(c, idx)"
          >
            <span>{{ c.label }}</span>
            <span v-if="c.graphSupplement" class="badge badge-warn">图谱补充</span>
          </button>
        </template>
      </div>
    </template>
    <div v-else class="muted" style="margin-bottom: 6px">
      库内出处：无（未在知识库中找到直接依据）
    </div>

    <div v-if="externalSources.length > 0" style="margin-top: 10px">
      <div class="muted" style="margin-bottom: 6px; font-weight: 600">公开网页参考</div>
      <div class="tag-chip-list">
        <template v-for="(src, idx) in externalSources" :key="src.url + idx">
          <a
            v-if="isSafeHttpUrl(src.url)"
            :href="src.url"
            target="_blank"
            rel="noopener noreferrer"
            class="citation-btn"
          >
            {{ src.title }}
          </a>
          <span v-else class="badge">{{ src.title }}</span>
        </template>
      </div>
    </div>

    <div v-if="selectedKey && loadingKey === selectedKey" class="citation-detail muted">
      正在加载切块原文…
    </div>
    <div v-else-if="selectedError" class="citation-detail alert-error">
      {{ selectedError }}
    </div>
    <div v-else-if="selectedDetail" class="citation-detail">
      <div class="form-inline" style="justify-content: space-between; margin-bottom: 6px">
        <span style="font-weight: 600">
          第 {{ selectedDetail.pageStart }} 页 · 命中片段
        </span>
        <RouterLink
          v-if="selectedCitation?.documentId"
          class="btn btn-sm"
          :to="`/documents/${selectedCitation.documentId}/reading?page=${selectedDetail.pageStart}`"
        >
          按页对照阅读（第 {{ selectedDetail.pageStart }} 页）
        </RouterLink>
      </div>
      <div>{{ selectedDetail.text }}</div>
      <template
        v-if="
          selectedDetail.parentText &&
          selectedDetail.parentText.trim() !== selectedDetail.text.trim()
        "
      >
        <div style="font-weight: 600; margin: 10px 0 4px">所属父段落</div>
        <div class="muted" style="color: var(--text)">{{ selectedDetail.parentText }}</div>
      </template>
    </div>
  </div>
</template>
