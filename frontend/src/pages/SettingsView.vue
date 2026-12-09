<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';
import {
  changePassword,
  getMe,
  listAPIKeys,
  listPreferences,
  resendEmailVerification,
} from '../api/endpoints';
import { ApiError } from '../api/http';
import type { APIKeyRecord, PublicUser, UserPreference } from '../api/types';
import { setEmailVerified, useAuth } from '../auth';
import SettingsApiKeysPanel from '../components/settings/SettingsApiKeysPanel.vue';
import SettingsPreferencesPanel from '../components/settings/SettingsPreferencesPanel.vue';
import { signOut } from '../lib/logout';
import { formatBytes } from '../lib/time';
import { validPassword } from '../lib/validate';

type SettingsTab = 'account' | 'keys' | 'preferences';

const STORAGE_LIMIT_BYTES = 2 * 1024 * 1024 * 1024;

const route = useRoute();
const router = useRouter();
const { clearSession } = useAuth();

const user = ref<PublicUser | null>(null);
const loading = ref(true);
const loadError = ref('');
const resending = ref(false);
const verifyNotice = ref('');
const verifyError = ref('');

const oldPassword = ref('');
const newPassword = ref('');
const confirmPassword = ref('');
const saving = ref(false);
const pwError = ref('');

const apiKeys = ref<APIKeyRecord[]>([]);
const apiKeysLoading = ref(false);
const apiKeysLoadError = ref('');

const preferences = ref<UserPreference[]>([]);
const prefsLoading = ref(false);
const prefsLoadError = ref('');

const activeTab = ref<SettingsTab>('account');

const isRegularUser = computed(() => user.value?.role === '注册用户');
const storagePercent = computed(() => {
  if (!user.value) {
    return 0;
  }
  return Math.min(100, Math.max(0, (user.value.storageBytes / STORAGE_LIMIT_BYTES) * 100));
});

function parseTabQuery(raw: unknown): SettingsTab {
  if (raw === 'keys' || raw === 'preferences') {
    return raw;
  }
  return 'account';
}

watch(
  () => [route.query.tab, isRegularUser.value] as const,
  ([rawTab, regular]) => {
    const requested = parseTabQuery(rawTab);
    if (!regular && requested !== 'account') {
      activeTab.value = 'account';
      return;
    }
    activeTab.value = requested;
  },
  { immediate: true },
);

function selectTab(tab: SettingsTab): void {
  activeTab.value = tab;
  const nextQuery = { ...route.query };
  if (tab === 'account') {
    delete nextQuery.tab;
  } else {
    nextQuery.tab = tab;
  }
  void router.replace({ query: nextQuery });
}

async function loadPreferences(): Promise<void> {
  if (user.value?.role !== '注册用户') {
    return;
  }
  prefsLoading.value = true;
  prefsLoadError.value = '';
  try {
    preferences.value = await listPreferences();
  } catch (err) {
    prefsLoadError.value = err instanceof ApiError ? err.message : '加载使用偏好失败';
  } finally {
    prefsLoading.value = false;
  }
}

async function loadAPIKeys(): Promise<void> {
  if (user.value?.role !== '注册用户') {
    return;
  }
  apiKeysLoading.value = true;
  apiKeysLoadError.value = '';
  try {
    apiKeys.value = await listAPIKeys();
  } catch (err) {
    apiKeysLoadError.value = err instanceof ApiError ? err.message : '加载外部检索密钥失败';
  } finally {
    apiKeysLoading.value = false;
  }
}

onMounted(async () => {
  try {
    const me = await getMe();
    user.value = me;
    setEmailVerified(me.emailVerified);
    await Promise.all([loadAPIKeys(), loadPreferences()]);
  } catch (err) {
    loadError.value = err instanceof ApiError ? err.message : '加载个人信息失败';
  } finally {
    loading.value = false;
  }
});

async function onResendVerification(): Promise<void> {
  verifyNotice.value = '';
  verifyError.value = '';
  resending.value = true;
  try {
    const res = await resendEmailVerification();
    if (res.alreadyVerified && user.value) {
      user.value = { ...user.value, emailVerified: true };
      setEmailVerified(true);
    }
    if (res.emailDispatched || res.alreadyVerified) {
      verifyNotice.value = res.message || '验证邮件已发送，请查收邮箱';
    } else {
      verifyError.value = res.message || '验证邮件未发出，请稍后重试';
    }
  } catch (err) {
    verifyError.value = err instanceof ApiError ? err.message : '发送验证邮件失败';
  } finally {
    resending.value = false;
  }
}

async function onChangePassword(): Promise<void> {
  pwError.value = '';
  if (!oldPassword.value) {
    pwError.value = '请输入当前密码';
    return;
  }
  if (!validPassword(newPassword.value)) {
    pwError.value = '新密码至少 8 位，且需同时包含字母和数字';
    return;
  }
  if (newPassword.value !== confirmPassword.value) {
    pwError.value = '两次输入的新密码不一致';
    return;
  }

  saving.value = true;
  try {
    await changePassword({
      oldPassword: oldPassword.value,
      newPassword: newPassword.value,
    });
    clearSession();
    await router.push({ path: '/login', query: { passwordChanged: '1' } });
  } catch (err) {
    pwError.value = err instanceof ApiError ? err.message : '修改密码失败';
  } finally {
    saving.value = false;
  }
}

