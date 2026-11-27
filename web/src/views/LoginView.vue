<script setup lang="ts">
import { ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { CircleAlert, Eye, EyeOff, LoaderCircle, LockKeyhole, UserRound } from 'lucide-vue-next'
import BrandMark from '../components/BrandMark.vue'
import { useAuthStore } from '../stores/auth'

const auth = useAuthStore()
const router = useRouter()
const route = useRoute()

const username = ref('')
const password = ref('')
const showPassword = ref(false)

async function submit(): Promise<void> {
  if (!username.value.trim() || !password.value) {
    auth.error = '请输入用户名和密码'
    return
  }
  const ok = await auth.login(username.value.trim(), password.value)
  if (ok) {
    const redirect = route.query.redirect
    await router.replace(typeof redirect === 'string' ? redirect : '/overview')
    return
  }
  if (auth.initialized === false) {
    await router.replace('/setup')
  }
}
</script>

<template>
  <main class="flex min-h-screen items-center justify-center bg-[var(--page-bg)] px-5 py-12">
    <div class="w-full max-w-[24rem] rounded-box border border-base-300 bg-base-100 p-6 sm:p-8">
      <div class="mb-8">
        <BrandMark :size="32" wordmark />
      </div>

      <h1 class="text-[24px] font-semibold tracking-tight">登录以继续</h1>

      <form class="mt-8 space-y-4" @submit.prevent="submit">
        <label class="block">
          <span class="field-label">用户名</span>
          <span class="input input-bordered flex w-full items-center gap-2">
            <UserRound class="size-4 shrink-0 text-base-content/30" />
            <input
              v-model="username"
              type="text"
              autocomplete="username"
              class="grow bg-transparent outline-none"
              placeholder="请输入用户名"
            />
          </span>
        </label>

        <label class="block">
          <span class="field-label">密码</span>
          <span class="input input-bordered flex w-full items-center gap-2">
            <LockKeyhole class="size-4 shrink-0 text-base-content/30" />
            <input
              v-model="password"
              :type="showPassword ? 'text' : 'password'"
              autocomplete="current-password"
              class="grow bg-transparent outline-none"
              placeholder="请输入密码"
            />
            <button
              type="button"
              class="btn btn-ghost btn-xs btn-square text-base-content/55 hover:text-base-content"
              :aria-label="showPassword ? '隐藏密码' : '显示密码'"
              @click="showPassword = !showPassword"
            >
              <EyeOff v-if="showPassword" class="size-3.5" />
              <Eye v-else class="size-3.5" />
            </button>
          </span>
        </label>

        <div v-if="auth.error" role="alert" class="alert alert-error alert-soft py-2.5 text-xs">
          <CircleAlert class="size-4 shrink-0" />
          <span>{{ auth.error }}</span>
        </div>

        <button type="submit" class="btn btn-neutral w-full" :disabled="auth.pending">
          <LoaderCircle v-if="auth.pending" class="size-4 animate-spin" />
          {{ auth.pending ? '正在验证…' : '登录' }}
        </button>
      </form>
    </div>
  </main>
</template>
