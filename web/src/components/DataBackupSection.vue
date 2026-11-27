<script setup lang="ts">
import { computed, ref, useTemplateRef, watch } from 'vue'
import {
  Database,
  Download,
  LoaderCircle,
  ShieldAlert,
  TriangleAlert,
  Upload,
} from 'lucide-vue-next'
import ConfirmDialog from './ConfirmDialog.vue'
import DrawerShell from './DrawerShell.vue'
import { backupApi } from '../api/endpoints'
import { countBackup, MAX_BACKUP_BYTES, parseBackupDocument } from '../lib/backup'
import { formatBytes, formatDateTime } from '../lib/format'
import { useToastStore } from '../stores/toast'
import type { BackupCounts, BackupDocument, BackupMode } from '../api/types'

const toast = useToastStore()

const exportDialog = ref(false)
const exporting = ref(false)
const importDrawer = ref(false)
const importing = ref(false)
const fileName = ref('')
const fileSize = ref(0)
const parsed = ref<BackupDocument | null>(null)
const parseError = ref('')
const mode = ref<BackupMode>('merge')
const replaceConfirmed = ref(false)
const fileInput = useTemplateRef<HTMLInputElement>('fileInput')

const counts = computed<BackupCounts | null>(() =>
  parsed.value ? countBackup(parsed.value) : null,
)

const countItems = computed(() => {
  const value = counts.value
  if (!value) return []
  return [
    { key: 'providers', label: '服务商', value: value.providers },
    { key: 'hosts', label: '站点', value: value.hosts },
    { key: 'streams', label: '端口转发', value: value.streams },
    { key: 'certificates', label: '证书', value: value.certificates },
    { key: 'ddns', label: 'DDNS', value: value.ddns },
    { key: 'tunnels', label: '隧道', value: value.tunnels },
  ]
})

const canImport = computed(
  () =>
    parsed.value !== null &&
    !parseError.value &&
    (mode.value === 'merge' || replaceConfirmed.value),
)

const backupMeta = computed(() => {
  if (!parsed.value) return ''
  const sourceVersion = parsed.value.app_version?.trim() || '未知版本'
  return `导出于 ${formatDateTime(parsed.value.created_at)} · 来源版本 ${sourceVersion}`
})

watch(mode, (value) => {
  if (value === 'merge') replaceConfirmed.value = false
})

function resetImport(): void {
  fileName.value = ''
  fileSize.value = 0
  parsed.value = null
  parseError.value = ''
  mode.value = 'merge'
  replaceConfirmed.value = false
  if (fileInput.value) fileInput.value.value = ''
}

function openExport(): void {
  exportDialog.value = true
}

function closeExport(): void {
  if (exporting.value) return
  exportDialog.value = false
}

function openImport(): void {
  resetImport()
  importDrawer.value = true
}

function closeImport(): void {
  if (importing.value) return
  importDrawer.value = false
  resetImport()
}

async function onFileChange(event: Event): Promise<void> {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  parsed.value = null
  parseError.value = ''
  fileName.value = ''
  fileSize.value = 0
  replaceConfirmed.value = false
  if (!file) return

  fileName.value = file.name
  fileSize.value = file.size
  if (file.size > MAX_BACKUP_BYTES) {
    parseError.value = `备份文件不能超过 ${formatBytes(MAX_BACKUP_BYTES)}`
    return
  }
  try {
    parsed.value = parseBackupDocument(await file.text())
  } catch (error) {
    parseError.value = error instanceof Error ? error.message : '读取备份文件失败'
  }
}

async function exportBackup(): Promise<void> {
  if (exporting.value) return
  exporting.value = true
  try {
    const { blob, filename } = await backupApi.download()
    const url = URL.createObjectURL(blob)
    const anchor = document.createElement('a')
    anchor.href = url
    anchor.download = filename || 'starm-edge-backup.json'
    document.body.appendChild(anchor)
    anchor.click()
    anchor.remove()
    window.setTimeout(() => URL.revokeObjectURL(url), 1000)
    exportDialog.value = false
    toast.success('备份已导出', filename)
  } catch (error) {
    toast.error('导出备份失败', error instanceof Error ? error.message : '请稍后重试')
  } finally {
    exporting.value = false
  }
}

