<script setup lang="ts">
import { onMounted, ref } from 'vue';
import { useRouter } from 'vue-router';
import {
  changePassword,
  confirmPreference,
  createAPIKey,
  createPreference,
  deletePreference,
  getMe,
  listAPIKeys,
  listPreferences,
  resendEmailVerification,
  revokeAPIKey,
} from '../api/endpoints';
import { ApiError } from '../api/http';
import type { APIKeyRecord, CreatedAPIKey, PublicUser, UserPreference } from '../api/types';
import { setEmailVerified, useAuth } from '../auth';
import { apiKeyStatusLabel, validateAPIKeyName } from '../lib/apikeys';
import {
  preferenceKindLabel,
  preferenceStatusLabel,
  validatePreferenceInput,
  type PreferenceKind,
} from '../lib/preferences';
import { signOut } from '../lib/logout';
import { formatBeijingTime, formatBytes } from '../lib/time';
import { validPassword } from '../lib/validate';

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
const apiKeyName = ref('');
const apiKeyCreating = ref(false);
const apiKeyError = ref('');
const newlyCreatedKey = ref<CreatedAPIKey | null>(null);
const copyNotice = ref('');
const revokingKeyId = ref<string | null>(null);

const preferences = ref<UserPreference[]>([]);
const prefLoading = ref(false);
const prefKind = ref<PreferenceKind>('language');
const prefValue = ref('');
const prefSaving = ref(false);
const prefActingId = ref<string | null>(null);
const prefError = ref('');

async function loadPreferences(): Promise<void> {
  if (user.value?.role !== '注册用户') {
    return;
  }
  prefLoading.value = true;
  prefError.value = '';
  try {
    preferences.value = await listPreferences();
  } catch (err) {
    prefError.value = err instanceof ApiError ? err.message : '加载使用偏好失败';
  } finally {
    prefLoading.value = false;
  }
}

