<script setup lang="ts">
import { ref } from 'vue';
import { createSyncSource, deleteSyncSource, runSyncSource } from '../../api/endpoints';
import { ApiError } from '../../api/http';
import type { SyncSource } from '../../api/types';
import { syncKindLabel, syncStatusLabel, validateSyncSourceInput, type SyncKind } from '../../lib/sync';

const props = defineProps<{
  kbId: string;
  items: SyncSource[];
  loading: boolean;
}>();

const emit = defineEmits<{
  'update:items': [items: SyncSource[]];
  synced: [];
}>();

const syncKind = ref<SyncKind>('rss');
const syncUrl = ref('');
const syncTitle = ref('');
const syncSubmitting = ref(false);
const syncingId = ref<string | null>(null);
const syncError = ref('');
const syncMsg = ref('');

async function onCreateSyncSource(): Promise<void> {
  syncError.value = '';
  syncMsg.value = '';
  const v = validateSyncSourceInput({
    kind: syncKind.value,
    url: syncUrl.value,
    title: syncTitle.value,
  });
  if (!v.ok) {
    syncError.value = v.message;
    return;
  }
  syncSubmitting.value = true;
  try {
    const created = await createSyncSource(props.kbId, {
      kind: v.kind,
      url: v.url,
      title: v.title,
    });
    emit('update:items', [created, ...props.items]);
    syncUrl.value = '';
    syncTitle.value = '';
    syncMsg.value = `已添加来源「${created.title}」`;
  } catch (err) {
    syncError.value = err instanceof ApiError ? err.message : '添加来源失败';
  } finally {
    syncSubmitting.value = false;
  }
}

async function onRunSync(sourceId: string): Promise<void> {
  syncError.value = '';
  syncMsg.value = '';
  syncingId.value = sourceId;
  try {
    const res = await runSyncSource(sourceId);
    emit(
      'update:items',
      props.items.map((s) => (s.id === sourceId ? res.source : s)),
    );
    if (res.source.status === 'failed') {
      syncError.value = res.source.lastError || res.message || '同步失败';
    } else if (res.skipped) {
      syncMsg.value = res.message || '今日已同步过，每天最多同步一次';
    } else {
      syncMsg.value = `同步完成，新增 ${res.createdCount} 份资料`;
      emit('synced');
    }
  } catch (err) {
    syncError.value = err instanceof ApiError ? err.message : '同步来源失败';
  } finally {
    syncingId.value = null;
  }
}

async function onDeleteSyncSource(sourceId: string): Promise<void> {
  syncError.value = '';
  syncMsg.value = '';
  syncingId.value = sourceId;
  try {
    await deleteSyncSource(sourceId);
    emit(
      'update:items',
      props.items.filter((s) => s.id !== sourceId),
    );
    syncMsg.value = '已移除来源同步';
  } catch (err) {
    syncError.value = err instanceof ApiError ? err.message : '移除来源失败';
  } finally {
    syncingId.value = null;
  }
}
</script>

<template>
  <section class="card">
    <div class="page-head" style="margin-bottom: 12px">
      <div>
        <h2 class="card-title" style="margin-bottom: 4px">来源同步（网页 / RSS）</h2>
        <p class="muted" style="margin: 0">
          添加公开网页或 RSS/Atom 订阅，系统每日最多同步一次；需要登录的页面会记为失败且不会保存成资料。
        </p>
      </div>
    </div>

    <form class="form-inline" style="gap: 10px; align-items: flex-end; margin-bottom: 14px" @submit.prevent="onCreateSyncSource">
      <div>
        <label for="sync-kind">来源类型</label>
        <select id="sync-kind" v-model="syncKind" class="select" style="min-width: 120px" :disabled="syncSubmitting">
          <option value="rss">RSS 订阅</option>
          <option value="webpage">网页地址</option>
        </select>
      </div>
      <div style="flex: 1 1 260px">
        <label for="sync-url">来源地址</label>
        <input
          id="sync-url"
          v-model="syncUrl"
          class="input"
          placeholder="https://example.edu.cn/feed.xml"
          :disabled="syncSubmitting"
        />
      </div>
      <div style="flex: 0 1 200px">
        <label for="sync-title">备注名称（可选）</label>
        <input
          id="sync-title"
          v-model="syncTitle"
          class="input"
          maxlength="120"
          placeholder="默认取域名"
          :disabled="syncSubmitting"
        />
      </div>
      <button type="submit" class="btn btn-primary" :disabled="syncSubmitting" data-testid="add-sync-btn">
        {{ syncSubmitting ? '添加中…' : '添加来源' }}
      </button>
    </form>

    <div v-if="syncError" class="alert alert-error">{{ syncError }}</div>
    <div v-if="syncMsg" class="alert alert-info">{{ syncMsg }}</div>

    <div v-if="loading" class="muted">正在加载来源列表…</div>
    <div v-else-if="items.length === 0" class="empty-state">暂无来源同步配置</div>
    <div v-else class="panel-stack">
      <article v-for="item in items" :key="item.id" class="chunk-card" :data-testid="`sync-row-${item.id}`">
        <div class="chunk-meta">
          <div class="form-inline" style="gap: 8px">
            <strong>{{ item.title }}</strong>
            <span class="muted">{{ syncKindLabel(item.kind) }}</span>
            <span
              class="badge"
              :class="item.status === 'ok' ? 'badge-success' : item.status === 'failed' ? 'badge-warn' : ''"
              :data-testid="`sync-status-${item.id}`"
            >
              {{ syncStatusLabel(item.status) }}
            </span>
          </div>
          <div class="form-inline" style="gap: 6px">
            <button
              type="button"
              class="btn btn-sm"
              :disabled="syncingId === item.id"
              :data-testid="`run-sync-${item.id}`"
              @click="onRunSync(item.id)"
            >
              {{ syncingId === item.id ? '同步中…' : '立即同步' }}
            </button>
            <button
              type="button"
              class="btn btn-danger-outline btn-sm"
              :disabled="syncingId === item.id"
              :data-testid="`delete-sync-${item.id}`"
              @click="onDeleteSyncSource(item.id)"
            >
              删除
            </button>
          </div>
        </div>
        <div class="muted" style="word-break: break-all">{{ item.url }}</div>
        <div v-if="item.lastError" class="alert alert-error" style="margin-top: 8px; margin-bottom: 0">
          {{ item.lastError }}
        </div>
      </article>
    </div>
  </section>
</template>
