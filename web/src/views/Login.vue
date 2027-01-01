<script setup lang="ts">
import { ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useAuthStore } from '@/stores/auth'
import { ApiError } from '@/api/client'

const auth = useAuthStore()
const route = useRoute()
const router = useRouter()

const login = ref('')
const password = ref('')
const submitting = ref(false)
const errorMessage = ref('')

// 登录失败保留输入并提示，不自动重发。
async function submit(): Promise<void> {
  if (!login.value || !password.value) {
    errorMessage.value = '请输入登录名与口令'
    return
  }
  submitting.value = true
  errorMessage.value = ''
  try {
    await auth.login(login.value, password.value)
    const redirect = route.query.redirect
    const target = typeof redirect === 'string' && redirect.startsWith('/') ? redirect : '/settings/workspace'
    await router.push(target)
  } catch (err) {
    if (err instanceof ApiError) {
      errorMessage.value = `${err.message}（${err.code}）`
    } else {
      errorMessage.value = '网络错误，请稍后重试'
    }
  } finally {
    submitting.value = false
  }
}
</script>

<template>
  <div class="login-page">
    <el-form class="login-card" label-width="72px" @submit.prevent="submit">
      <h2>uModel 同步平台</h2>
      <el-form-item label="登录名">
        <el-input v-model="login" name="login" autocomplete="username" />
      </el-form-item>
      <el-form-item label="口令">
        <el-input v-model="password" name="password" type="password" show-password autocomplete="current-password" />
      </el-form-item>
      <div v-if="errorMessage" class="error" role="alert">{{ errorMessage }}</div>
      <el-button type="primary" :loading="submitting" native-type="submit" @click="submit">登录</el-button>
    </el-form>
  </div>
</template>

<style scoped>
.login-page {
  display: flex;
  align-items: center;
  justify-content: center;
  min-height: 100vh;
  background: var(--bg);
}
.login-card {
  width: 360px;
  padding: 24px;
  background: var(--panel);
  border: 1px solid var(--border);
  border-radius: var(--radius);
  box-shadow: var(--shadow);
}
.login-card h2 {
  font-size: 18px;
  margin-bottom: 16px;
}
.error {
  color: var(--danger);
  margin-bottom: 12px;
}
</style>
