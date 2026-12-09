<script setup lang="ts">
import { onMounted, ref } from 'vue';
import { RouterLink, RouterView, useRoute, useRouter } from 'vue-router';
import { getHealth } from './api/endpoints';
import type { HealthStatus } from './api/types';
import { useAuth } from './auth';
import { signOut } from './lib/logout';

const router = useRouter();
const route = useRoute();
const { isAuthenticated, isAdmin, emailVerified, role } = useAuth();

const health = ref<HealthStatus | null>(null);
const loggingOut = ref(false);

onMounted(async () => {
  try {
    health.value = await getHealth();
  } catch {
    health.value = null;
  }
});

async function onLogout(): Promise<void> {
  loggingOut.value = true;
  try {
    await signOut(router);
  } finally {
    loggingOut.value = false;
  }
}
</script>

<template>
  <div class="app-shell" :class="{ 'is-qa-shell': route.name === 'qa' }">
    <header class="app-header">
      <div class="header-left">
        <RouterLink class="brand" to="/">
          <svg class="brand-mark" width="22" height="22" viewBox="0 0 24 24" fill="none" aria-hidden="true">
            <rect x="2.5" y="3.5" width="19" height="17" rx="3.5" stroke="currentColor" stroke-width="1.8" />
            <path d="M12 3.5V20.5" stroke="currentColor" stroke-width="1.6" />
            <path d="M6 8.5H9.5M6 12H9.5M14.5 8.5H18M14.5 12H18" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" />
          </svg>
          <span>研智助手</span>
        </RouterLink>
        <nav v-if="isAuthenticated" class="nav-links" aria-label="主导航">
          <template v-if="isAdmin">
            <RouterLink class="nav-link" to="/admin/models">模型配置</RouterLink>
            <RouterLink class="nav-link" to="/admin/logs">运行日志</RouterLink>
          </template>
          <template v-else>
            <RouterLink class="nav-link" to="/qa">
              <svg width="15" height="15" viewBox="0 0 24 24" fill="none" aria-hidden="true">
                <path d="M4 6.5A3.5 3.5 0 0 1 7.5 3h9A3.5 3.5 0 0 1 20 6.5v6A3.5 3.5 0 0 1 16.5 16H11l-4.5 4v-4A3.5 3.5 0 0 1 4 12.5v-6Z" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round" />
              </svg>
              <span>问答对话</span>
            </RouterLink>
            <RouterLink class="nav-link" to="/kbs">
              <svg width="15" height="15" viewBox="0 0 24 24" fill="none" aria-hidden="true">
                <path d="M4 5.5A2.5 2.5 0 0 1 6.5 3H12v17H6.5A2.5 2.5 0 0 0 4 22V5.5Zm16 0A2.5 2.5 0 0 0 17.5 3H12v17h5.5a2.5 2.5 0 0 1 2.5 2V5.5Z" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round" />
              </svg>
              <span>知识库</span>
            </RouterLink>
            <RouterLink class="nav-link" to="/research">
              <svg width="15" height="15" viewBox="0 0 24 24" fill="none" aria-hidden="true">
                <circle cx="11" cy="11" r="6.5" stroke="currentColor" stroke-width="1.8" />
                <path d="m16 16 4.5 4.5" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" />
              </svg>
              <span>深度查阅</span>
            </RouterLink>
          </template>
          <RouterLink class="nav-link" to="/settings">
            <svg width="15" height="15" viewBox="0 0 24 24" fill="none" aria-hidden="true">
              <circle cx="12" cy="12" r="3" stroke="currentColor" stroke-width="1.8" />
              <path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 1 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 1 1-4 0v-.09a1.65 1.65 0 0 0-1-1.51 1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 1 1-2.83-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 1 1 0-4h.09a1.65 1.65 0 0 0 1.51-1 1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 1 1 2.83-2.83l.06.06a1.65 1.65 0 0 0 1.82.33H9a1.65 1.65 0 0 0 1-1.51V3a2 2 0 1 1 4 0v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 1 1 2.83 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82V9c0 .69.4 1.31 1.03 1.58.3.13.62.2.94.2H21a2 2 0 1 1 0 4h-.09a1.65 1.65 0 0 0-1.51 1Z" stroke="currentColor" stroke-width="1.6" />
            </svg>
            <span>设置</span>
          </RouterLink>
        </nav>
      </div>

      <div class="header-right">
        <span
          v-if="health"
          class="header-status"
          :class="health.docreader === 'serving' ? 'is-ready' : 'is-warn'"
          :title="`主服务: ${health.status} / docreader: ${health.docreader}`"
        >
          <span class="status-dot" aria-hidden="true" />
          {{ health.docreader === 'serving' ? '解析服务就绪' : '解析服务未就绪' }}
        </span>
        <template v-if="isAuthenticated">
          <span class="header-role">{{ role }}</span>
          <button type="button" class="btn btn-sm btn-ghost" :disabled="loggingOut" @click="onLogout">
            退出
          </button>
        </template>
        <template v-else>
          <RouterLink v-if="route.path !== '/login'" class="nav-link" to="/login">登录</RouterLink>
          <RouterLink v-if="route.path !== '/register'" class="nav-link" to="/register">注册</RouterLink>
        </template>
      </div>
    </header>

    <div
      v-if="isAuthenticated && !isAdmin && !emailVerified && route.path !== '/verify-email'"
      class="verify-strip"
    >
      <span>当前邮箱未验证，请查收邮件或前往</span>
      <RouterLink to="/settings">账号设置</RouterLink>
      <span>重发验证邮件</span>
    </div>

    <main class="app-main" :class="{ 'qa-full': route.name === 'qa' }">
      <RouterView />
    </main>
  </div>
</template>
