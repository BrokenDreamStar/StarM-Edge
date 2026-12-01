<script setup lang="ts">
import { computed, ref } from 'vue'
import { useRouter } from 'vue-router'
import {
  Check,
  Eye,
  EyeOff,
  KeyRound,
  LoaderCircle,
  LogOut,
  UserRound,
} from 'lucide-vue-next'
import AccessSecuritySection from '../components/AccessSecuritySection.vue'
import BrandMark from '../components/BrandMark.vue'
import ConfirmDialog from '../components/ConfirmDialog.vue'
import DataBackupSection from '../components/DataBackupSection.vue'
import DrawerShell from '../components/DrawerShell.vue'
import PageHeader from '../components/PageHeader.vue'
import SoftwareUpdateSection from '../components/SoftwareUpdateSection.vue'
import ThemePreview from '../components/ThemePreview.vue'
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
import { useThemeStore } from '../stores/theme'
import { useUpdateStore } from '../stores/update'
import { useToastStore } from '../stores/toast'
import type { ThemeName, ThemePreference } from '../stores/theme'

const auth = useAuthStore()
const theme = useThemeStore()
const update = useUpdateStore()
const toast = useToastStore()
const router = useRouter()

const version = __APP_VERSION__
const displayVersion = computed(() => update.check?.current.release || `v${version}`)

const accountInitial = computed(() => (auth.username || '·').slice(0, 1).toUpperCase())

const passwordDrawer = ref(false)
const currentPassword = ref('')
const newPassword = ref('')
const confirmPassword = ref('')
const showPassword = ref(false)
const savingPassword = ref(false)

const usernameDrawer = ref(false)
const nextUsername = ref('')
const usernamePassword = ref('')
const savingUsername = ref(false)

const revokeDialog = ref(false)
const savingRevoke = ref(false)
const logoutDialog = ref(false)

const passwordOk = computed(() => isValidAdminPassword(newPassword.value))
const matched = computed(
  () => newPassword.value.length > 0 && newPassword.value === confirmPassword.value,
)

const themes: Array<{
  name: ThemePreference
  label: string
  /** 缩略图配色层；「跟随系统」用浅色、深色两层对半拼接。 */
  preview: ThemeName[]
}> = [
  { name: 'starm', label: '浅色', preview: ['starm'] },
  { name: 'starm-dark', label: '深色', preview: ['starm-dark'] },
  { name: 'system', label: '跟随系统', preview: ['starm', 'starm-dark'] },
]

function resetPasswordForm(): void {
  currentPassword.value = ''
  newPassword.value = ''
  confirmPassword.value = ''
  showPassword.value = false
}

function openPassword(): void {
  resetPasswordForm()
  passwordDrawer.value = true
}

async function changePassword(): Promise<void> {
  if (!currentPassword.value) {
    toast.warning('请检查表单', '请输入当前密码')
    return
  }
  if (newPassword.value.length < ADMIN_PASSWORD_MIN) {
    toast.warning('请检查表单', `新密码至少需要 ${ADMIN_PASSWORD_MIN} 个字符`)
    return
  }
  if (newPassword.value.length > ADMIN_PASSWORD_MAX) {
    toast.warning('请检查表单', `新密码不能超过 ${ADMIN_PASSWORD_MAX} 个字符`)
    return
  }
  if (!hasOnlyCredentialChars(newPassword.value)) {
    toast.warning('请检查表单', '新密码只能包含字母、数字和标点符号')
    return
  }
  if (!matched.value) {
    toast.warning('请检查表单', '两次输入的新密码不一致')
    return
  }

  savingPassword.value = true
  const error = await auth.changePassword(currentPassword.value, newPassword.value)
  savingPassword.value = false
  if (error) {
    toast.error('密码修改失败', error)
    return
  }
  passwordDrawer.value = false
  toast.success('密码已更新', '其他设备上的登录已失效')
}

function openUsername(): void {
  nextUsername.value = auth.username
  usernamePassword.value = ''
  usernameDrawer.value = true
}