async function runImport(): Promise<void> {
  if (!parsed.value || !canImport.value || importing.value) return
  importing.value = true
  try {
    const result = await backupApi.restore(mode.value, parsed.value)
    importDrawer.value = false
    resetImport()
    toast.success('数据导入完成', importSummary(result.imported))
    if (result.warnings?.length) {
      const detail =
        result.warnings.length > 1
          ? `${result.warnings[0]}（共 ${result.warnings.length} 条提醒）`
          : result.warnings[0]
      toast.warning('导入完成但有提醒', detail)
    }
  } catch (error) {
    toast.error('导入数据失败', error instanceof Error ? error.message : '请稍后重试')
  } finally {
    importing.value = false
  }
}

function importSummary(value: BackupCounts): string {
  return `服务商 ${value.providers} · 站点 ${value.hosts} · 端口转发 ${value.streams} · 证书 ${value.certificates} · DDNS ${value.ddns} · 隧道 ${value.tunnels}`
}
</script>

<template>
  <div>
    <section class="overflow-hidden rounded-box border border-base-300 bg-base-100">
      <header class="flex items-center gap-2 border-b border-base-300 bg-base-200 px-5 py-3.5">
        <Database class="size-4 text-base-content/55" />
        <h2 class="text-[15px] font-semibold tracking-tight">数据管理</h2>
      </header>

      <div class="flex flex-wrap items-center justify-between gap-4 px-5 py-4">
        <div class="min-w-0">
          <p class="text-[13px] font-medium">导出备份</p>
          <p class="mt-0.5 text-[11px] text-base-content/50">
            将全部配置与服务商凭据导出为 JSON 文件
          </p>
        </div>
        <button type="button" class="btn btn-outline btn-sm w-28 shrink-0" @click="openExport">
          <Download class="size-4" />
          导出备份
        </button>
      </div>

      <div class="flex flex-wrap items-center justify-between gap-4 border-t border-base-300 px-5 py-4">
        <div class="min-w-0">
          <p class="text-[13px] font-medium">导入备份</p>
          <p class="mt-0.5 text-[11px] text-base-content/50">
            从备份文件恢复配置,支持合并或覆盖现有数据
          </p>
        </div>
        <button type="button" class="btn btn-outline btn-sm w-28 shrink-0" @click="openImport">
          <Upload class="size-4" />
          导入备份
        </button>
      </div>
    </section>

    <ConfirmDialog
      id="starm-export-confirm"
      :open="exportDialog"
      title="确认导出备份"
      subtitle="确认后将立即生成并下载 JSON 备份文件"
      eyebrow="数据管理"
      @close="closeExport"
    >
      <div role="alert" class="alert alert-warning alert-soft py-3 text-xs">
        <ShieldAlert class="size-4 shrink-0" />
        <span>
          备份文件包含服务商凭据与证书私钥，请按敏感文件保管；不包含管理员账号、访问策略与 ACME
          账户密钥。
        </span>
      </div>

      <template #footer>
        <button
          type="button"
          class="btn btn-ghost btn-sm"
          :disabled="exporting"
          @click="closeExport"
        >
          取消
        </button>
        <button
          type="button"
          class="btn btn-neutral btn-sm"
          :disabled="exporting"
          @click="exportBackup"
        >
          <LoaderCircle v-if="exporting" class="size-4 animate-spin" />
          <Download v-else class="size-4" />
          {{ exporting ? '导出中…' : '确认导出' }}
        </button>
      </template>
    </ConfirmDialog>

    <DrawerShell
      id="starm-import-drawer"
      :open="importDrawer"
      title="导入数据"
      subtitle="从 StarM-Edge 备份文件恢复配置"
      eyebrow="数据管理"
      panel-class="max-w-xl"
      @close="closeImport"
    >
      <form id="starm-import-form" class="space-y-5" @submit.prevent="runImport">
        <label class="block">
          <span class="field-label">备份文件</span>
          <input
            ref="fileInput"
            type="file"
            accept="application/json,.json"
            class="file-input w-full"
            @change="onFileChange"
          />
          <span class="hint">
            支持 StarM-Edge 导出的 .json 文件，最大 {{ formatBytes(MAX_BACKUP_BYTES) }}。
          </span>
        </label>

        <div v-if="fileName" class="rounded-box border border-base-300 px-4 py-3">
          <p class="mono truncate text-[12px]">{{ fileName }}</p>
          <p class="mt-0.5 text-[11px] text-base-content/50">{{ formatBytes(fileSize) }}</p>
        </div>

        <div v-if="parseError" role="alert" class="alert alert-error alert-soft py-2.5 text-xs">
          <TriangleAlert class="size-4 shrink-0" />
          <span>{{ parseError }}</span>
        </div>

        <template v-if="parsed && counts">
          <div class="overflow-hidden rounded-box border border-base-300">
            <div class="border-b border-base-300 px-4 py-3">
              <p class="text-[12px] font-medium">备份内容</p>
              <p class="mt-0.5 text-[11px] text-base-content/50">{{ backupMeta }}</p>
            </div>
            <dl class="grid grid-cols-2 gap-px bg-base-300 sm:grid-cols-3">
              <div v-for="item in countItems" :key="item.key" class="bg-base-100 px-4 py-3">
                <dt class="text-[11px] text-base-content/50">{{ item.label }}</dt>
                <dd class="mono mt-1 text-lg">{{ item.value }}</dd>
              </div>
            </dl>
          </div>

          <fieldset class="fieldset">
            <legend class="fieldset-legend">导入方式</legend>

            <label
              class="flex cursor-pointer items-start gap-3 rounded-box border border-base-300 p-3 transition-colors"
              :class="mode === 'merge' ? 'border-primary ring-1 ring-primary' : 'hover:border-base-content/25'"
            >
              <input
                v-model="mode"
                type="radio"
                name="starm-import-mode"
                value="merge"
                class="radio radio-primary radio-sm mt-0.5"
              />
              <span class="min-w-0">
                <span class="block text-[13px] font-medium">合并</span>
                <span class="mt-0.5 block text-[11px] leading-relaxed text-base-content/50">
                  按名称、域名等匹配并更新；备份中没有的现有配置保持不变。
                </span>
              </span>
            </label>

            <label
              class="mt-2 flex cursor-pointer items-start gap-3 rounded-box border border-base-300 p-3 transition-colors"
              :class="mode === 'replace' ? 'border-error ring-1 ring-error' : 'hover:border-base-content/25'"
            >
              <input
                v-model="mode"
                type="radio"
                name="starm-import-mode"
                value="replace"
                class="radio radio-error radio-sm mt-0.5"
              />
              <span class="min-w-0">
                <span class="block text-[13px] font-medium">覆盖</span>
                <span class="mt-0.5 block text-[11px] leading-relaxed text-base-content/50">
                  先清空当前全部业务数据，再按备份恢复。此操作不可撤销。
                </span>
              </span>
            </label>
          </fieldset>

          <div v-if="mode === 'replace'" class="space-y-3">
            <div role="alert" class="alert alert-error alert-soft py-2.5 text-xs">
              <TriangleAlert class="size-4 shrink-0" />
              <span>覆盖会删除当前全部服务商、站点、端口转发、证书、DDNS 与隧道，并替换证书文件。</span>
            </div>
            <label class="flex cursor-pointer items-center gap-2.5 text-[12px]">
              <input v-model="replaceConfirmed" type="checkbox" class="checkbox checkbox-error checkbox-sm" />
              <span>我确认已了解风险，并希望覆盖现有数据</span>
            </label>
          </div>

          <div role="alert" class="alert alert-warning alert-soft py-2.5 text-xs">
            <TriangleAlert class="size-4 shrink-0" />
            <span>备份包含服务商凭据与证书私钥，不包含管理员账号、访问策略与 ACME 账户密钥。导入后配置立即生效，启用中的 DDNS 与隧道会按原状态开始运行。</span>
          </div>
        </template>
      </form>

      <template #footer>
        <button type="button" class="btn btn-ghost btn-sm" :disabled="importing" @click="closeImport">
          取消
        </button>
        <button
          type="submit"
          form="starm-import-form"
          class="btn btn-neutral btn-sm"
          :disabled="!canImport || importing"
        >
          <LoaderCircle v-if="importing" class="size-4 animate-spin" />
          {{ importing ? '导入中…' : '开始导入' }}
        </button>
      </template>
    </DrawerShell>
  </div>
</template>
