<script setup lang="ts">
import { onMounted, ref } from 'vue';
import { RouterLink, useRoute } from 'vue-router';
import { confirmEmailVerification } from '../api/endpoints';
import { ApiError } from '../api/http';
import { useAuth } from '../auth';

const route = useRoute();
const { isAuthenticated, setEmailVerified } = useAuth();

const token = ref(typeof route.query.token === 'string' ? route.query.token : '');
const submitting = ref(false);
const verified = ref(false);
const notice = ref('');
const error = ref('');

async function submitToken(raw: string): Promise<void> {
  error.value = '';
  notice.value = '';
  const clean = raw.trim();
  if (!clean) {
    error.value = '请提供验证令牌';
    return;
  }
  submitting.value = true;
  try {
    const res = await confirmEmailVerification(clean);
    verified.value = true;
    setEmailVerified(true);
    notice.value = res.message || '邮箱验证成功';
  } catch (err) {
    error.value = err instanceof ApiError ? err.message : '验证失败，请确认链接是否已过期';
  } finally {
    submitting.value = false;
  }
}

onMounted(() => {
  if (token.value.trim()) {
    void submitToken(token.value);
  }
});
</script>

<template>
  <div class="card auth-card">
    <h1 class="page-title" style="margin-bottom: 14px">验证邮箱</h1>

    <div v-if="notice" class="alert alert-info">{{ notice }}</div>
    <div v-if="error" class="alert alert-error">{{ error }}</div>

    <div v-if="verified" class="form-inline" style="margin-top: 12px">
      <RouterLink v-if="isAuthenticated" class="btn btn-primary" to="/kbs">返回知识库</RouterLink>
      <RouterLink v-else class="btn btn-primary" to="/login?verified=1">前往登录</RouterLink>
    </div>

    <form v-else @submit.prevent="submitToken(token)">
      <div class="form-row">
        <label for="verify-token">验证令牌</label>
        <input
          id="verify-token"
          v-model="token"
          class="input"
          type="text"
          placeholder="请输入邮件中的验证令牌"
          :disabled="submitting"
        />
      </div>

      <button type="submit" class="btn btn-primary" style="width: 100%" :disabled="submitting">
        {{ submitting ? '正在验证…' : '确认验证' }}
      </button>
    </form>

    <p class="muted" style="margin: 14px 0 0; text-align: center">
      <RouterLink to="/login">返回登录</RouterLink>
    </p>
  </div>
</template>