async function changeUsername(): Promise<void> {
  const value = nextUsername.value.trim()
  if (!isValidAdminUsername(value)) {
    toast.warning('请检查表单', `用户名需要 ${ADMIN_USERNAME_MIN} 到 ${ADMIN_USERNAME_MAX} 个字符，只能包含字母、数字和 “. _ -”`)
    return
  }
  if (!usernamePassword.value) {
    toast.warning('请检查表单', '请输入当前密码')
    return
  }

  savingUsername.value = true
  const error = await auth.rename(value, usernamePassword.value)
  savingUsername.value = false
  if (error) {
    toast.error('用户名修改失败', error)
    return
  }
  usernameDrawer.value = false
  toast.success('管理员账号已更新', '其他设备上的登录已失效')
}

async function revokeAllSessions(): Promise<void> {
  savingRevoke.value = true
  const error = await auth.revokeAll()
  savingRevoke.value = false
  if (error) {
    toast.error('退出所有设备失败', error)
    return
  }
  revokeDialog.value = false
  auth.logout()
  await router.push('/login')
}

function logout(): void {
  logoutDialog.value = false
  auth.logout()
  router.push('/login')
}
</script>

<template>
  <div>
    <PageHeader title="设置" subtitle="账户设置、访问设置、数据备份、软件更新与外观偏好" />

    <div class="space-y-5">
      <!-- 外观设置 -->
      <section class="overflow-hidden rounded-box border border-base-300 bg-base-100">
        <header class="border-b border-base-300 bg-base-200 px-5 py-3.5">
          <h2 class="text-[15px] font-semibold tracking-tight">外观设置</h2>
        </header>

        <div class="grid max-w-3xl grid-cols-1 gap-5 px-5 py-5 sm:grid-cols-3">
          <button
            v-for="item in themes"
            :key="item.name"
            type="button"
            class="group flex flex-col items-center gap-3 rounded-box text-center outline-none"
            :aria-pressed="theme.preference === item.name"
            @click="theme.set(item.name)"
          >
            <span
              class="relative block w-full overflow-hidden rounded-field border ring-offset-2 ring-offset-base-100"
              :class="
                theme.preference === item.name
                  ? 'border-transparent ring-2 ring-primary'
                  : 'border-base-300 group-hover:border-base-content/30 group-focus-visible:ring-2 group-focus-visible:ring-base-content/25'
              "
            >
              <ThemePreview :layers="item.preview" />
            </span>

            <span class="text-sm font-medium leading-none">{{ item.label }}</span>
          </button>
        </div>
      </section>

      <!-- 账户设置 -->
      <section class="overflow-hidden rounded-box border border-base-300 bg-base-100">
        <header class="border-b border-base-300 bg-base-200 px-5 py-3.5">
          <h2 class="text-[15px] font-semibold tracking-tight">账户设置</h2>
        </header>

        <div class="flex flex-wrap items-center justify-between gap-4 px-5 py-4">
          <div class="flex min-w-0 items-center gap-3.5">
            <span
              class="grid size-11 shrink-0 place-items-center rounded-full bg-primary/10 text-sm font-semibold text-primary"
              aria-hidden="true"
            >
              {{ accountInitial }}
            </span>
            <div class="min-w-0">
              <p class="truncate text-[13.5px] font-semibold tracking-tight">
                {{ auth.username || '—' }}
              </p>
              <p class="mt-0.5 text-[11px] text-base-content/50">当前登录账户</p>
            </div>
          </div>
          <button type="button" class="btn btn-outline btn-sm w-28 shrink-0" @click="openUsername">
            修改账号
          </button>
        </div>

        <div class="flex flex-wrap items-center justify-between gap-4 border-t border-base-300 px-5 py-4">
          <div class="min-w-0">
            <p class="text-[13px] font-medium">登录密码</p>
            <p class="mt-0.5 text-[11px] text-base-content/50">修改后台登录密码</p>
          </div>
          <button type="button" class="btn btn-neutral btn-sm w-28 shrink-0" @click="openPassword">
            修改密码
          </button>
        </div>

        <div class="flex flex-wrap items-center justify-between gap-4 border-t border-base-300 px-5 py-4">
          <div class="min-w-0">
            <p class="text-[13px] font-medium">退出所有设备</p>
            <p class="mt-0.5 text-[11px] text-base-content/50">让所有已登录的设备立即下线</p>
          </div>
          <button
            type="button"
            class="btn btn-outline btn-error btn-sm w-28 shrink-0"
            @click="revokeDialog = true"
          >
            退出所有设备
          </button>
        </div>

        <div class="flex flex-wrap items-center justify-between gap-4 border-t border-base-300 px-5 py-4">
          <div class="min-w-0">
            <p class="text-[13px] font-medium">退出登录</p>
            <p class="mt-0.5 text-[11px] text-base-content/50">退出当前登录</p>
          </div>
          <button
            type="button"
            class="btn btn-outline btn-error btn-sm w-28 shrink-0"
            @click="logoutDialog = true"
          >
            退出登录
          </button>
        </div>
      </section>

      <!-- 访问设置 -->
      <AccessSecuritySection />

      <!-- 数据管理 -->
      <DataBackupSection />

      <!-- 软件更新 -->
      <SoftwareUpdateSection />

      <!-- 关于 -->
      <section
        class="flex flex-wrap items-center justify-between gap-3 rounded-box border border-base-300 bg-base-100 px-5 py-4"
      >
        <div class="flex items-center gap-3">
          <BrandMark :size="32" />
          <div class="min-w-0">
            <p class="text-[13.5px] font-semibold tracking-tight">StarM-Edge</p>
            <p class="mt-0.5 text-[11px] text-base-content/50">家庭网络边缘网关</p>
          </div>
        </div>
        <span class="mono text-[11px] text-base-content/50">{{ displayVersion }}</span>
      </section>
    </div>

    <!-- 修改管理员账号 -->
    <DrawerShell
      id="starm-username-drawer"
      :open="usernameDrawer"
      title="修改管理员账号"
      subtitle="当前密码用于确认身份"
      eyebrow="账户设置"
      @close="usernameDrawer = false"
    >
      <form id="starm-username-form" class="space-y-4" @submit.prevent="changeUsername">
        <label class="block">
          <span class="field-label">新账号名</span>
          <span class="input input-bordered flex w-full items-center gap-2">
            <UserRound class="size-4 shrink-0 text-base-content/30" />
            <input
              v-model="nextUsername"
              type="text"
              autocomplete="username"
              class="grow bg-transparent outline-none"
              :placeholder="`${ADMIN_USERNAME_MIN}–${ADMIN_USERNAME_MAX} 个字符`"
            />
          </span>
          <span class="hint">修改后旧令牌全部失效，仅当前会话保留新令牌。</span>
        </label>

        <label class="block">
          <span class="field-label">当前密码</span>
          <span class="input input-bordered flex w-full items-center gap-2">
            <KeyRound class="size-4 shrink-0 text-base-content/30" />
            <input
              v-model="usernamePassword"
              type="password"
              autocomplete="current-password"
              class="grow bg-transparent outline-none"
              placeholder="输入当前密码"
            />
          </span>
        </label>
      </form>

      <template #footer>
        <button type="button" class="btn btn-ghost btn-sm" @click="usernameDrawer = false">取消</button>
        <button
          type="submit"
          form="starm-username-form"
          class="btn btn-neutral btn-sm"
          :disabled="savingUsername"
        >
          <LoaderCircle v-if="savingUsername" class="size-4 animate-spin" />
          {{ savingUsername ? '保存中…' : '保存账号' }}
        </button>
      </template>
    </DrawerShell>

    <!-- 修改密码 -->
    <DrawerShell
      id="starm-password-drawer"
      :open="passwordDrawer"
      title="修改登录密码"
      subtitle="修改后其他设备需要重新登录"
      eyebrow="账户设置"
      @close="passwordDrawer = false"
    >
      <form id="starm-password-form" class="space-y-4" @submit.prevent="changePassword">
        <label class="block">
          <span class="field-label">当前密码</span>
          <span class="input input-bordered flex w-full items-center gap-2">
            <input
              v-model="currentPassword"
              :type="showPassword ? 'text' : 'password'"
              autocomplete="current-password"
              class="grow bg-transparent outline-none"
              placeholder="输入当前密码"
            />
            <button
              type="button"
              class="btn btn-ghost btn-xs btn-square text-base-content/50"
              :aria-label="showPassword ? '隐藏密码' : '显示密码'"
              @click="showPassword = !showPassword"
            >
              <EyeOff v-if="showPassword" class="size-3.5" />
              <Eye v-else class="size-3.5" />
            </button>
          </span>
        </label>

        <label class="block">
          <span class="field-label">新密码</span>
          <input
            v-model="newPassword"
            type="password"
            autocomplete="new-password"
            class="input input-bordered w-full"
            :placeholder="`${ADMIN_PASSWORD_MIN}–${ADMIN_PASSWORD_MAX} 个字符`"
          />
          <span class="hint inline-flex items-center gap-1" :class="passwordOk ? 'text-success' : ''">
            <Check v-if="passwordOk" class="size-3" />
            {{ ADMIN_PASSWORD_MIN }}–{{ ADMIN_PASSWORD_MAX }} 个字符，仅限字母、数字和标点符号
          </span>
        </label>

        <label class="block">
          <span class="field-label">确认新密码</span>
          <input
            v-model="confirmPassword"
            type="password"
            autocomplete="new-password"
            class="input input-bordered w-full"
            placeholder="再次输入新密码"
          />
          <span class="hint inline-flex items-center gap-1" :class="matched ? 'text-success' : ''">
            <Check v-if="matched" class="size-3" />
            两次输入需保持一致
          </span>
        </label>
      </form>

      <template #footer>
        <button type="button" class="btn btn-ghost btn-sm" @click="passwordDrawer = false">取消</button>
        <button
          type="submit"
          form="starm-password-form"
          class="btn btn-neutral btn-sm"
          :disabled="savingPassword"
        >
          <LoaderCircle v-if="savingPassword" class="size-4 animate-spin" />
          {{ savingPassword ? '保存中…' : '更新密码' }}
        </button>
      </template>
    </DrawerShell>

    <!-- 退出所有设备 -->
    <ConfirmDialog
      id="starm-revoke-confirm"
      :open="revokeDialog"
      title="确认退出所有设备"
      subtitle="此操作会吊销全部登录令牌"
      eyebrow="账户设置"
      @close="revokeDialog = false"
    >
      <div class="space-y-4">
        <p class="text-[13px] leading-relaxed text-base-content/65">
          包括当前设备在内的所有会话都会立即失效，需要重新输入账号密码登录。
        </p>
        <div role="alert" class="alert alert-error alert-soft py-2.5 text-xs">
          <LogOut class="size-4 shrink-0" />
          <span>适用于怀疑密码泄露或设备遗失的场景。</span>
        </div>
      </div>

      <template #footer>
        <button type="button" class="btn btn-ghost btn-sm" @click="revokeDialog = false">取消</button>
        <button type="button" class="btn btn-error btn-sm" :disabled="savingRevoke" @click="revokeAllSessions">
          <LoaderCircle v-if="savingRevoke" class="size-4 animate-spin" />
          {{ savingRevoke ? '正在退出…' : '确认退出所有设备' }}
        </button>
      </template>
    </ConfirmDialog>

    <!-- 退出登录 -->
    <ConfirmDialog
      id="starm-logout-confirm"
      :open="logoutDialog"
      title="确认退出登录"
      subtitle="结束当前设备上的管理会话"
      eyebrow="账户设置"
      @close="logoutDialog = false"
    >
      <div class="space-y-4">
        <p class="text-[13px] leading-relaxed text-base-content/65">
          退出后将返回登录页，需要重新输入账号和密码才能再次进入管理控制台。
        </p>
        <div role="alert" class="alert alert-info alert-soft py-2.5 text-xs">
          <LogOut class="size-4 shrink-0" />
          <span>仅结束当前设备的会话，其他设备上的登录仍然有效。</span>
        </div>
      </div>

      <template #footer>
        <button type="button" class="btn btn-ghost btn-sm" @click="logoutDialog = false">取消</button>
        <button type="button" class="btn btn-error btn-sm" @click="logout">
          <LogOut class="size-4" />
          确认退出登录
        </button>
      </template>
    </ConfirmDialog>
  </div>
</template>
