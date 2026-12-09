<script setup lang="ts">
import { ref } from 'vue';
import { confirmPreference, createPreference, deletePreference } from '../../api/endpoints';
import { ApiError } from '../../api/http';
import type { UserPreference } from '../../api/types';
import {
  preferenceKindLabel,
  preferenceStatusLabel,
  validatePreferenceInput,
  type PreferenceKind,
} from '../../lib/preferences';
import { formatBeijingTime } from '../../lib/time';

const props = defineProps<{
  items: UserPreference[];
  loading: boolean;
  loadError: string;
}>();

const emit = defineEmits<{
  'update:items': [items: UserPreference[]];
}>();

const prefKind = ref<PreferenceKind>('language');
const prefValue = ref('');
const prefSaving = ref(false);
const prefActingId = ref<string | null>(null);
const prefError = ref('');

async function onCreatePreference(): Promise<void> {
  prefError.value = '';
  const v = validatePreferenceInput({ kind: prefKind.value, value: prefValue.value });
  if (!v.ok) {
    prefError.value = v.message;
    return;
  }
  prefSaving.value = true;
  try {
    const created = await createPreference({ kind: v.kind, value: v.value });
    const exists = props.items.some((item) => item.id === created.id);
    if (!exists) {
      emit('update:items', [created, ...props.items]);
    }
    prefValue.value = '';
  } catch (err) {
    prefError.value = err instanceof ApiError ? err.message : '记录偏好失败';
  } finally {
    prefSaving.value = false;
  }
}

async function onConfirmPreference(id: string): Promise<void> {
  prefError.value = '';
  prefActingId.value = id;
  try {
    const confirmed = await confirmPreference(id);
    emit(
      'update:items',
      props.items
        .filter((item) => item.id === id || !(item.kind === confirmed.kind && item.status === 'confirmed'))
        .map((item) => (item.id === id ? confirmed : item)),
    );
  } catch (err) {
    prefError.value = err instanceof ApiError ? err.message : '确认偏好失败';
  } finally {
    prefActingId.value = null;
  }
}

async function onDeletePreference(id: string): Promise<void> {
  prefError.value = '';
  prefActingId.value = id;
  try {
    await deletePreference(id);
    emit(
      'update:items',
      props.items.filter((item) => item.id !== id),
    );
  } catch (err) {
    prefError.value = err instanceof ApiError ? err.message : '删除偏好失败';
  } finally {
    prefActingId.value = null;
  }
}
</script>

<template>
  <section class="card">
    <div class="page-head" style="margin-bottom: 12px">
      <div>
        <h2 class="card-title" style="margin-bottom: 4px">使用偏好</h2>
        <p class="muted" style="margin: 0">
          记录称呼方式或回答语言偏好。新增及自动识别的条目在您点击确认生效前不会影响问答，删除后立即停用。
        </p>
      </div>
    </div>

    <form class="form-inline" style="gap: 10px; align-items: flex-end; margin-bottom: 14px" @submit.prevent="onCreatePreference">
      <div>
        <label for="pref-kind">偏好类型</label>
        <select id="pref-kind" v-model="prefKind" class="select" style="min-width: 120px" :disabled="prefSaving">
          <option value="language">回答语言</option>
          <option value="address">称呼方式</option>
        </select>
      </div>
      <div style="flex: 1 1 240px">
        <label for="pref-value">偏好内容</label>
        <input
          id="pref-value"
          v-model="prefValue"
          class="input"
          maxlength="80"
          placeholder="例如：英文、简体中文、李同学"
          :disabled="prefSaving"
        />
      </div>
      <button type="submit" class="btn btn-primary" :disabled="prefSaving" data-testid="add-pref-btn">
        {{ prefSaving ? '保存中…' : '记录偏好' }}
      </button>
    </form>

    <div v-if="prefError || loadError" class="alert alert-error">{{ prefError || loadError }}</div>

    <div v-if="loading" class="muted">正在加载使用偏好…</div>
    <div v-else-if="items.length === 0" class="empty-state">暂无使用偏好条目</div>
    <div v-else class="table-wrap">
      <table class="table">
        <thead>
          <tr>
            <th>类型</th>
            <th>内容</th>
            <th>状态</th>
            <th>更新时间</th>
            <th style="text-align: right">操作</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="item in items" :key="item.id" :data-testid="`pref-row-${item.id}`">
            <td>{{ preferenceKindLabel(item.kind) }}</td>
            <td>{{ item.value }}</td>
            <td>
              <span
                class="badge"
                :class="item.status === 'confirmed' ? 'badge-success' : 'badge-warn'"
                :data-testid="`pref-status-${item.id}`"
              >
                {{ preferenceStatusLabel(item.status) }}
              </span>
            </td>
            <td>{{ formatBeijingTime(item.updatedAt) }}</td>
            <td style="text-align: right">
              <div class="form-inline" style="justify-content: flex-end; gap: 6px">
                <button
                  v-if="item.status === 'pending'"
                  type="button"
                  class="btn btn-primary btn-sm"
                  :disabled="prefActingId === item.id"
                  :data-testid="`confirm-pref-${item.id}`"
                  @click="onConfirmPreference(item.id)"
                >
                  确认生效
                </button>
                <button
                  type="button"
                  class="btn btn-danger-outline btn-sm"
                  :disabled="prefActingId === item.id"
                  :data-testid="`delete-pref-${item.id}`"
                  @click="onDeletePreference(item.id)"
                >
                  删除
                </button>
              </div>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
  </section>
</template>
