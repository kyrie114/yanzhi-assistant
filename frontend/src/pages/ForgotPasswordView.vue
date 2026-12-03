<script setup lang="ts">
import { ref } from 'vue';
import { RouterLink } from 'vue-router';
import { requestPasswordReset } from '../api/endpoints';
import { ApiError } from '../api/http';
import { validEmail } from '../lib/validate';

const email = ref('');
const submitting = ref(false);
const notice = ref('');
const error = ref('');

async function onSubmit(): Promise<void> {
  error.value = '';
  notice.value = '';
  const cleanEmail = email.value.trim();
  if (!validEmail(cleanEmail)) {
    error.value = '请输入有效的邮箱地址';
    return;
  }
  submitting.value = true;
  try {
    const res = await requestPasswordReset(cleanEmail);
    notice.value = res.message || '如果该邮箱已注册并完成验证，将收到重置邮件';
  } catch (err) {
    error.value = err instanceof ApiError ? err.message : '发送重置邮件失败，请稍后再试';
  } finally {
    submitting.value = false;
  }
}
</script>

<template>
  <div class="card auth-card">
    <h1 class="page-title" style="margin-bottom: 14px">找回密码</h1>

    <div v-if="notice" class="alert alert-info">{{ notice }}</div>
    <div v-if="error" class="alert alert-error">{{ error }}</div>

    <form @submit.prevent="onSubmit">
      <div class="form-row">
        <label for="forgot-email">注册邮箱</label>
        <input
          id="forgot-email"
          v-model="email"
          class="input"
          type="email"
          autocomplete="email"
          placeholder="name@example.edu.cn"
          :disabled="submitting"
        />
      </div>

      <button type="submit" class="btn btn-primary" style="width: 100%" :disabled="submitting">
        {{ submitting ? '正在发送…' : '发送重置邮件' }}
      </button>
    </form>

    <p class="muted" style="margin: 14px 0 0; text-align: center">
      <RouterLink to="/login">返回登录</RouterLink>
    </p>
  </div>
</template>
