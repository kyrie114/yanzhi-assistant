<script setup lang="ts">
import { ref } from 'vue';
import { createKBFAQ, deleteFAQ, updateFAQ } from '../../api/endpoints';
import { ApiError } from '../../api/http';
import type { FAQItem } from '../../api/types';
import { formatLineList, parseLineList } from '../../lib/faq';

const props = defineProps<{
  kbId: string;
  items: FAQItem[];
  loading: boolean;
}>();

const emit = defineEmits<{
  'update:items': [items: FAQItem[]];
}>();

const faqQuestion = ref('');
const faqAnswer = ref('');
const faqSimilarText = ref('');
const faqNegativeText = ref('');
const editingFaqId = ref<string | null>(null);
const deletingFaqId = ref<string | null>(null);
const faqSaving = ref(false);
const faqError = ref('');
const faqMsg = ref('');

function startEditFAQ(item: FAQItem): void {
  editingFaqId.value = item.id;
  deletingFaqId.value = null;
  faqQuestion.value = item.question;
  faqAnswer.value = item.answer;
  faqSimilarText.value = formatLineList(item.similar);
  faqNegativeText.value = formatLineList(item.negative);
  faqError.value = '';
  faqMsg.value = '';
}

function resetFAQForm(): void {
  editingFaqId.value = null;
  faqQuestion.value = '';
  faqAnswer.value = '';
  faqSimilarText.value = '';
  faqNegativeText.value = '';
}

async function onSubmitFAQ(): Promise<void> {
  faqError.value = '';
  faqMsg.value = '';
  const question = faqQuestion.value.trim();
  const answer = faqAnswer.value.trim();
  if (!question || !answer) {
    faqError.value = '请填写标准问与标准答案';
    return;
  }
  const payload = {
    question,
    answer,
    similar: parseLineList(faqSimilarText.value),
    negative: parseLineList(faqNegativeText.value),
  };
  faqSaving.value = true;
  try {
    if (editingFaqId.value) {
      const updated = await updateFAQ(editingFaqId.value, payload);
      emit(
        'update:items',
        props.items.map((f) => (f.id === updated.id ? updated : f)),
      );
      faqMsg.value = `已更新 FAQ「${updated.question}」`;
    } else {
      const created = await createKBFAQ(props.kbId, payload);
      emit('update:items', [created, ...props.items]);
      faqMsg.value = `已新增 FAQ「${created.question}」`;
    }
    resetFAQForm();
  } catch (err) {
    faqError.value = err instanceof ApiError ? err.message : '保存 FAQ 失败';
  } finally {
    faqSaving.value = false;
  }
}

async function onConfirmDeleteFAQ(id: string): Promise<void> {
  faqError.value = '';
  faqMsg.value = '';
  faqSaving.value = true;
  try {
    await deleteFAQ(id);
    emit(
      'update:items',
      props.items.filter((f) => f.id !== id),
    );
    if (editingFaqId.value === id) {
      resetFAQForm();
    }
    deletingFaqId.value = null;
    faqMsg.value = 'FAQ 已删除';
  } catch (err) {
    faqError.value = err instanceof ApiError ? err.message : '删除 FAQ 失败';
  } finally {
    faqSaving.value = false;
  }
}
</script>

<template>
  <section id="faqs" class="card">
    <div class="page-head" style="margin-bottom: 12px">
      <div>
        <h2 class="card-title" style="margin-bottom: 4px">FAQ 问答库</h2>
        <p class="muted" style="margin: 0">高频标准问答会在检索前直接命中，不消耗生成模型额度。</p>
      </div>
    </div>

    <div v-if="faqError" class="alert alert-error">{{ faqError }}</div>
    <div v-if="faqMsg" class="alert alert-success">{{ faqMsg }}</div>

    <form style="margin-bottom: 18px" @submit.prevent="onSubmitFAQ">
      <div class="grid-2" style="gap: 12px">
        <div class="form-row">
          <label for="faq-question">标准问</label>
          <input
            id="faq-question"
            v-model="faqQuestion"
            class="input"
            maxlength="500"
            placeholder="例如：服务器地址"
            :disabled="faqSaving"
          />
        </div>
        <div class="form-row">
          <label for="faq-answer">标准答案</label>
          <input
            id="faq-answer"
            v-model="faqAnswer"
            class="input"
            maxlength="4000"
            placeholder="例如：10.0.0.8"
            :disabled="faqSaving"
          />
        </div>
      </div>
      <div class="grid-2" style="gap: 12px">
        <div class="form-row">
          <label for="faq-similar">相似问法（每行一条，可选）</label>
          <textarea
            id="faq-similar"
            v-model="faqSimilarText"
            class="textarea"
            rows="2"
            placeholder="例如：实验室机器在哪"
            :disabled="faqSaving"
          />
        </div>
        <div class="form-row">
          <label for="faq-negative">不应命中的问法（每行一条，可选）</label>
          <textarea
            id="faq-negative"
            v-model="faqNegativeText"
            class="textarea"
            rows="2"
            placeholder="例如：服务器论文用了什么数据集"
            :disabled="faqSaving"
          />
        </div>
      </div>
      <div class="form-inline" style="gap: 8px">
        <button type="submit" class="btn btn-primary" :disabled="faqSaving">
          {{ faqSaving ? '保存中…' : editingFaqId ? '保存修改' : '新增 FAQ' }}
        </button>
        <button
          v-if="editingFaqId"
          type="button"
          class="btn"
          :disabled="faqSaving"
          @click="resetFAQForm"
        >
          取消编辑
        </button>
      </div>
    </form>

    <div v-if="loading" class="muted">正在加载 FAQ 列表…</div>
    <div v-else-if="items.length === 0" class="empty-state">暂无 FAQ 条目</div>
    <div v-else class="panel-stack">
      <article v-for="item in items" :key="item.id" class="chunk-card">
        <div class="chunk-meta">
          <strong>{{ item.question }}</strong>
          <div class="form-inline" style="gap: 6px">
            <template v-if="deletingFaqId === item.id">
              <span class="muted">确认删除？</span>
              <button
                type="button"
                class="btn btn-danger btn-sm"
                :disabled="faqSaving"
                @click="onConfirmDeleteFAQ(item.id)"
              >
                确认删除
              </button>
              <button
                type="button"
                class="btn btn-sm"
                :disabled="faqSaving"
                @click="deletingFaqId = null"
              >
                取消
              </button>
            </template>
            <template v-else>
              <button type="button" class="btn btn-ghost btn-sm" :disabled="faqSaving" @click="startEditFAQ(item)">
                编辑
              </button>
              <button
                type="button"
                class="btn btn-danger-outline btn-sm"
                :disabled="faqSaving"
                @click="deletingFaqId = item.id"
              >
                删除
              </button>
            </template>
          </div>
        </div>
        <div class="chunk-body">{{ item.answer }}</div>
        <div v-if="item.similar.length > 0" class="meta-row" style="margin-top: 8px">
          <span>相似问法</span>
          <span v-for="s in item.similar" :key="s" class="badge badge-info">{{ s }}</span>
        </div>
        <div v-if="item.negative.length > 0" class="meta-row" style="margin-top: 6px">
          <span>不应命中</span>
          <span v-for="n in item.negative" :key="n" class="badge badge-warn">{{ n }}</span>
        </div>
      </article>
    </div>
  </section>
</template>
