<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue';
import { useRouter } from 'vue-router';
import { useAuth } from '../auth';
import { signOut } from '../lib/logout';
import { useTheme } from '../lib/theme';

withDefaults(
  defineProps<{
    compact?: boolean;
  }>(),
  { compact: false },
);

const router = useRouter();
const { role, isAdmin, emailVerified } = useAuth();
const { isDark, toggleTheme } = useTheme();

const menuOpen = ref(false);
const loggingOut = ref(false);
const wrapEl = ref<HTMLElement | null>(null);

function closeMenu(): void {
  menuOpen.value = false;
}

function go(path: string): void {
  closeMenu();
  void router.push(path);
}

function onToggleTheme(): void {
  toggleTheme();
  closeMenu();
}

async function onLogout(): Promise<void> {
  if (loggingOut.value) return;
  loggingOut.value = true;
  closeMenu();
  try {
    await signOut(router);
  } finally {
    loggingOut.value = false;
  }
}

function onDocMouseDown(e: MouseEvent): void {
  if (!menuOpen.value) return;
  const target = e.target as Node | null;
  if (wrapEl.value && target && !wrapEl.value.contains(target)) {
    closeMenu();
  }
}

function onDocKeyDown(e: KeyboardEvent): void {
  if (e.key === 'Escape' && menuOpen.value) {
    closeMenu();
  }
}

onMounted(() => {
  document.addEventListener('mousedown', onDocMouseDown);
  document.addEventListener('keydown', onDocKeyDown);
});

onBeforeUnmount(() => {
  document.removeEventListener('mousedown', onDocMouseDown);
  document.removeEventListener('keydown', onDocKeyDown);
});
</script>