async function loadAPIKeys(): Promise<void> {
  if (user.value?.role !== '注册用户') {
    return;
  }
  apiKeysLoading.value = true;
  apiKeyError.value = '';
  try {
    apiKeys.value = await listAPIKeys();
  } catch (err) {
    apiKeyError.value = err instanceof ApiError ? err.message : '加载外部检索密钥失败';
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
    apiKeys.value = [created, ...apiKeys.value];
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
    apiKeys.value = apiKeys.value.map((item) => (item.id === keyId ? updated : item));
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
    const exists = preferences.value.some((item) => item.id === created.id);
    if (!exists) {
      preferences.value = [created, ...preferences.value];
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
    preferences.value = preferences.value
      .filter((item) => item.id === id || !(item.kind === confirmed.kind && item.status === 'confirmed'))
      .map((item) => (item.id === id ? confirmed : item));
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
    preferences.value = preferences.value.filter((item) => item.id !== id);
  } catch (err) {
    prefError.value = err instanceof ApiError ? err.message : '删除偏好失败';
  } finally {
    prefActingId.value = null;
  }
}
</script>

<template>
  <div>
    <div class="page-head">
      <h1 class="page-title">账号设置</h1>
      <button type="button" class="btn btn-danger-outline" @click="onLogout">退出登录</button>
    </div>

    <div v-if="loadError" class="alert alert-error">{{ loadError }}</div>

    <div class="grid-2">
      <section class="card">
        <h2 class="card-title">个人信息</h2>
        <div v-if="loading" class="muted">正在加载…</div>
        <dl v-else-if="user" style="margin: 0; display: grid; grid-template-columns: 96px 1fr; gap: 8px 12px">
          <dt class="muted">姓名</dt>
          <dd style="margin: 0">{{ user.name }}</dd>
          <dt class="muted">邮箱</dt>
          <dd style="margin: 0">{{ user.email }}</dd>
          <dt class="muted">角色</dt>
          <dd style="margin: 0">{{ user.role }}</dd>
          <dt class="muted">邮箱状态</dt>
          <dd style="margin: 0">
            <span>{{ user.emailVerified ? '已验证' : '未验证' }}</span>
            <button
              v-if="!user.emailVerified"
              type="button"
              class="btn btn-sm"
              style="margin-left: 10px"
              :disabled="resending"
              @click="onResendVerification"
            >
              {{ resending ? '发送中…' : '重发验证邮件' }}
            </button>
          </dd>
          <dt class="muted">已用存储</dt>
          <dd style="margin: 0">{{ formatBytes(user.storageBytes) }} / 2.00 GB</dd>
        </dl>
        <div v-if="verifyNotice" class="alert alert-info" style="margin-top: 12px; margin-bottom: 0">
          {{ verifyNotice }}
        </div>
        <div v-if="verifyError" class="alert alert-error" style="margin-top: 12px; margin-bottom: 0">
          {{ verifyError }}
        </div>
      </section>

      <section class="card">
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

    <section v-if="user && user.role === '注册用户'" class="card" style="margin-top: 16px">
      <div class="page-head" style="margin-bottom: 10px">
        <div>
          <h2 class="card-title" style="margin-bottom: 4px">外部检索密钥</h2>
          <p class="muted" style="margin: 0">
            创建仅用于检索本人已完成知识库资料的 API Key。此密钥无法调用模型配置、下载原文或管理接口。
          </p>
        </div>
      </div>

      <form class="form-inline" style="flex-wrap: wrap; gap: 10px; align-items: center; margin-bottom: 12px" @submit.prevent="onCreateAPIKey">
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

      <div v-if="apiKeyError" class="alert alert-error">{{ apiKeyError }}</div>

      <div
        v-if="newlyCreatedKey"
        class="alert alert-info"
        data-testid="created-apikey-banner"
        style="margin-bottom: 12px"
      >
        <div style="font-weight: 600; margin-bottom: 6px">请立即复制并妥善保存此密钥，关闭后将不再完整显示：</div>
        <div class="form-inline" style="flex-wrap: wrap; gap: 8px; align-items: center">
          <code data-testid="created-apikey-value">{{ newlyCreatedKey.apiKey }}</code>
          <button type="button" class="btn btn-sm" @click="onCopyAPIKey(newlyCreatedKey.apiKey)">复制密钥</button>
          <button type="button" class="btn btn-sm" @click="newlyCreatedKey = null">我已保存</button>
          <span v-if="copyNotice" class="muted" style="font-size: 12px">{{ copyNotice }}</span>
        </div>
      </div>

      <div v-if="apiKeysLoading" class="muted">正在加载密钥列表…</div>
      <div v-else-if="apiKeys.length === 0" class="muted">暂无外部检索密钥。</div>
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
            <tr v-for="item in apiKeys" :key="item.id" :data-testid="`apikey-row-${item.id}`">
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

    <section v-if="user && user.role === '注册用户'" class="card" style="margin-top: 16px">
      <div class="page-head" style="margin-bottom: 10px">
        <div>
          <h2 class="card-title" style="margin-bottom: 4px">使用偏好</h2>
          <p class="muted" style="margin: 0">
            记录称呼方式或回答语言偏好。新增及自动识别的条目在您点击确认生效前不会影响问答，删除后立即停用。
          </p>
        </div>
      </div>

      <form class="form-inline" style="flex-wrap: wrap; gap: 10px; align-items: flex-end; margin-bottom: 12px" @submit.prevent="onCreatePreference">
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

      <div v-if="prefError" class="alert alert-error">{{ prefError }}</div>

      <div v-if="prefLoading" class="muted">正在加载使用偏好…</div>
      <div v-else-if="preferences.length === 0" class="muted">暂无使用偏好条目。</div>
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
            <tr v-for="item in preferences" :key="item.id" :data-testid="`pref-row-${item.id}`">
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
  </div>
</template>
