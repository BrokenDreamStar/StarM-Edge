<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { Copy, ExternalLink, LoaderCircle, ShieldCheck, TriangleAlert } from 'lucide-vue-next'
import DrawerShell from './DrawerShell.vue'
import ConfirmDialog from './ConfirmDialog.vue'
import SettingStepper from './SettingStepper.vue'
import { useCopy } from '../lib/clipboard'
import { useSecurityStore } from '../stores/security'
import { useToastStore } from '../stores/toast'
import type { SecuritySettingsInput } from '../api/types'

interface SaveTask {
  patch: Partial<SecuritySettingsInput>
  access: boolean
  resolve: (error: string | null) => void
}

const security = useSecurityStore()
const toast = useToastStore()
const { copyText } = useCopy()

const policy = computed(() => security.settings)

const ttlHours = ref('24')
const maxAttempts = ref('5')
const lockMinutes = ref('15')
const allowPublic = ref(false)

const admin = computed(() => policy.value?.admin ?? null)
const adminPort = computed(() => admin.value?.port ?? 0)
const adminEnabled = computed(() => Boolean(admin.value?.enabled))

const portDrawer = ref(false)
const portDraft = ref('')
const portSaving = ref(false)
const portDialog = ref(false)
const nextAddress = ref('')

const portValue = computed(() => {
  const raw = String(portDraft.value).trim()
  if (!/^\d+$/.test(raw)) return null
  return Number(raw)
})
const portValid = computed(() => {
  const value = portValue.value
  return value !== null && value >= 1 && value <= 65535
})
const portUnchanged = computed(() => portValue.value === adminPort.value)
const portPreview = computed(() =>
  portValid.value && portValue.value !== null ? adminURL(portValue.value) : '',
)

const cidrDraft = ref('')
const cidrDrawer = ref(false)
const cidrSaving = ref(false)
let ttlSaveTimer: number | undefined
let attemptsSaveTimer: number | undefined
let lockSaveTimer: number | undefined
let draftsReady = false
let queue: SaveTask[] = []
let flushing = false

const cidrCount = computed(() => policy.value?.allowed_cidrs.length ?? 0)

function syncDrafts(force = false): void {
  const current = policy.value
  if (!current) return
  if (draftsReady && !force) return
  ttlHours.value = String(Math.round(current.token_ttl_minutes / 60))
  maxAttempts.value = String(current.login_max_attempts)
  lockMinutes.value = String(current.login_lock_minutes)
  allowPublic.value = current.allow_public_admin
  if (!cidrDrawer.value) cidrDraft.value = current.allowed_cidrs.join('\n')
  draftsReady = true
}

watch(
  policy,
  (current) => {
    if (current) syncDrafts()
  },
  { immediate: true },
)

onMounted(() => {
  void security.load()
})

onBeforeUnmount(() => {
  if (ttlSaveTimer !== undefined) {
    window.clearTimeout(ttlSaveTimer)
    void commitTtl()
  }
  if (attemptsSaveTimer !== undefined) {
    window.clearTimeout(attemptsSaveTimer)
    void commitAttempts()
  }
  if (lockSaveTimer !== undefined) {
    window.clearTimeout(lockSaveTimer)
    void commitLock()
  }
})

function warnIfBlocked(): void {
  const current = policy.value
  if (current && !current.current_ip_allowed) {
    toast.warning(
      '当前来源可能被拦截',
      `当前地址 ${current.current_ip} 不在允许范围内，请从内网访问或补充对应网段。`,
    )
  }
}

function adminURL(port: number): string {
  // 新地址始终指向管理端监听器本身，协议跟随 --admin-tls-*，而不是当前页面
  // 可能经过的反向代理协议。
  const protocol = admin.value?.tls ? 'https:' : 'http:'
  const hostname = window.location.hostname
  const host = hostname.includes(':') && !hostname.startsWith('[') ? `[${hostname}]` : hostname
  return `${protocol}//${host}:${port}/`
}

function openPortDrawer(): void {
  if (!admin.value?.enabled) return
  portDraft.value = String(admin.value.port)
  portDrawer.value = true
}

function closePortDrawer(): void {
  if (portSaving.value) return
  portDrawer.value = false
}