async function onLogout(): Promise<void> {
  await signOut(router);
}
</script>

<template>
  <div>
    <div class="page-head">
      <div>
        <h1 class="page-title">账号设置</h1>
        <p class="page-subtitle">管理账号安全、存储空间、外部检索 API Key 与回答偏好。</p>
      </div>
      <button type="button" class="btn btn-danger-outline" @click="onLogout">退出登录</button>
    </div>

    <div v-if="loadError" class="alert alert-error">{{ loadError }}</div>

    <div v-if="isRegularUser" class="workspace-tabs" role="tablist" aria-label="设置分区">
      <button
        type="button"
        role="tab"
        class="workspace-tab"
        :class="{ active: activeTab === 'account' }"
        :aria-selected="activeTab === 'account'"
        data-testid="settings-tab-account"
        @click="selectTab('account')"
      >
        账号与安全
      </button>
      <button
        type="button"
        role="tab"
        class="workspace-tab"
        :class="{ active: activeTab === 'keys' }"
        :aria-selected="activeTab === 'keys'"
        data-testid="settings-tab-keys"
        @click="selectTab('keys')"
      >
        外部检索密钥
        <span class="tab-count">{{ apiKeys.length }}</span>
      </button>
      <button
        type="button"
        role="tab"
        class="workspace-tab"
        :class="{ active: activeTab === 'preferences' }"
        :aria-selected="activeTab === 'preferences'"
        data-testid="settings-tab-preferences"
        @click="selectTab('preferences')"
      >
        使用偏好
        <span class="tab-count">{{ preferences.length }}</span>
      </button>
    </div>

    <div v-if="activeTab === 'account'" class="grid-2">
      <section class="card" style="margin-bottom: 0">
        <h2 class="card-title">个人信息</h2>
        <div v-if="loading" class="muted">正在加载…</div>
        <dl v-else-if="user" style="margin: 0; display: grid; grid-template-columns: 96px 1fr; gap: 10px 12px; align-items: start">
          <dt class="muted">姓名</dt>
          <dd style="margin: 0; font-weight: 500">{{ user.name }}</dd>
          <dt class="muted">邮箱</dt>
          <dd style="margin: 0; word-break: break-word">{{ user.email }}</dd>
          <dt class="muted">角色</dt>
          <dd style="margin: 0">
            <span class="badge">{{ user.role }}</span>
          </dd>
          <dt class="muted">邮箱状态</dt>
          <dd style="margin: 0">
            <div class="form-inline" style="gap: 8px">
              <span class="badge" :class="user.emailVerified ? 'badge-success' : 'badge-warn'">
                {{ user.emailVerified ? '已验证' : '未验证' }}
              </span>
              <button
                v-if="!user.emailVerified"
                type="button"
                class="btn btn-sm"
                :disabled="resending"
                @click="onResendVerification"
              >
                {{ resending ? '发送中…' : '重发验证邮件' }}
              </button>
            </div>
          </dd>
          <dt class="muted">已用存储</dt>
          <dd style="margin: 0">
            <div>{{ formatBytes(user.storageBytes) }} / 2.00 GB</div>
            <div class="storage-meter" aria-hidden="true">
              <div class="storage-meter-fill" :style="{ width: `${storagePercent}%` }" />
            </div>
          </dd>
        </dl>
        <div v-if="verifyNotice" class="alert alert-info" style="margin-top: 12px; margin-bottom: 0">
          {{ verifyNotice }}
        </div>
        <div v-if="verifyError" class="alert alert-error" style="margin-top: 12px; margin-bottom: 0">
          {{ verifyError }}
        </div>
      </section>

      <section class="card" style="margin-bottom: 0">
        <h2 class="card-title">修改密码</h2>
        <div v-if="pwError" class="alert alert-error">{{ pwError }}</div>

        <form @submit.prevent="onChangePassword">
          <div class="form-row">
            <label for="old-pw">当前密码</label>
            <input
              id="old-pw"
              v-model="oldPassword"
              class="input"
              type="password"
              autocomplete="current-password"
              :disabled="saving"
            />
          </div>

          <div class="form-row">
            <label for="new-pw">新密码</label>
            <input
              id="new-pw"
              v-model="newPassword"
              class="input"
              type="password"
              autocomplete="new-password"
              placeholder="至少 8 位，同时包含字母和数字"
              :disabled="saving"
            />
          </div>

          <div class="form-row">
            <label for="confirm-pw">确认新密码</label>
            <input
              id="confirm-pw"
              v-model="confirmPassword"
              class="input"
              type="password"
              autocomplete="new-password"
              :disabled="saving"
            />
          </div>

          <button type="submit" class="btn btn-primary" :disabled="saving">
            {{ saving ? '提交中…' : '保存新密码' }}
          </button>
        </form>
      </section>
    </div>

    <SettingsApiKeysPanel
      v-else-if="activeTab === 'keys' && isRegularUser"
      v-model:items="apiKeys"
      :loading="apiKeysLoading"
      :load-error="apiKeysLoadError"
    />

    <SettingsPreferencesPanel
      v-else-if="activeTab === 'preferences' && isRegularUser"
      v-model:items="preferences"
      :loading="prefsLoading"
      :load-error="prefsLoadError"
    />
  </div>
</template>
