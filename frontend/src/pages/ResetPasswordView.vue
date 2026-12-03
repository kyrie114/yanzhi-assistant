<script setup lang="ts">
import { ref } from 'vue';
import { RouterLink, useRoute, useRouter } from 'vue-router';
import { confirmPasswordReset } from '../api/endpoints';
import { ApiError } from '../api/http';
import { validPassword } from '../lib/validate';

const route = useRoute();
const router = useRouter();

const token = ref(typeof route.query.token === 'string' ? route.query.token : '');
const newPassword = ref('');
const confirmPassword = ref('');
const submitting = ref(false);
const error = ref('');

async function onSubmit(): Promise<void> {
  error.value = '';
  const cleanToken = token.value.trim();
  if (!cleanToken) {
    error.value = '请提供重置令牌';
    return;
  }
  if (!validPassword(newPassword.value)) {
    error.value = '密码至少 8 位，且需同时包含字母和数字';
    return;
  }
  if (newPassword.value !== confirmPassword.value) {
    error.value = '两次输入的新密码不一致';
    return;
  }

  submitting.value = true;
  try {
    await confirmPasswordReset(cleanToken, newPassword.value);
    await router.push({ path: '/login', query: { passwordReset: '1' } });
  } catch (err) {
    error.value = err instanceof ApiError ? err.message : '密码重置失败，请确认链接是否已过期';
  } finally {
    submitting.value = false;
  }
}
</script>

<template>
  <div class="card auth-card">
    <h1 class="page-title" style="margin-bottom: 14px">重置密码</h1>

    <div v-if="error" class="alert alert-error">{{ error }}</div>

    <form @submit.prevent="onSubmit">
      <div class="form-row">
        <label for="reset-token">重置令牌</label>
        <input
          id="reset-token"
          v-model="token"
          class="input"
          type="text"
          placeholder="请输入邮件中的重置令牌"
          :disabled="submitting"
        />
      </div>

      <div class="form-row">
        <label for="reset-password">新密码</label>
        <input
          id="reset-password"
          v-model="newPassword"
          class="input"
          type="password"
          autocomplete="new-password"
          placeholder="至少 8 位，同时包含字母和数字"
          :disabled="submitting"
        />
      </div>

      <div class="form-row">
        <label for="reset-password-confirm">确认新密码</label>
        <input
          id="reset-password-confirm"
          v-model="confirmPassword"
          class="input"
          type="password"
          autocomplete="new-password"
          :disabled="submitting"
        />
      </div>

      <button type="submit" class="btn btn-primary" style="width: 100%" :disabled="submitting">
        {{ submitting ? '提交中…' : '确认重置密码' }}
      </button>
    </form>

    <p class="muted" style="margin: 14px 0 0; text-align: center">
      <RouterLink to="/login">返回登录</RouterLink>
    </p>
  </div>
</template>