async function savePort(): Promise<void> {
  const port = portValue.value
  if (port === null || port < 1 || port > 65535) {
    toast.warning('请检查表单', '项目端口需要在 1 到 65535 之间')
    return
  }
  if (port === adminPort.value) {
    portDrawer.value = false
    return
  }

  portSaving.value = true
  const error = await security.changeAdminPort(port)
  portSaving.value = false
  if (error) {
    toast.error('端口修改失败', error)
    return
  }

  nextAddress.value = adminURL(security.settings?.admin.port ?? port)
  portDrawer.value = false
  portDialog.value = true
}

function openNewAddress(): void {
  if (!nextAddress.value) return
  window.location.assign(nextAddress.value)
}

function persist(
  patch: Partial<SecuritySettingsInput>,
  access = false,
): Promise<string | null> {
  return new Promise((resolve) => {
    queue.push({ patch, access, resolve })
    void flush()
  })
}

async function flush(): Promise<void> {
  if (flushing) return
  flushing = true

  let failure: string | null = null
  let accessSaved = false

  while (queue.length > 0 && !failure) {
    const task = queue.shift() as SaveTask
    const current = policy.value
    if (!current) {
      task.resolve('访问设置尚未加载')
      failure = '访问设置尚未加载'
      break
    }

    const input: SecuritySettingsInput = {
      token_ttl_minutes: current.token_ttl_minutes,
      allow_public_admin: current.allow_public_admin,
      allowed_cidrs: [...current.allowed_cidrs],
      login_max_attempts: current.login_max_attempts,
      login_lock_minutes: current.login_lock_minutes,
      ...task.patch,
    }

    const error = await security.save(input)
    task.resolve(error)
    if (error) {
      failure = error
    } else if (task.access) {
      accessSaved = true
    }
  }

  if (failure) {
    for (const task of queue) task.resolve(failure)
    queue = []
    syncDrafts(true)
  }

  flushing = false

  if (failure) {
    toast.error('设置保存失败', failure)
    return
  }
  if (accessSaved) warnIfBlocked()
}

function setPublic(value: boolean): void {
  const current = policy.value
  if (!current || value === allowPublic.value) return
  allowPublic.value = value
  void persist({ allow_public_admin: value }, true).then((error) => {
    if (error) allowPublic.value = policy.value?.allow_public_admin ?? false
  })
}

function scheduleTtlSave(): void {
  if (ttlSaveTimer !== undefined) window.clearTimeout(ttlSaveTimer)
  ttlSaveTimer = window.setTimeout(() => {
    ttlSaveTimer = undefined
    void commitTtl()
  }, 350)
}

function flushTtlSave(): void {
  if (ttlSaveTimer !== undefined) {
    window.clearTimeout(ttlSaveTimer)
    ttlSaveTimer = undefined
  }
  void commitTtl()
}

function scheduleAttemptsSave(): void {
  if (attemptsSaveTimer !== undefined) window.clearTimeout(attemptsSaveTimer)
  attemptsSaveTimer = window.setTimeout(() => {
    attemptsSaveTimer = undefined
    void commitAttempts()
  }, 350)
}

function flushAttemptsSave(): void {
  if (attemptsSaveTimer !== undefined) {
    window.clearTimeout(attemptsSaveTimer)
    attemptsSaveTimer = undefined
  }
  void commitAttempts()
}

function scheduleLockSave(): void {
  if (lockSaveTimer !== undefined) window.clearTimeout(lockSaveTimer)
  lockSaveTimer = window.setTimeout(() => {
    lockSaveTimer = undefined
    void commitLock()
  }, 350)
}

function flushLockSave(): void {
  if (lockSaveTimer !== undefined) {
    window.clearTimeout(lockSaveTimer)
    lockSaveTimer = undefined
  }
  void commitLock()
}

function openCidrDrawer(): void {
  const current = policy.value
  if (!current) return
  cidrDraft.value = current.allowed_cidrs.join('\n')
  cidrDrawer.value = true
}

function closeCidrDrawer(): void {
  if (cidrSaving.value) return
  cidrDrawer.value = false
  const current = policy.value
  cidrDraft.value = current ? current.allowed_cidrs.join('\n') : ''
}

async function saveCidrs(): Promise<void> {
  if (!policy.value || cidrSaving.value) return

  const items = cidrDraft.value
    .split(/[\n,]+/)
    .map((item) => item.trim())
    .filter(Boolean)

  if (items.length > 64) {
    toast.warning('请检查表单', '允许网段最多 64 条')
    return
  }

  cidrSaving.value = true
  const error = await persist({ allowed_cidrs: items }, true)
  cidrSaving.value = false
  if (error) return

  cidrDrawer.value = false
  cidrDraft.value = (policy.value?.allowed_cidrs ?? []).join('\n')
}

