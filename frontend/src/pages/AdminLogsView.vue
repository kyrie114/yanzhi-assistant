<script setup lang="ts">
import { computed, onMounted, ref } from 'vue';
import { downloadAdminFeedbackCSV, getAdminLogs } from '../api/endpoints';
import { ApiError } from '../api/http';
import type { AdminLogItem, AdminLogType } from '../api/types';
import { ADMIN_LOG_PAGE_SIZE, logTypeLabel, totalLogPages } from '../lib/observe';
import { formatBeijingTime } from '../lib/time';

const LOG_TYPES: ReadonlyArray<{ value: AdminLogType; label: string }> = [
  { value: 'request', label: '请求日志' },
  { value: 'ingest', label: '入库任务' },
  { value: 'graph', label: '图谱抽取' },
  { value: 'research', label: '深度查阅' },
  { value: 'model', label: '模型调用' },
];

const selectedType = ref<AdminLogType>('request');
const userIdFilter = ref('');
const fromFilter = ref('');
const toFilter = ref('');
const page = ref(1);

const loading = ref(false);
const exportingFeedback = ref(false);
const errorMsg = ref('');
const items = ref<AdminLogItem[]>([]);
const total = ref(0);

const totalPages = computed(() => totalLogPages(total.value));

async function fetchLogs(targetPage: number): Promise<void> {
  loading.value = true;
  errorMsg.value = '';
  try {
    const res = await getAdminLogs({
      type: selectedType.value,
      userId: userIdFilter.value,
      from: fromFilter.value,
      to: toFilter.value,
      page: targetPage,
    });
    items.value = res.items;
    total.value = res.total;
    page.value = res.page;
  } catch (err) {
    errorMsg.value = err instanceof ApiError ? err.message : '加载运行日志失败';
  } finally {
    loading.value = false;
  }
}

function onSubmitFilter(): void {
  void fetchLogs(1);
}

function onResetFilter(): void {
  selectedType.value = 'request';
  userIdFilter.value = '';
  fromFilter.value = '';
  toFilter.value = '';
  void fetchLogs(1);
}

async function onExportFeedback(): Promise<void> {
  exportingFeedback.value = true;
  errorMsg.value = '';
  try {
    await downloadAdminFeedbackCSV({
      from: fromFilter.value,
      to: toFilter.value,
    });
  } catch (err) {
    errorMsg.value = err instanceof ApiError ? err.message : '导出反馈汇总失败';
  } finally {
    exportingFeedback.value = false;
  }
}

onMounted(() => {
  void fetchLogs(1);
});
</script>

<template>
  <div>
    <div class="page-head">
      <div>
        <h1 class="page-title">运行日志</h1>
        <p class="muted">按日志类型、用户标识与时间窗口检索脱敏运行摘要，每页固定 {{ ADMIN_LOG_PAGE_SIZE }} 条。</p>
      </div>
      <div class="form-inline">
        <button
          type="button"
          class="btn btn-sm"
          :disabled="exportingFeedback"
          data-testid="export-feedback-btn"
          @click="onExportFeedback"
        >
          {{ exportingFeedback ? '导出中…' : '导出反馈汇总 (CSV)' }}
        </button>
      </div>
    </div>

    <section class="card">
      <form class="form-inline" style="flex-wrap: wrap; align-items: flex-end; gap: 12px" @submit.prevent="onSubmitFilter">
        <div>
          <label for="log-type">日志类型</label>
          <select id="log-type" v-model="selectedType" class="input" style="min-width: 140px">
            <option v-for="opt in LOG_TYPES" :key="opt.value" :value="opt.value">{{ opt.label }}</option>
          </select>
        </div>

        <div>
          <label for="log-user-id">用户 ID</label>
          <input id="log-user-id" v-model="userIdFilter" class="input" placeholder="可选，精确匹配 user_id" style="min-width: 220px" />
        </div>

        <div>
          <label for="log-from">起始时间</label>
          <input id="log-from" v-model="fromFilter" class="input" placeholder="YYYY-MM-DD 或 RFC3339" style="min-width: 180px" />
        </div>

        <div>
          <label for="log-to">结束时间</label>
          <input id="log-to" v-model="toFilter" class="input" placeholder="YYYY-MM-DD 或 RFC3339" style="min-width: 180px" />
        </div>

        <div class="form-inline">
          <button type="submit" class="btn btn-primary" :disabled="loading">查询</button>
          <button type="button" class="btn" :disabled="loading" @click="onResetFilter">重置</button>
        </div>
      </form>
    </section>

    <div v-if="errorMsg" class="alert alert-error">{{ errorMsg }}</div>

    <section class="card">
      <div class="form-inline" style="justify-content: space-between; margin-bottom: 12px">
        <span class="muted">共 {{ total }} 条 · 第 {{ page }} / {{ totalPages }} 页</span>
        <div class="form-inline">
          <button type="button" class="btn btn-sm" :disabled="loading || page <= 1" @click="fetchLogs(page - 1)">
            上一页
          </button>
          <button
            type="button"
            class="btn btn-sm"
            :disabled="loading || page >= totalPages"
            @click="fetchLogs(page + 1)"
          >
            下一页
          </button>
        </div>
      </div>

      <div v-if="loading && items.length === 0" class="muted">正在加载运行日志…</div>
      <div v-else-if="items.length === 0" class="muted">当前筛选条件下暂无运行日志。</div>
      <div v-else style="overflow-x: auto">
        <table class="table" style="width: 100%; border-collapse: collapse">
          <thead>
            <tr>
              <th style="text-align: left; padding: 8px; border-bottom: 1px solid var(--border)">时间</th>
              <th style="text-align: left; padding: 8px; border-bottom: 1px solid var(--border)">类型</th>
              <th style="text-align: left; padding: 8px; border-bottom: 1px solid var(--border)">状态</th>
              <th style="text-align: left; padding: 8px; border-bottom: 1px solid var(--border)">用户 ID</th>
              <th style="text-align: left; padding: 8px; border-bottom: 1px solid var(--border)">请求 ID</th>
              <th style="text-align: left; padding: 8px; border-bottom: 1px solid var(--border)">摘要</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="item in items" :key="item.id">
              <td style="padding: 8px; border-bottom: 1px solid var(--border); white-space: nowrap">
                {{ formatBeijingTime(item.createdAt) }}
              </td>
              <td style="padding: 8px; border-bottom: 1px solid var(--border); white-space: nowrap">
                <span class="badge">{{ logTypeLabel(item.type) }}</span>
              </td>
              <td style="padding: 8px; border-bottom: 1px solid var(--border); white-space: nowrap">
                <span class="badge">{{ item.status }}</span>
              </td>
              <td style="padding: 8px; border-bottom: 1px solid var(--border); font-family: monospace; font-size: 12px">
                {{ item.userId || '—' }}
              </td>
              <td style="padding: 8px; border-bottom: 1px solid var(--border); font-family: monospace; font-size: 12px">
                {{ item.requestId || '—' }}
              </td>
              <td style="padding: 8px; border-bottom: 1px solid var(--border); word-break: break-word">
                {{ item.summary }}
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>
  </div>
</template>
