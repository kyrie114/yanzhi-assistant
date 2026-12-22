<script setup lang="ts">
import type { Doc, KB, QAScope, Tag } from '../../api/types';

type ScopeType = QAScope['type'];

const props = defineProps<{
  scopeType: ScopeType;
  selectedKbId: string;
  selectedTagIds: string[];
  selectedDocIds: string[];
  kbs: KB[];
  tags: Tag[];
  readyDocs: Doc[];
}>();

const emit = defineEmits<{
  'update:scopeType': [value: ScopeType];
  'update:selectedKbId': [value: string];
  'update:selectedTagIds': [value: string[]];
  'update:selectedDocIds': [value: string[]];
}>();

function toggleId(list: string[], id: string): string[] {
  return list.includes(id) ? list.filter((item) => item !== id) : [...list, id];
}
</script>

<template>
  <div class="qa-scope-strip">
    <div class="qa-scope-strip-inner">
      <div class="qa-scope-row">
        <div class="form-inline" style="gap: 6px; color: var(--text-muted); font-size: 12.5px; font-weight: 500; flex-shrink: 0">
          <svg width="14" height="14" viewBox="0 0 24 24" fill="none" aria-hidden="true">
            <ellipse cx="12" cy="5.5" rx="7.5" ry="3" stroke="currentColor" stroke-width="1.7" />
            <path d="M4.5 5.5v6c0 1.66 3.36 3 7.5 3s7.5-1.34 7.5-3v-6" stroke="currentColor" stroke-width="1.7" />
            <path d="M4.5 11.5v6c0 1.66 3.36 3 7.5 3s7.5-1.34 7.5-3v-6" stroke="currentColor" stroke-width="1.7" />
          </svg>
          <span>范围</span>
        </div>

        <div class="segmented qa-scope-segmented" role="radiogroup" aria-label="检索范围">
          <label class="segmented-item" :class="{ active: props.scopeType === 'all' }">
            <input
              type="radio"
              name="qa-scope-type"
              value="all"
              :checked="props.scopeType === 'all'"
              @change="emit('update:scopeType', 'all')"
            />
            <span>全部资料</span>
          </label>
          <label class="segmented-item" :class="{ active: props.scopeType === 'kb' }">
            <input
              type="radio"
              name="qa-scope-type"
              value="kb"
              :checked="props.scopeType === 'kb'"
              @change="emit('update:scopeType', 'kb')"
            />
            <span>知识库</span>
          </label>
          <label class="segmented-item" :class="{ active: props.scopeType === 'tags' }">
            <input
              type="radio"
              name="qa-scope-type"
              value="tags"
              :checked="props.scopeType === 'tags'"
              @change="emit('update:scopeType', 'tags')"
            />
            <span>标签</span>
          </label>
          <label class="segmented-item" :class="{ active: props.scopeType === 'documents' }">
            <input
              type="radio"
              name="qa-scope-type"
              value="documents"
              :checked="props.scopeType === 'documents'"
              @change="emit('update:scopeType', 'documents')"
            />
            <span>资料</span>
          </label>
        </div>

        <select
          v-if="props.scopeType === 'kb'"
          :value="props.selectedKbId"
          class="select qa-scope-select"
          @change="emit('update:selectedKbId', ($event.target as HTMLSelectElement).value)"
        >
          <option value="">请选择知识库</option>
          <option v-for="kb in props.kbs" :key="kb.id" :value="kb.id">
            {{ kb.name }}（{{ kb.readyCount }}/{{ kb.documentCount }}）
          </option>
        </select>
      </div>

      <div v-if="props.scopeType === 'tags'" style="margin-top: 8px">
        <div v-if="props.tags.length === 0" class="muted">暂无标签</div>
        <div v-else class="tag-chip-list">
          <label
            v-for="t in props.tags"
            :key="t.id"
            class="checkbox-chip"
            :class="{ active: props.selectedTagIds.includes(t.id) }"
          >
            <input
              type="checkbox"
              :checked="props.selectedTagIds.includes(t.id)"
              @change="emit('update:selectedTagIds', toggleId(props.selectedTagIds, t.id))"
            />
            <span>{{ t.name }}</span>
          </label>
        </div>
      </div>

      <div v-else-if="props.scopeType === 'documents'" style="margin-top: 8px">
        <div v-if="props.readyDocs.length === 0" class="muted">暂无已完成的资料</div>
        <div v-else class="tag-chip-list">
          <label
            v-for="d in props.readyDocs"
            :key="d.id"
            class="checkbox-chip"
            :class="{ active: props.selectedDocIds.includes(d.id) }"
          >
            <input
              type="checkbox"
              :checked="props.selectedDocIds.includes(d.id)"
              @change="emit('update:selectedDocIds', toggleId(props.selectedDocIds, d.id))"
            />
            <span>{{ d.title }}</span>
          </label>
        </div>
      </div>
    </div>
  </div>
</template>
