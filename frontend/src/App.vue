<script setup lang="ts">
import { onMounted, ref } from 'vue';
import { RouterLink, RouterView, useRoute, useRouter } from 'vue-router';
import { getHealth } from './api/endpoints';
import type { HealthStatus } from './api/types';
import { useAuth } from './auth';
import { signOut } from './lib/logout';
import { useTheme } from './lib/theme';

const router = useRouter();
const route = useRoute();
const { isAuthenticated, isAdmin, emailVerified, role } = useAuth();
const { isDark, toggleTheme } = useTheme();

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
  <div v-if="isAuthenticated && route.name === 'qa' && !isAdmin" class="app-shell is-qa-shell">
    <main class="app-main qa-full" style="height: 100vh">
      <RouterView />
    </main>
  </div>

  <div v-else-if="isAuthenticated" class="app-shell has-sidebar">
    <aside class="app-header app-sidebar" aria-label="侧边导航">
      <div class="sidebar-brand-row">
        <RouterLink class="brand" to="/">
          <span class="brand-mark" aria-hidden="true">
            <svg width="19" height="19" viewBox="0 0 24 24" fill="none">
              <path d="M12 2.5v19M2.5 12h19M5.28 5.28l13.44 13.44M18.72 5.28 5.28 18.72" stroke="currentColor" stroke-width="2.1" stroke-linecap="round" />
            </svg>
          </span>
          <span>研智助手</span>
        </RouterLink>
        <button
          type="button"
          class="icon-btn"
          data-testid="theme-toggle"
          :aria-label="isDark ? '切换为浅色模式' : '切换为深色模式'"
          :title="isDark ? '切换为浅色模式' : '切换为深色模式'"
          @click="toggleTheme"
        >
          <svg v-if="isDark" width="16" height="16" viewBox="0 0 24 24" fill="none" aria-hidden="true">
            <circle cx="12" cy="12" r="4" stroke="currentColor" stroke-width="1.8" />
            <path d="M12 2v2m0 16v2M4.93 4.93l1.41 1.41m11.32 11.32 1.41 1.41M2 12h2m16 0h2M4.93 19.07l1.41-1.41m11.32-11.32 1.41-1.41" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" />
          </svg>
          <svg v-else width="16" height="16" viewBox="0 0 24 24" fill="none" aria-hidden="true">
            <path d="M20.5 14.5A8.5 8.5 0 0 1 9.5 3.5a7.5 7.5 0 1 0 11 11Z" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round" />
          </svg>
        </button>
      </div>

      <div class="sidebar-section-label">{{ isAdmin ? '系统管理' : '工作空间' }}</div>

      <nav class="nav-links" aria-label="主导航">
        <template v-if="isAdmin">
          <RouterLink class="nav-link" to="/admin/models">
            <svg width="15" height="15" viewBox="0 0 24 24" fill="none" aria-hidden="true">
              <rect x="4" y="4" width="16" height="16" rx="3" stroke="currentColor" stroke-width="1.8" />
              <path d="M9 9h6v6H9z" stroke="currentColor" stroke-width="1.8" />
            </svg>
            <span>模型配置</span>
          </RouterLink>
          <RouterLink class="nav-link" to="/admin/logs">
            <svg width="15" height="15" viewBox="0 0 24 24" fill="none" aria-hidden="true">
              <path d="M4 6h16M4 12h16M4 18h10" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" />
            </svg>
            <span>运行日志</span>
          </RouterLink>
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
          <RouterLink class="nav-link" to="/graph">
            <svg width="15" height="15" viewBox="0 0 24 24" fill="none" aria-hidden="true">
              <circle cx="6" cy="12" r="2.5" stroke="currentColor" stroke-width="1.8" />
              <circle cx="18" cy="6" r="2.5" stroke="currentColor" stroke-width="1.8" />
              <circle cx="18" cy="18" r="2.5" stroke="currentColor" stroke-width="1.8" />
              <path d="M8.3 10.9 15.7 7.1M8.3 13.1l7.4 3.8" stroke="currentColor" stroke-width="1.6" />
            </svg>
            <span>知识图谱</span>
          </RouterLink>
        </template>
        <RouterLink class="nav-link" to="/settings">
          <svg width="15" height="15" viewBox="0 0 24 24" fill="none" aria-hidden="true">
            <circle cx="12" cy="12" r="3" stroke="currentColor" stroke-width="1.8" />
            <path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 1 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 1 1-4 0v-.09a1.65 1.65 0 0 0-1-1.51 1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 1 1-2.83-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 1 1 0-4h.09a1.65 1.65 0 0 0 1.51-1 1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 1 1 2.83-2.83l.06.06a1.65 1.65 0 0 0 1.82.33H9a1.65 1.65 0 0 0 1-1.51V3a2 2 0 1 1 4 0v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 1 1 2.83 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82V9c0 .69.4 1.31 1.03 1.58.3.13.62.2.94.2H21a2 2 0 1 1 0 4h-.09a1.65 1.65 0 0 0-1.51 1Z" stroke="currentColor" stroke-width="1.6" />
          </svg>
          <span>账号设置</span>
        </RouterLink>
      </nav>

      <div class="sidebar-footer">
        <span
          v-if="health"
          class="header-status"
          style="padding: 2px 8px"
          :class="health.docreader === 'serving' ? 'is-ready' : 'is-warn'"
          :title="`主服务: ${health.status} / docreader: ${health.docreader}`"
        >
          <span class="status-dot" aria-hidden="true" />
          {{ health.docreader === 'serving' ? '解析服务就绪' : '解析服务未就绪' }}
        </span>
        <div class="sidebar-user">
          <span class="avatar-dot" aria-hidden="true">研</span>
          <div class="sidebar-user-meta">
            <span class="sidebar-user-role">{{ role }}</span>
          </div>
          <button type="button" class="btn btn-sm btn-ghost" :disabled="loggingOut" @click="onLogout">
            退出
          </button>
        </div>
      </div>
    </aside>

    <div class="app-content">
      <div
        v-if="!isAdmin && !emailVerified && route.path !== '/verify-email'"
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
  </div>

  <div v-else class="app-shell">
    <header class="app-header">
      <div class="header-left">
        <RouterLink class="brand" to="/">
          <span class="brand-mark" aria-hidden="true">
            <svg width="19" height="19" viewBox="0 0 24 24" fill="none">
              <path d="M12 2.5v19M2.5 12h19M5.28 5.28l13.44 13.44M18.72 5.28 5.28 18.72" stroke="currentColor" stroke-width="2.1" stroke-linecap="round" />
            </svg>
          </span>
          <span>研智助手</span>
        </RouterLink>
      </div>

      <div class="header-right">
        <button
          type="button"
          class="icon-btn"
          data-testid="theme-toggle"
          :aria-label="isDark ? '切换为浅色模式' : '切换为深色模式'"
          :title="isDark ? '切换为浅色模式' : '切换为深色模式'"
          @click="toggleTheme"
        >
          <svg v-if="isDark" width="16" height="16" viewBox="0 0 24 24" fill="none" aria-hidden="true">
            <circle cx="12" cy="12" r="4" stroke="currentColor" stroke-width="1.8" />
            <path d="M12 2v2m0 16v2M4.93 4.93l1.41 1.41m11.32 11.32 1.41 1.41M2 12h2m16 0h2M4.93 19.07l1.41-1.41m11.32-11.32 1.41-1.41" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" />
          </svg>
          <svg v-else width="16" height="16" viewBox="0 0 24 24" fill="none" aria-hidden="true">
            <path d="M20.5 14.5A8.5 8.5 0 0 1 9.5 3.5a7.5 7.5 0 1 0 11 11Z" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round" />
          </svg>
        </button>
        <RouterLink v-if="route.path !== '/login'" class="nav-link" to="/login">登录</RouterLink>
        <RouterLink v-if="route.path !== '/register'" class="nav-link" to="/register">注册</RouterLink>
      </div>
    </header>

    <main class="app-main">
      <RouterView />
    </main>
  </div>
</template>