async function commitTtl(): Promise<void> {
  const current = policy.value
  if (!current) return

  const hours = Number(ttlHours.value)
  if (!Number.isInteger(hours) || hours < 1 || hours > 720) {
    toast.warning('请检查表单', '登录有效期需要在 1 到 720 小时之间')
    ttlHours.value = String(Math.round(current.token_ttl_minutes / 60))
    return
  }
  if (hours === Math.round(current.token_ttl_minutes / 60)) return

  const error = await persist({ token_ttl_minutes: hours * 60 })
  if (error) {
    ttlHours.value = String(Math.round(current.token_ttl_minutes / 60))
  }
}

async function commitAttempts(): Promise<void> {
  const current = policy.value
  if (!current) return

  const attempts = Number(maxAttempts.value)
  if (!Number.isInteger(attempts) || attempts < 3 || attempts > 20) {
    toast.warning('请检查表单', '登录失败上限需要在 3 到 20 次之间')
    maxAttempts.value = String(current.login_max_attempts)
    return
  }
  if (attempts === current.login_max_attempts) return

  const error = await persist({ login_max_attempts: attempts })
  if (error) {
    maxAttempts.value = String(current.login_max_attempts)
  }
}

async function commitLock(): Promise<void> {
  const current = policy.value
  if (!current) return

  const minutes = Number(lockMinutes.value)
  if (!Number.isInteger(minutes) || minutes < 1 || minutes > 1440) {
    toast.warning('请检查表单', '锁定时长需要在 1 到 1440 分钟之间')
    lockMinutes.value = String(current.login_lock_minutes)
    return
  }
  if (minutes === current.login_lock_minutes) return

  const error = await persist({ login_lock_minutes: minutes })
  if (error) {
    lockMinutes.value = String(current.login_lock_minutes)
  }
}

async function reload(): Promise<void> {
  await security.load(true)
  syncDrafts(true)
}
</script>

