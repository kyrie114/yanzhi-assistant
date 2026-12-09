<script setup lang="ts">
import { onMounted, ref } from 'vue';
import { RouterLink, useRouter } from 'vue-router';
import { createKB, listKBs, listTags } from '../api/endpoints';
import { ApiError } from '../api/http';
import type { KB, Tag } from '../api/types';
import TagManager from '../components/TagManager.vue';
import { validName } from '../lib/validate';

const router = useRouter();
const kbs = ref<KB[]>([]);
const tags = ref<Tag[]>([]);
const loading = ref(true);
const loadError = ref('');

const quickQuestion = ref('');
const newName = ref('');
const creating = ref(false);
const createError = ref('');

function onQuickAsk(): void {
  const q = quickQuestion.value.trim();
  void router.push(q ? { path: '/qa', query: { q } } : '/qa');
}

async function loadAll(): Promise<void> {
  loadError.value = '';
  try {
    const [kbList, tagList] = await Promise.all([listKBs(), listTags()]);
    kbs.value = kbList;
    tags.value = tagList;
  } catch (err) {
    loadError.value = err instanceof ApiError ? err.message : '加载知识库失败';
  } finally {
    loading.value = false;
  }
}

async function refreshTags(): Promise<void> {
  try {
    tags.value = await listTags();
  } catch (err) {
    loadError.value = err instanceof ApiError ? err.message : '刷新标签失败';
  }
}

async function onCreateKB(): Promise<void> {
  createError.value = '';
  const name = newName.value.trim();
  if (!validName(name)) {
    createError.value = '知识库名称需要 1 到 50 个字符';
    return;
  }
  creating.value = true;
  try {
    const created = await createKB(name);
    kbs.value = [created, ...kbs.value];
    newName.value = '';
  } catch (err) {
    createError.value = err instanceof ApiError ? err.message : '创建知识库失败';
  } finally {
    creating.value = false;
  }
}

onMounted(loadAll);
</script>

<template>
  <div>
    <div class="page-head">
      <div>
        <h1 class="page-title">我的知识库</h1>
        <p class="page-subtitle">集中管理文献资料、标签体系与知识图谱。</p>
      </div>
      <div class="form-inline">
        <RouterLink class="btn" to="/graph">全部图谱</RouterLink>
        <RouterLink class="btn btn-primary" to="/qa">进入对话</RouterLink>
      </div>
    </div>

    <div class="hero-ask-card">
      <div class="hero-ask-title">即时学术问答对话</div>
      <div class="muted">直接输入科研问题并带着文本进入多轮对话工作台，实时检索文献原页依据。</div>
      <div class="hero-ask-box">
        <svg width="18" height="18" viewBox="0 0 24 24" fill="none" style="color: var(--primary); flex-shrink: 0" aria-hidden="true">
          <path
            d="M12 3l2.2 5.4L20 10.6l-5.8 2.2L12 18.2l-2.2-5.4L4 10.6l5.8-2.2L12 3Z"
            stroke="currentColor"
            stroke-width="1.8"
            stroke-linejoin="round"
          />
        </svg>
        <input
          v-model="quickQuestion"
          type="text"
          class="hero-ask-input"
          maxlength="500"
          placeholder="快速向全部科研文献提问…"
          aria-label="快速向文献提问"
          @keydown.enter.prevent="onQuickAsk"
        />
        <kbd class="kbd-hint" aria-hidden="true">Enter</kbd>
        <button type="button" class="btn btn-primary" @click="onQuickAsk">进入对话</button>
      </div>
    </div>

    <div v-if="loadError" class="alert alert-error">{{ loadError }}</div>

    <div class="grid-2 kb-home-grid">
      <div class="panel-stack">
        <section class="card" style="margin-bottom: 0">
          <h2 class="card-title">新建知识库</h2>
          <div v-if="createError" class="alert alert-error">{{ createError }}</div>
          <form class="form-inline" @submit.prevent="onCreateKB">
            <input
              v-model="newName"
              class="input"
              style="flex: 1; min-width: 180px"
              maxlength="50"
              placeholder="输入知识库名称（1-50 字符）"
              :disabled="creating"
            />
            <button type="submit" class="btn btn-primary" :disabled="creating">
              {{ creating ? '创建中…' : '创建知识库' }}
            </button>
          </form>
        </section>

        <section class="card" style="margin-bottom: 0">
          <h2 class="card-title">知识库列表</h2>
          <div v-if="loading" class="muted">正在加载…</div>
          <div v-else-if="kbs.length === 0" class="empty-state">还没有知识库，请先创建一个。</div>
          <div v-else class="grid-auto">
            <article v-for="kb in kbs" :key="kb.id" class="kb-card">
              <div class="form-inline" style="justify-content: space-between; margin-bottom: 8px">
                <RouterLink
                  :to="`/kbs/${kb.id}`"
                  class="form-inline"
                  style="font-weight: 700; font-size: 15px; gap: 6px"
                >
                  <svg width="16" height="16" viewBox="0 0 24 24" fill="none" aria-hidden="true">
                    <path
                      d="M4 5.5A2.5 2.5 0 0 1 6.5 3H12v17H6.5A2.5 2.5 0 0 0 4 22V5.5Zm16 0A2.5 2.5 0 0 0 17.5 3H12v17h5.5a2.5 2.5 0 0 1 2.5 2V5.5Z"
                      stroke="currentColor"
                      stroke-width="1.8"
                      stroke-linejoin="round"
                    />
                  </svg>
                  <span>{{ kb.name }}</span>
                </RouterLink>
                <span class="badge" :class="kb.graphEnabled ? 'badge-info' : ''">
                  {{ kb.graphEnabled ? '图谱已启用' : '图谱已关闭' }}
                </span>
              </div>
              <div class="meta-row" style="margin-bottom: 12px">
                <span>共 {{ kb.documentCount }} 篇资料</span>
                <span>·</span>
                <span>已完成 {{ kb.readyCount }} 篇</span>
              </div>
              <div class="form-inline">
                <RouterLink class="btn btn-sm btn-primary" :to="`/kbs/${kb.id}`">打开</RouterLink>
                <RouterLink class="btn btn-sm" :to="`/kbs/${kb.id}/settings`">设置</RouterLink>
              </div>
            </article>
          </div>
        </section>
      </div>

      <div>
        <TagManager :tags="tags" @changed="refreshTags" />
      </div>
    </div>
  </div>
</template>
