<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import {
  ArrowUpCircle,
  CircleCheck,
  ExternalLink,
  LoaderCircle,
  RefreshCw,
  TriangleAlert,
} from 'lucide-vue-next'
import ConfirmDialog from './ConfirmDialog.vue'
import { formatBytes, formatDateTime } from '../lib/format'
import { useToastStore } from '../stores/toast'
import { useUpdateStore } from '../stores/update'

const update = useUpdateStore()
const toast = useToastStore()
const confirmOpen = ref(false)
const version = __APP_VERSION__

const current = computed(() => update.check?.current ?? null)
const latest = computed(() => update.check?.latest ?? null)
const hasUpdate = computed(
  () => update.check?.has_update === true && latest.value !== null && !update.check?.error,
)
const canApply = computed(
  () => hasUpdate.value && Boolean(latest.value?.asset_name) && !update.updating,
)
const currentTag = computed(() => current.value?.release || `v${current.value?.version || version}`)

const showStatus = computed(
  () =>
    update.updating ||
    Boolean(update.waitError) ||
    update.status?.phase === 'error',
)

const statusError = computed(() => {
  if (update.waiting) return ''
  if (update.status?.phase === 'error') return update.status.error || '更新过程中出现错误'
  return ''
})

const progressText = computed(() => {
  const state = update.status
  if (update.waiting) return '管理服务正在重启，页面连接会短暂中断。'
  if (!state) return ''
  if (state.phase === 'downloading') {
    const total = state.total ? formatBytes(state.total) : '—'
    return `${formatBytes(state.received)} / ${total}`
  }
  if (state.phase === 'verifying') return '归档已下载，正在校验 sha256 与可执行文件。'
  if (state.phase === 'installing') return '校验通过，正在写入并替换当前程序文件。'
  if (state.phase === 'restarting') return '新版本已就位，正在重启管理服务。'
  return ''
})

const showInlineError = computed(
  () =>
    !update.updating &&
    (Boolean(update.checkError) ||
      Boolean(update.check?.error && !update.check.current.supported)),
)

onMounted(() => {
  void update.initialize()
})

function checkNow(): void {
  void update.checkNow(true, true)
}

function openConfirm(): void {
  if (!canApply.value) return
  confirmOpen.value = true
}

async function confirmApply(): Promise<void> {
  const target = latest.value
  if (!target) return
  confirmOpen.value = false
  const error = await update.apply(target.tag)
  if (error) {
    toast.error('无法开始更新', error)
    return
  }
  toast.info('已开始更新', `正在下载 ${target.tag}`)
}
</script>