<template>
  <div>
    <section class="overflow-hidden rounded-box border border-base-300 bg-base-100">
      <header class="flex items-center gap-2 border-b border-base-300 bg-base-200 px-5 py-3.5">
        <ShieldCheck class="size-4 text-base-content/55" />
        <h2 class="text-[15px] font-semibold tracking-tight">访问设置</h2>
      </header>

      <div v-if="!policy" class="px-5 py-6">
        <div
          v-if="security.loading"
          class="flex items-center gap-2 text-[12px] text-base-content/55"
        >
          <LoaderCircle class="size-4 animate-spin" />
          <span>正在读取访问设置…</span>
        </div>
        <div v-else class="alert alert-error alert-soft py-2.5 text-xs">
          <span class="min-w-0 flex-1">{{ security.error || '读取访问设置失败' }}</span>
          <button type="button" class="btn btn-ghost btn-xs" @click="reload">重试</button>
        </div>
      </div>

      <template v-else>
        <div class="divide-y divide-base-300">
          <!-- 项目端口 -->
          <div class="flex flex-wrap items-center justify-between gap-3 px-5 py-4">
            <div class="min-w-0">
              <p class="text-[13px] font-semibold">项目端口</p>
              <p class="mt-0.5 text-[11px] text-base-content/50">
                修改后台访问端口,修改后需使用新端口打开
              </p>
            </div>
            <button
              type="button"
              class="btn btn-outline btn-sm ml-auto w-28 shrink-0"
              :disabled="!adminEnabled"
              @click="openPortDrawer"
            >
              修改端口
            </button>
          </div>

          <!-- 允许外网访问 -->
          <div class="px-5 py-4">
            <div class="flex flex-wrap items-center justify-between gap-3">
              <div class="min-w-0">
                <p class="text-[13px] font-semibold">允许外网访问</p>
                <p class="mt-0.5 text-[11px] text-base-content/50">是否允许外网访问</p>
              </div>
              <div
                class="join segmented ml-auto h-8 w-28 shrink-0 border-base-content"
                role="group"
                aria-label="允许外网访问"
              >
                <button
                  type="button"
                  class="btn join-item btn-sm h-full flex-1"
                  :class="allowPublic ? 'btn-ghost' : 'btn-neutral'"
                  :aria-pressed="!allowPublic"
                  @click="setPublic(false)"
                >
                  禁止
                </button>
                <button
                  type="button"
                  class="btn join-item btn-sm h-full flex-1"
                  :class="allowPublic ? 'btn-neutral' : 'btn-ghost'"
                  :aria-pressed="allowPublic"
                  @click="setPublic(true)"
                >
                  允许
                </button>
              </div>
            </div>

            <div
              v-if="allowPublic"
              role="alert"
              class="alert alert-warning alert-soft mt-3 py-2.5 text-xs"
            >
              <TriangleAlert class="size-4 shrink-0" />
              <span>公网来源可以直接打开管理控制台，请确保已启用 HTTPS 并设置强密码。</span>
            </div>
            <div
              v-if="!policy.current_ip_allowed"
              role="alert"
              class="alert alert-error alert-soft mt-3 py-2.5 text-xs"
            >
              <span>
                当前来源 {{ policy.current_ip }} 不在允许范围内，保存后可能立即断开访问。
              </span>
            </div>
          </div>

          <!-- 额外允许网段 -->
          <div class="px-5 py-4">
            <div class="flex flex-wrap items-center justify-between gap-3">
              <div class="min-w-0">
                <p class="text-[13px] font-semibold">额外允许网段</p>
                <p class="mt-0.5 text-[11px] text-base-content/50">
                  禁止外网访问时,额外放行的指定 IP / CIDR
                </p>
              </div>
              <div class="ml-auto flex shrink-0 items-center gap-3">
                <span v-if="cidrCount > 0" class="mono text-[12px] text-base-content/70">
                  {{ cidrCount }} 个网段
                </span>
                <button type="button" class="btn btn-outline btn-sm w-28" @click="openCidrDrawer">
                  编辑网段
                </button>
              </div>
            </div>
          </div>

          <!-- 登录有效期 -->
          <div class="flex flex-wrap items-center justify-between gap-3 px-5 py-4">
            <div class="min-w-0">
              <p class="text-[13px] font-semibold">登录有效期</p>
              <p class="mt-0.5 text-[11px] text-base-content/50">
                设置单独登录有效期,过期后需要重新登录
              </p>
            </div>
            <div class="ml-auto flex shrink-0 items-center">
              <SettingStepper
                v-model="ttlHours"
                unit="小时"
                :min="1"
                :max="720"
                input-label="登录有效期（小时）"
                decrease-label="减少登录有效期"
                increase-label="增加登录有效期"
                @adjust="scheduleTtlSave"
                @commit="flushTtlSave"
              />
            </div>
          </div>

          <!-- 登录失败上限 -->
          <div class="flex flex-wrap items-center justify-between gap-3 px-5 py-4">
            <div class="min-w-0">
              <p class="text-[13px] font-semibold">登录失败上限</p>
              <p class="mt-0.5 text-[11px] text-base-content/50">
                设置连续输错密码的次数上限,达到后临时锁定该 IP
              </p>
            </div>
            <div class="ml-auto flex shrink-0 items-center">
              <SettingStepper
                v-model="maxAttempts"
                unit="次"
                :min="3"
                :max="20"
                input-label="登录失败上限（次）"
                decrease-label="减少登录失败上限"
                increase-label="增加登录失败上限"
                @adjust="scheduleAttemptsSave"
                @commit="flushAttemptsSave"
              />
            </div>
          </div>

          <!-- 锁定时长 -->
          <div class="flex flex-wrap items-center justify-between gap-3 px-5 py-4">
            <div class="min-w-0">
              <p class="text-[13px] font-semibold">锁定时长</p>
              <p class="mt-0.5 text-[11px] text-base-content/50">
                设置触发锁定后,暂停该 IP 登录的时长
              </p>
            </div>
            <div class="ml-auto flex shrink-0 items-center">
              <SettingStepper
                v-model="lockMinutes"
                unit="分钟"
                :min="1"
                :max="1440"
                input-label="锁定时长（分钟）"
                decrease-label="减少锁定时长"
                increase-label="增加锁定时长"
                @adjust="scheduleLockSave"
                @commit="flushLockSave"
              />
            </div>
          </div>
        </div>

        <div
          v-if="policy.runtime_allow_public"
          role="alert"
          class="alert alert-warning alert-soft m-5 mt-0 py-2.5 text-xs"
        >
          <span>当前进程通过 --admin-allow-public 临时放行了公网访问，重启后按已保存设置执行。</span>
        </div>
      </template>
    </section>

    <DrawerShell
      id="starm-port-drawer"
      :open="portDrawer"
      title="修改项目端口"
      subtitle="保存后立即切换到新端口"
      eyebrow="访问设置"
      @close="closePortDrawer"
    >
      <form id="starm-port-form" class="space-y-4" @submit.prevent="savePort">
        <label class="block">
          <span class="field-label">监听端口</span>
          <input
            v-model="portDraft"
            type="text"
            inputmode="numeric"
            pattern="[0-9]*"
            maxlength="5"
            autocomplete="off"
            spellcheck="false"
            class="input input-bordered mono w-full"
            aria-label="项目端口"
            placeholder="28080"
          />
          <span class="hint">
            1–65535；当前监听 {{ admin?.address || '—' }}。
          </span>
          <span v-if="portPreview && !portUnchanged" class="hint mono block">
            新地址：{{ portPreview }}
          </span>
        </label>

        <div role="alert" class="alert alert-warning alert-soft py-2.5 text-xs">
          <TriangleAlert class="size-4 shrink-0" />
          <span>
            保存后管理控制台会立即切换端口，当前页面将失去连接，需要使用新地址重新登录；若通过反向代理或隧道访问，请同步更新上游端口。
          </span>
        </div>
      </form>

      <template #footer>
        <button
          type="button"
          class="btn btn-ghost btn-sm"
          :disabled="portSaving"
          @click="closePortDrawer"
        >
          取消
        </button>
        <button
          type="submit"
          form="starm-port-form"
          class="btn btn-neutral btn-sm"
          :disabled="portSaving || !portValid || portUnchanged"
        >
          <LoaderCircle v-if="portSaving" class="size-4 animate-spin" />
          {{ portSaving ? '切换中…' : '保存并切换' }}
        </button>
      </template>
    </DrawerShell>

    <DrawerShell
      id="starm-cidr-drawer"
      :open="cidrDrawer"
      title="编辑允许网段"
      subtitle="保存后立即生效"
      eyebrow="访问设置"
      @close="closeCidrDrawer"
    >
      <form id="starm-cidr-form" class="space-y-4" @submit.prevent="saveCidrs">
        <label class="block">
          <span class="field-label">允许的额外网段</span>
          <textarea
            v-model="cidrDraft"
            rows="6"
            class="textarea textarea-bordered mono w-full text-xs"
            placeholder="192.168.1.0/24&#10;fd00::/8"
            aria-label="允许的额外网段"
          ></textarea>
          <span class="hint">
            每行一个 CIDR 或 IP，最多 64 条；拒绝 0.0.0.0/0。IPv6 全局地址来源需要单独加入。
          </span>
        </label>
      </form>

      <template #footer>
        <button
          type="button"
          class="btn btn-ghost btn-sm"
          :disabled="cidrSaving"
          @click="closeCidrDrawer"
        >
          取消
        </button>
        <button
          type="submit"
          form="starm-cidr-form"
          class="btn btn-neutral btn-sm"
          :disabled="cidrSaving"
        >
          <LoaderCircle v-if="cidrSaving" class="size-4 animate-spin" />
          {{ cidrSaving ? '保存中…' : '保存网段' }}
        </button>
      </template>
    </DrawerShell>

    <ConfirmDialog
      id="starm-port-confirm"
      :open="portDialog"
      title="项目端口已更新"
      eyebrow="访问设置"
      @close="portDialog = false"
    >
      <div class="space-y-4">
        <p class="text-[13px] leading-relaxed text-base-content/65">
          旧端口已停止监听。请打开新地址，并使用管理员账号重新登录。
        </p>
        <div class="rounded-field border border-base-300 bg-base-200 px-3 py-2.5">
          <p class="text-[11px] font-medium text-base-content/50">新地址</p>
          <p class="mono mt-1 break-all text-[12px] font-semibold">{{ nextAddress }}</p>
        </div>
      </div>

      <template #footer>
        <button
          type="button"
          class="btn btn-outline btn-sm"
          @click="copyText(nextAddress, '新地址')"
        >
          <Copy class="size-4" />
          复制地址
        </button>
        <button type="button" class="btn btn-neutral btn-sm" @click="openNewAddress">
          <ExternalLink class="size-4" />
          打开新地址
        </button>
      </template>
    </ConfirmDialog>
  </div>
</template>
