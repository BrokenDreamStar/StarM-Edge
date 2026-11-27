<script setup lang="ts">
import { computed, ref } from 'vue'
import { useRouter } from 'vue-router'
import {
  Check,
  CircleAlert,
  Eye,
  EyeOff,
  LoaderCircle,
  LockKeyhole,
  ShieldCheck,
  UserRound,
} from 'lucide-vue-next'
import BrandMark from '../components/BrandMark.vue'
import {
  ADMIN_PASSWORD_MAX,
  ADMIN_PASSWORD_MIN,
  ADMIN_USERNAME_MAX,
  ADMIN_USERNAME_MIN,
  hasOnlyCredentialChars,
  isValidAdminPassword,
  isValidAdminUsername,
} from '../lib/credentials'
import { useAuthStore } from '../stores/auth'

const auth = useAuthStore()
const router = useRouter()

const username = ref('')
const password = ref('')
const confirmPassword = ref('')
const showPassword = ref(false)
const formError = ref('')

const usernameOk = computed(() => isValidAdminUsername(username.value))

const passwordOk = computed(() => isValidAdminPassword(password.value))
const matched = computed(
  () => confirmPassword.value.length > 0 && password.value === confirmPassword.value,
)
const canSubmit = computed(
  () => usernameOk.value && passwordOk.value && matched.value && !auth.pending,
)

async function submit(): Promise<void> {
  formError.value = ''
  if (!usernameOk.value) {
    formError.value = `用户名需要 ${ADMIN_USERNAME_MIN} 到 ${ADMIN_USERNAME_MAX} 个字符，只能包含字母、数字和 “. _ -”`
    return
  }
  if (password.value.length < ADMIN_PASSWORD_MIN) {
    formError.value = `密码至少需要 ${ADMIN_PASSWORD_MIN} 个字符`
    return
  }
  if (password.value.length > ADMIN_PASSWORD_MAX) {
    formError.value = `密码不能超过 ${ADMIN_PASSWORD_MAX} 个字符`
    return
  }
  if (!hasOnlyCredentialChars(password.value)) {
    formError.value = '密码只能包含字母、数字和标点符号'
    return
  }
  if (!matched.value) {
    formError.value = '两次输入的密码不一致'
    return
  }

  const ok = await auth.setup(username.value.trim(), password.value)
  if (ok) {
    await router.replace('/overview')
    return
  }
  if (auth.initialized) {
    await router.replace('/login')
  }
}
</script>

<template>
  <main class="flex min-h-screen items-center justify-center bg-[var(--page-bg)] px-5 py-12">
    <div class="w-full max-w-[26rem] rounded-box border border-base-300 bg-base-100 p-6 sm:p-8">
      <div class="mb-8">
        <BrandMark :size="32" wordmark />
      </div>

      <div class="flex items-center gap-3">
        <span class="grid size-9 shrink-0 place-items-center rounded-full bg-primary/10 text-primary">
          <ShieldCheck class="size-4" />
        </span>
        <h1 class="text-[22px] font-semibold tracking-tight">创建管理员账户</h1>
      </div>

      <form class="mt-7 space-y-4" @submit.prevent="submit">
        <label class="block">
          <span class="field-label">管理员账号</span>
          <span class="input input-bordered flex w-full items-center gap-2">
            <UserRound class="size-4 shrink-0 text-base-content/30" />
            <input
              v-model="username"
              type="text"
              autocomplete="username"
              class="grow bg-transparent outline-none"
              placeholder="admin"
              autofocus
            />
          </span>
          <span class="hint inline-flex items-center gap-1" :class="usernameOk ? 'text-success' : ''">
            <Check v-if="usernameOk" class="size-3" />
            {{ ADMIN_USERNAME_MIN }}–{{ ADMIN_USERNAME_MAX }} 个字符，仅限字母、数字和 <span class="mono">. _ -</span>
          </span>
        </label>

        <label class="block">
          <span class="field-label">登录密码</span>
          <span class="input input-bordered flex w-full items-center gap-2">
            <LockKeyhole class="size-4 shrink-0 text-base-content/30" />
            <input
              v-model="password"
              :type="showPassword ? 'text' : 'password'"
              autocomplete="new-password"
              class="grow bg-transparent outline-none"
              :placeholder="`${ADMIN_PASSWORD_MIN}–${ADMIN_PASSWORD_MAX} 个字符`"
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
          <span class="hint inline-flex items-center gap-1" :class="passwordOk ? 'text-success' : ''">
            <Check v-if="passwordOk" class="size-3" />
            {{ ADMIN_PASSWORD_MIN }}–{{ ADMIN_PASSWORD_MAX }} 个字符，仅限字母、数字和标点符号
          </span>
        </label>

        <label class="block">
          <span class="field-label">确认密码</span>
          <span class="input input-bordered flex w-full items-center gap-2">
            <LockKeyhole class="size-4 shrink-0 text-base-content/30" />
            <input
              v-model="confirmPassword"
              type="password"
              autocomplete="new-password"
              class="grow bg-transparent outline-none"
              placeholder="再次输入登录密码"
            />
          </span>
          <span class="hint inline-flex items-center gap-1" :class="matched ? 'text-success' : ''">
            <Check v-if="matched" class="size-3" />
            两次输入需保持一致
          </span>
        </label>

        <div v-if="formError || auth.error" role="alert" class="alert alert-error alert-soft py-2.5 text-xs">
          <CircleAlert class="size-4 shrink-0" />
          <span>{{ formError || auth.error }}</span>
        </div>

        <button type="submit" class="btn btn-neutral w-full" :disabled="!canSubmit">
          <LoaderCircle v-if="auth.pending" class="size-4 animate-spin" />
          {{ auth.pending ? '正在创建…' : '创建并登录' }}
        </button>
      </form>
    </div>
  </main>
</template>
