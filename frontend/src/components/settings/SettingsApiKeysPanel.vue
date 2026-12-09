<script setup lang="ts">
import { ref } from 'vue';
import { createAPIKey, revokeAPIKey } from '../../api/endpoints';
import { ApiError } from '../../api/http';
import type { APIKeyRecord, CreatedAPIKey } from '../../api/types';
import { apiKeyStatusLabel, validateAPIKeyName } from '../../lib/apikeys';
import { formatBeijingTime } from '../../lib/time';

const props = defineProps<{
  items: APIKeyRecord[];
  loading: boolean;
  loadError: string;
}>();

const emit = defineEmits<{
  'update:items': [items: APIKeyRecord[]];
}>();

const apiKeyName = ref('');
const apiKeyCreating = ref(false);
const apiKeyError = ref('');
const newlyCreatedKey = ref<CreatedAPIKey | null>(null);
const copyNotice = ref('');
const revokingKeyId = ref<string | null>(null);

async function onCreateAPIKey(): Promise<void> {
  apiKeyError.value = '';
  copyNotice.value = '';
  const v = validateAPIKeyName(apiKeyName.value);
  if (!v.ok) {
    apiKeyError.value = v.message;
    return;
  }
  apiKeyCreating.value = true;
  try {
    const created = await createAPIKey(v.value);
    newlyCreatedKey.value = created;
    apiKeyName.value = '';
    emit('update:items', [created, ...props.items]);
  } catch (err) {
    apiKeyError.value = err instanceof ApiError ? err.message : '创建检索密钥失败';
  } finally {
    apiKeyCreating.value = false;
  }
}

async function onRevokeAPIKey(keyId: string): Promise<void> {
  apiKeyError.value = '';
  revokingKeyId.value = keyId;
  try {
    const updated = await revokeAPIKey(keyId);
    emit(
      'update:items',
      props.items.map((item) => (item.id === keyId ? updated : item)),
    );
  } catch (err) {
    apiKeyError.value = err instanceof ApiError ? err.message : '作废密钥失败';
  } finally {
    revokingKeyId.value = null;
  }
}

async function onCopyAPIKey(rawKey: string): Promise<void> {
  copyNotice.value = '';
  try {
    await navigator.clipboard.writeText(rawKey);
    copyNotice.value = '已复制到剪贴板';
  } catch {
    copyNotice.value = '请手动复制上方完整密钥';
  }
}
</script>

<template>
  <section class="card">
    <div class="page-head" style="margin-bottom: 12px">
      <div>
        <h2 class="card-title" style="margin-bottom: 4px">外部检索密钥</h2>
        <p class="muted" style="margin: 0">
          创建仅用于检索本人已完成知识库资料的 API Key。此密钥无法调用模型配置、下载原文或管理接口。
        </p>
      </div>
    </div>

    <form class="form-inline" style="gap: 10px; align-items: center; margin-bottom: 14px" @submit.prevent="onCreateAPIKey">
      <input
        id="apikey-name"
        v-model="apiKeyName"
        class="input"
        maxlength="60"
        placeholder="输入密钥名称（1-60 字符，如：本地检索脚本）"
        style="flex: 1 1 260px; width: auto; min-width: 220px"
        :disabled="apiKeyCreating"
      />
      <button type="submit" class="btn btn-primary" :disabled="apiKeyCreating" data-testid="create-apikey-btn">
        {{ apiKeyCreating ? '创建中…' : '创建密钥' }}
      </button>
    </form>

    <div v-if="apiKeyError || loadError" class="alert alert-error">{{ apiKeyError || loadError }}</div>

    <div
      v-if="newlyCreatedKey"
      class="alert alert-info"
      data-testid="created-apikey-banner"
      style="margin-bottom: 12px"
    >
      <div style="font-weight: 600; margin-bottom: 6px">请立即复制并妥善保存此密钥，关闭后将不再完整显示：</div>
      <div class="form-inline" style="gap: 8px; align-items: center">
        <code data-testid="created-apikey-value">{{ newlyCreatedKey.apiKey }}</code>
        <button type="button" class="btn btn-sm" @click="onCopyAPIKey(newlyCreatedKey.apiKey)">复制密钥</button>
        <button type="button" class="btn btn-sm btn-ghost" @click="newlyCreatedKey = null">我已保存</button>
        <span v-if="copyNotice" class="muted" style="font-size: 12px">{{ copyNotice }}</span>
      </div>
    </div>

    <div v-if="loading" class="muted">正在加载密钥列表…</div>
    <div v-else-if="items.length === 0" class="empty-state">暂无外部检索密钥</div>
    <div v-else class="table-wrap">
      <table class="table">
        <thead>
          <tr>
            <th>名称</th>
            <th>前缀</th>
            <th>状态</th>
            <th>创建时间</th>
            <th>最近使用</th>
            <th style="text-align: right">操作</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="item in items" :key="item.id" :data-testid="`apikey-row-${item.id}`">
            <td>{{ item.name }}</td>
            <td><code>{{ item.prefix }}</code></td>
            <td>
              <span
                class="badge"
                :class="item.status === 'active' ? 'badge-info' : 'badge-warn'"
                :data-testid="`apikey-status-${item.id}`"
              >
                {{ apiKeyStatusLabel(item.status) }}
              </span>
            </td>
            <td>{{ formatBeijingTime(item.createdAt) }}</td>
            <td>{{ item.lastUsedAt ? formatBeijingTime(item.lastUsedAt) : '尚未使用' }}</td>
            <td style="text-align: right">
              <button
                v-if="item.status === 'active'"
                type="button"
                class="btn btn-danger-outline btn-sm"
                :disabled="revokingKeyId === item.id"
                :data-testid="`revoke-apikey-${item.id}`"
                @click="onRevokeAPIKey(item.id)"
              >
                {{ revokingKeyId === item.id ? '作废中…' : '作废' }}
              </button>
              <span v-else class="muted">已作废</span>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
  </section>
</template>