<template>
  <section class="overflow-hidden rounded-box border border-base-300 bg-base-100">
    <header class="flex items-center gap-2 border-b border-base-300 bg-base-200 px-5 py-3.5">
      <RefreshCw class="size-4 text-base-content/55" />
      <h2 class="text-[15px] font-semibold tracking-tight">软件更新</h2>
    </header>

    <div class="flex flex-wrap items-center justify-between gap-4 px-5 py-4">
      <div class="min-w-0">
        <p class="text-[13px] font-medium">当前版本</p>
        <p class="mono mt-0.5 text-[11px] text-base-content/50">
          {{ currentTag }}
          <span v-if="current?.platform"> · {{ current.platform }}</span>
        </p>
      </div>
      <button
        type="button"
        class="btn btn-outline btn-sm w-28 shrink-0"
        :disabled="update.checking || update.updating"
        @click="checkNow"
      >
        <LoaderCircle v-if="update.checking" class="size-4 animate-spin" />
        <RefreshCw v-else class="size-4" />
        {{ update.checking ? '检查中…' : '检查更新' }}
      </button>
    </div>

    <div class="border-t border-base-300 px-5 py-4">
      <div v-if="update.checking && !update.check" class="flex items-center gap-2 text-[12px] text-base-content/55">
        <span class="loading loading-spinner loading-xs text-primary"></span>
        正在检查 GitHub Releases…
      </div>

      <div v-else-if="showInlineError" role="alert" class="alert alert-warning alert-soft py-2.5 text-xs">
        <TriangleAlert class="size-4 shrink-0" />
        <span>{{ update.checkError || update.check?.error }}</span>
        <a
          v-if="update.check?.releases_url"
          class="btn btn-ghost btn-xs shrink-0"
          :href="update.check.releases_url"
          target="_blank"
          rel="noopener noreferrer"
        >
          发布页
          <ExternalLink class="size-3" />
        </a>
      </div>

      <div
        v-else-if="hasUpdate && latest"
        class="flex flex-wrap items-center justify-between gap-4 rounded-box border border-primary/25 bg-primary/5 px-4 py-3.5"
      >
        <div class="flex min-w-0 items-start gap-3">
          <span class="grid size-9 shrink-0 place-items-center rounded-full bg-primary/10 text-primary">
            <ArrowUpCircle class="size-4" />
          </span>
          <div class="min-w-0">
            <p class="text-[13px] font-semibold tracking-tight">
              发现新版本 <span class="mono">{{ latest.tag }}</span>
            </p>
            <p class="mt-0.5 text-[11px] text-base-content/55">
              发布于 {{ latest.published_at ? formatDateTime(latest.published_at) : '—' }}
            </p>
            <a
              class="link link-hover mt-1 inline-flex items-center gap-1 text-[11px] text-primary"
              :href="latest.html_url"
              target="_blank"
              rel="noopener noreferrer"
            >
              查看发布说明
              <ExternalLink class="size-3" />
            </a>
          </div>
        </div>
        <button
          type="button"
          class="btn btn-neutral btn-sm shrink-0"
          :disabled="!canApply"
          @click="openConfirm"
        >
          <ArrowUpCircle class="size-4" />
          立即更新
        </button>
      </div>

      <div v-else-if="update.check?.error" role="alert" class="alert alert-warning alert-soft py-2.5 text-xs">
        <TriangleAlert class="size-4 shrink-0" />
        <span>{{ update.check.error }}</span>
        <a
          v-if="update.check.releases_url"
          class="btn btn-ghost btn-xs shrink-0"
          :href="update.check.releases_url"
          target="_blank"
          rel="noopener noreferrer"
        >
          发布页
          <ExternalLink class="size-3" />
        </a>
      </div>

      <div v-else-if="update.check?.latest" class="flex flex-wrap items-center gap-2.5 text-[12px]">
        <span class="status status-success"></span>
        <span class="font-medium">当前已是最新版本</span>
        <span class="mono text-base-content/50">{{ update.check.latest.tag }}</span>
        <a
          v-if="update.check.releases_url"
          class="link link-hover ml-auto inline-flex items-center gap-1 text-[11px] text-base-content/55"
          :href="update.check.releases_url"
          target="_blank"
          rel="noopener noreferrer"
        >
          查看发布记录
          <ExternalLink class="size-3" />
        </a>
      </div>

      <div v-else-if="!update.checking && !update.updating" class="flex items-center gap-2 text-[12px] text-base-content/50">
        <CircleCheck class="size-4" />
        尚未检查更新
      </div>


      <div v-if="showStatus" class="mt-4 rounded-box border border-base-300 px-4 py-3.5">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <div class="flex min-w-0 items-center gap-2">
            <LoaderCircle v-if="update.updating" class="size-4 shrink-0 animate-spin text-primary" />
            <TriangleAlert v-else-if="statusError" class="size-4 shrink-0 text-error" />
            <span class="text-[13px] font-medium">{{ update.phaseLabel }}</span>
          </div>
          <span v-if="update.status?.phase === 'downloading'" class="mono text-[11px] text-base-content/55">
            {{ update.percent }}%
          </span>
        </div>

        <progress
          v-if="update.status?.phase === 'downloading'"
          class="progress progress-primary mt-3 w-full"
          :value="update.percent"
          max="100"
        ></progress>

        <p v-if="progressText" class="mt-2 text-[11px] leading-relaxed text-base-content/55">
          {{ progressText }}
        </p>
        <p v-if="update.waiting" class="mt-1 text-[11px] leading-relaxed text-base-content/50">
          服务恢复后页面会自动刷新，无需重复点击。
        </p>

        <div v-if="statusError" role="alert" class="alert alert-error alert-soft mt-3 py-2.5 text-xs">
          <TriangleAlert class="size-4 shrink-0" />
          <span>{{ statusError }}</span>
          <button type="button" class="btn btn-ghost btn-xs shrink-0" @click="checkNow">
            重新检查
          </button>
        </div>

        <div v-if="update.waitError" role="alert" class="alert alert-error alert-soft mt-3 py-2.5 text-xs">
          <TriangleAlert class="size-4 shrink-0" />
          <span>{{ update.waitError }}</span>
          <button type="button" class="btn btn-ghost btn-xs shrink-0" @click="update.reloadPage">
            刷新页面
          </button>
        </div>
      </div>
    </div>

    <ConfirmDialog
      id="starm-update-confirm"
      :open="confirmOpen"
      title="确认更新 StarM-Edge"
      subtitle="更新会下载、校验并替换当前程序文件"
      eyebrow="软件更新"
      @close="confirmOpen = false"
    >
      <div class="space-y-4">
        <p class="text-[13px] leading-relaxed text-base-content/70">
          将从
          <span class="mono">{{ currentTag }}</span>
          更新到
          <span class="mono">{{ latest?.tag }}</span>。
        </p>
        <div role="alert" class="alert alert-warning alert-soft py-2.5 text-xs">
          <TriangleAlert class="size-4 shrink-0" />
          <span>
            更新完成后管理服务会自动重启，控制台页面、反向代理与端口转发会短暂中断。建议在低峰时段执行，并确保运行用户对程序所在目录有写权限。
          </span>
        </div>
        <a
          v-if="latest?.html_url"
          class="link link-hover inline-flex items-center gap-1 text-[12px] text-primary"
          :href="latest.html_url"
          target="_blank"
          rel="noopener noreferrer"
        >
          在 GitHub 查看该版本
          <ExternalLink class="size-3" />
        </a>
      </div>

      <template #footer>
        <button type="button" class="btn btn-ghost btn-sm" @click="confirmOpen = false">
          取消
        </button>
        <button type="button" class="btn btn-neutral btn-sm" @click="confirmApply">
          <ArrowUpCircle class="size-4" />
          确认更新
        </button>
      </template>
    </ConfirmDialog>
  </section>
</template>