<template>
  <div ref="wrapEl" class="user-menu-wrap" :class="{ 'is-compact': compact }">
    <div
      v-if="menuOpen"
      class="user-menu-popover"
      role="menu"
      aria-label="账号与快捷菜单"
      data-testid="user-avatar-menu-popover"
    >
      <div class="user-menu-header">
        <span class="avatar-dot" aria-hidden="true">研</span>
        <div class="user-menu-header-meta">
          <span class="user-menu-header-name">{{ role }}</span>
          <span class="user-menu-header-badge" :class="isAdmin || emailVerified ? 'is-ok' : 'is-warn'">
            {{ isAdmin ? '管理员' : emailVerified ? '邮箱已验证' : '邮箱未验证' }}
          </span>
        </div>
      </div>

      <div class="user-menu-divider" />

      <button type="button" class="user-menu-item" role="menuitem" @click="go('/settings')">
        <svg width="14" height="14" viewBox="0 0 24 24" fill="none" aria-hidden="true">
          <circle cx="12" cy="12" r="3" stroke="currentColor" stroke-width="1.75" />
          <path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 1 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 1 1-4 0v-.09a1.65 1.65 0 0 0-1-1.51 1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 1 1-2.83-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 1 1 0-4h.09a1.65 1.65 0 0 0 1.51-1 1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 1 1 2.83-2.83l.06.06a1.65 1.65 0 0 0 1.82.33H9a1.65 1.65 0 0 0 1-1.51V3a2 2 0 1 1 4 0v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 1 1 2.83 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82V9c0 .69.4 1.31 1.03 1.58.3.13.62.2.94.2H21a2 2 0 1 1 0 4h-.09a1.65 1.65 0 0 0-1.51 1Z" stroke="currentColor" stroke-width="1.6" />
        </svg>
        <span>账号设置</span>
      </button>

      <button type="button" class="user-menu-item" role="menuitem" @click="onToggleTheme">
        <svg v-if="isDark" width="14" height="14" viewBox="0 0 24 24" fill="none" aria-hidden="true">
          <circle cx="12" cy="12" r="4" stroke="currentColor" stroke-width="1.75" />
          <path d="M12 2v2m0 16v2M4.93 4.93l1.41 1.41m11.32 11.32 1.41 1.41M2 12h2m16 0h2M4.93 19.07l1.41-1.41m11.32-11.32 1.41-1.41" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" />
        </svg>
        <svg v-else width="14" height="14" viewBox="0 0 24 24" fill="none" aria-hidden="true">
          <path d="M20.5 14.5A8.5 8.5 0 0 1 9.5 3.5a7.5 7.5 0 1 0 11 11Z" stroke="currentColor" stroke-width="1.75" stroke-linejoin="round" />
        </svg>
        <span>{{ isDark ? '切换为浅色模式' : '切换为深色模式' }}</span>
      </button>

      <template v-if="isAdmin">
        <button type="button" class="user-menu-item" role="menuitem" @click="go('/admin/models')">
          <svg width="14" height="14" viewBox="0 0 24 24" fill="none" aria-hidden="true">
            <rect x="4" y="4" width="16" height="16" rx="3" stroke="currentColor" stroke-width="1.75" />
            <path d="M9 9h6v6H9z" stroke="currentColor" stroke-width="1.75" />
          </svg>
          <span>模型服务配置</span>
        </button>
        <button type="button" class="user-menu-item" role="menuitem" @click="go('/admin/logs')">
          <svg width="14" height="14" viewBox="0 0 24 24" fill="none" aria-hidden="true">
            <path d="M4 6h16M4 12h16M4 18h10" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" />
          </svg>
          <span>运行日志</span>
        </button>
      </template>
      <template v-else>
        <button type="button" class="user-menu-item" role="menuitem" @click="go('/kbs')">
          <svg width="14" height="14" viewBox="0 0 24 24" fill="none" aria-hidden="true">
            <path d="M4 5.5A2.5 2.5 0 0 1 6.5 3H12v17H6.5A2.5 2.5 0 0 0 4 22V5.5Zm16 0A2.5 2.5 0 0 0 17.5 3H12v17h5.5a2.5 2.5 0 0 1 2.5 2V5.5Z" stroke="currentColor" stroke-width="1.75" stroke-linejoin="round" />
          </svg>
          <span>知识库管理</span>
        </button>
        <button type="button" class="user-menu-item" role="menuitem" @click="go('/graph')">
          <svg width="14" height="14" viewBox="0 0 24 24" fill="none" aria-hidden="true">
            <circle cx="6" cy="12" r="2.5" stroke="currentColor" stroke-width="1.75" />
            <circle cx="18" cy="6" r="2.5" stroke="currentColor" stroke-width="1.75" />
            <circle cx="18" cy="18" r="2.5" stroke="currentColor" stroke-width="1.75" />
            <path d="M8.3 10.9 15.7 7.1M8.3 13.1l7.4 3.8" stroke="currentColor" stroke-width="1.6" />
          </svg>
          <span>知识图谱</span>
        </button>
      </template>

      <div class="user-menu-divider" />

      <button
        type="button"
        class="user-menu-item is-danger"
        role="menuitem"
        :disabled="loggingOut"
        @click="onLogout"
      >
        <svg width="14" height="14" viewBox="0 0 24 24" fill="none" aria-hidden="true">
          <path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4M16 17l5-5-5-5M21 12H9" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round" />
        </svg>
        <span>{{ loggingOut ? '正在退出…' : '退出登录' }}</span>
      </button>
    </div>

    <button
      type="button"
      class="user-menu-trigger"
      :class="{ active: menuOpen }"
      data-testid="user-avatar-menu-trigger"
      :aria-expanded="menuOpen"
      aria-haspopup="menu"
      @click="menuOpen = !menuOpen"
    >
      <span class="avatar-dot" aria-hidden="true">研</span>
      <span class="user-menu-text">
        <span class="user-menu-name">{{ role }}</span>
        <span class="user-menu-sub">{{ isAdmin ? '管理员控制台' : '账号与偏好' }}</span>
      </span>
      <svg
        class="user-menu-chevron"
        :class="{ open: menuOpen }"
        width="14"
        height="14"
        viewBox="0 0 24 24"
        fill="none"
        aria-hidden="true"
      >
        <path d="m7 10 5-5 5 5M7 14l5 5 5-5" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" />
      </svg>
    </button>
  </div>
</template>
