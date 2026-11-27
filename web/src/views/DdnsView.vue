<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { storeToRefs } from 'pinia'
import { RouterLink } from 'vue-router'
import {
  CircleAlert,
  LoaderCircle,
  Pencil,
  Plus,
  RefreshCw,
  Trash2,
} from 'lucide-vue-next'
import DrawerShell from '../components/DrawerShell.vue'
import PageHeader from '../components/PageHeader.vue'
import ResourceActions from '../components/ResourceActions.vue'
import ResourceField from '../components/ResourceField.vue'
import ResourceList from '../components/ResourceList.vue'
import ResourceRow from '../components/ResourceRow.vue'
import StateBlock from '../components/StateBlock.vue'
import { useDdnsStore } from '../stores/ddns'
import { useProviderStore } from '../stores/providers'
import { useSystemStore } from '../stores/system'
import { useToastStore } from '../stores/toast'
import { formatRelative, isZeroTime } from '../lib/format'
import { dnsVendorLabel } from '../lib/dnsVendors'
import type { DdnsTask, IpSource, IpVersion } from '../api/types'

const ddns = useDdnsStore()
const providers = useProviderStore()
const system = useSystemStore()
const toast = useToastStore()

const { items, loading, error, loaded } = storeToRefs(ddns)

const drawerOpen = ref(false)
const editingId = ref<number | null>(null)
const saving = ref(false)
const removing = ref(false)
const syncingId = ref<number | null>(null)
const confirmRemove = ref(false)

const form = reactive({
  name: '',
  provider_id: 0,
  domain: '',
  ip_version: 'ipv4' as IpVersion,
  ip_source: 'api' as IpSource,
  source_val: 'https://api.ipify.org',
  enabled: true,
})

const ipVersions = [
  { value: 'ipv4', label: 'IPv4' },
  { value: 'ipv6', label: 'IPv6' },
] as const

const listColumns = [
  { label: '任务' },
  { label: '当前 IP' },
  { label: 'DNS 账户' },
  { label: '状态' },
  { label: '上次同步' },
  { label: '开关', align: 'center' as const },
  { label: '操作', align: 'center' as const },
]

const sourceHint = computed(() =>
  form.ip_source === 'api'
    ? '用于查询当前出口 IP 的 HTTP 地址'
    : '本机网络接口名称，例如 en0 或 eth0',
)

const visible = computed(() => items.value)

const stats = computed(() => ({
  total: items.value.length,
  enabled: items.value.filter((item) => item.enabled).length,
}))

function statusInfo(task: DdnsTask): { class: string; label: string } {
  const status = (task.last_status ?? '').toLowerCase()
  if (!status || isZeroTime(task.last_sync_at)) {
    return { class: 'status-neutral', label: '待同步' }
  }
  if (status.includes('ok') || status.includes('success') || status.includes('同步成功')) {
    return { class: 'status-success', label: '同步成功' }
  }
  if (status.includes('error') || status.includes('fail')) {
    return { class: 'status-error', label: '同步失败' }
  }
  return { class: 'status-info', label: task.last_status }
}

function resetForm(): void {
  form.name = ''
  form.provider_id = providers.items[0]?.id ?? 0
  form.domain = ''
  form.ip_version = 'ipv4'
  form.ip_source = 'api'
  form.source_val = 'https://api.ipify.org'
  form.enabled = true
  confirmRemove.value = false
}

function openCreate(): void {
  editingId.value = null
  resetForm()
  drawerOpen.value = true
}

function openEdit(task: DdnsTask): void {
  editingId.value = task.id
  form.name = task.name
  form.provider_id = task.provider_id
  form.domain = task.domain
  form.ip_version = task.ip_version
  form.ip_source = task.ip_source
  form.source_val = task.source_val
  form.enabled = task.enabled
  confirmRemove.value = false
  drawerOpen.value = true
}

function closeDrawer(): void {
  drawerOpen.value = false
  confirmRemove.value = false
}

function validate(): string | null {
  if (!form.name.trim()) return '请填写任务名称'
  if (!form.domain.trim()) return '请填写完整域名'
  if (!/^(\*\.)?[a-z0-9-]+(\.[a-z0-9-]+)+$/i.test(form.domain.trim())) return '域名格式不正确'
  if (!form.provider_id) return '请选择 DNS 服务商'
  if (form.ip_source === 'api') {
    if (!/^https?:\/\/.+/i.test(form.source_val.trim())) return 'IP 查询地址必须以 http:// 或 https:// 开头'
  } else if (!form.source_val.trim()) {
    return '请填写网络接口名称'
  }
  return null
}

async function save(): Promise<void> {
  const problem = validate()
  if (problem) {
    toast.warning('请检查表单', problem)
    return
  }

  saving.value = true
  const payload = {
    name: form.name.trim(),
    provider_id: Number(form.provider_id),
    domain: form.domain.trim(),
    ip_version: form.ip_version,
    ip_source: form.ip_source,
    source_val: form.source_val.trim(),
    enabled: form.enabled,
  }

  try {
    if (editingId.value === null) {
      await ddns.create(payload)
      toast.success('解析任务已创建', payload.domain)
    } else {
      await ddns.update(editingId.value, payload)
      toast.success('解析任务已更新', payload.domain)
    }
    closeDrawer()
    void system.refreshStats()
  } catch (err) {
    toast.error('保存失败', err instanceof Error ? err.message : '未知错误')
  } finally {
    saving.value = false
  }
}

async function toggle(task: DdnsTask): Promise<void> {
  try {
    await ddns.update(task.id, {
      name: task.name,
      provider_id: task.provider_id,
      domain: task.domain,
      ip_version: task.ip_version,
      ip_source: task.ip_source,
      source_val: task.source_val,
      enabled: !task.enabled,
    })
    toast.success(task.enabled ? '任务已停用' : '任务已启用', task.name)
    void system.refreshStats()
  } catch (err) {
    toast.error('状态切换失败', err instanceof Error ? err.message : '未知错误')
  }
}

async function sync(task: DdnsTask): Promise<void> {
  syncingId.value = task.id
  try {
    await ddns.sync(task.id)
    toast.success('已触发同步', task.domain)
    window.setTimeout(() => void ddns.refresh(), 1500)
  } catch (err) {
    toast.error('同步失败', err instanceof Error ? err.message : '未知错误')
  } finally {
    syncingId.value = null
  }
}

async function remove(): Promise<void> {
  if (editingId.value === null) return
  removing.value = true
  try {
    await ddns.remove(editingId.value)
    toast.success('解析任务已删除')
    closeDrawer()
    void system.refreshStats()
  } catch (err) {
    toast.error('删除失败', err instanceof Error ? err.message : '未知错误')
  } finally {
    removing.value = false
  }
}

onMounted(async () => {
  await Promise.all([ddns.refresh(), providers.refresh()])
})
</script>

<template>
  <div>
    <PageHeader title="DDNS" subtitle="出口 IP 变化时自动同步 DNS 记录" />

    <section class="mb-4 flex flex-wrap items-center gap-2.5">
      <p class="text-[11px] text-base-content/50">
        {{ stats.total }} 个任务 · {{ stats.enabled }} 个启用
      </p>

      <button type="button" class="btn btn-neutral btn-sm ml-auto" @click="openCreate">
        <Plus class="size-3.5" />
        新建任务
      </button>
    </section>

    <StateBlock v-if="loading && !loaded" state="loading" title="正在加载解析任务" description="正在读取 DDNS 配置…" />

    <StateBlock v-else-if="error" state="error" title="解析任务加载失败" :description="error">
      <button type="button" class="btn btn-sm" @click="ddns.refresh()">重新加载</button>
    </StateBlock>

    <StateBlock
      v-else-if="!visible.length"
      state="empty"
      title="还没有配置动态解析"
      description="绑定一个域名到当前出口 IP，家庭网络在公网变化时依然可达。"
    >
      <button type="button" class="btn btn-neutral btn-sm" @click="openCreate">
        <Plus class="size-3.5" />
        新建任务
      </button>
    </StateBlock>

    <ResourceList
      v-else
      label="DDNS 任务列表"
      :columns="listColumns"
      grid="minmax(0,0.95fr) minmax(0,1.3fr) minmax(0,0.8fr) 5.5rem 7rem 4.5rem 8rem"
    >
      <ResourceRow v-for="task in visible" :key="task.id">
        <div class="min-w-0">
          <div class="flex items-center gap-2">
            <p class="min-w-0 truncate text-[13.5px] font-semibold tracking-tight" :title="task.name">{{ task.name }}</p>
            <span class="shrink-0 text-[10.5px] text-base-content/45">
              {{ task.ip_version === 'ipv4' ? 'IPv4' : 'IPv6' }}
            </span>
          </div>
          <p class="mono mt-1 truncate text-[11px] text-base-content/55" :title="task.domain">
            {{ task.domain }}
          </p>
        </div>

        <ResourceActions>
          <template #switch>
            <input
              type="checkbox"
              class="toggle toggle-success toggle-sm shrink-0"
              :checked="task.enabled"
              :aria-label="`切换 ${task.name} 的启用状态`"
              @change="toggle(task)"
            />
          </template>
          <button
            type="button"
            class="btn btn-ghost btn-xs gap-1 text-primary"
            :disabled="syncingId === task.id"
            :aria-label="`立即同步 ${task.domain}`"
            title="立即同步"
            @click="sync(task)"
          >
            <RefreshCw class="size-3.5" :class="syncingId === task.id ? 'animate-spin' : ''" />
            <span class="hidden xl:inline">同步</span>
          </button>
          <button
            type="button"
            class="btn btn-ghost btn-xs gap-1"
            :aria-label="`编辑 ${task.name}`"
            @click="openEdit(task)"
          >
            <Pencil class="size-3.5" />
            <span class="hidden xl:inline">编辑</span>
          </button>
        </ResourceActions>

        <ResourceField label="当前 IP">
          <p
            class="mono truncate text-[12.5px] font-semibold tracking-tight"
            :title="task.last_ip"
          >
            {{ task.last_ip || '未知' }}
          </p>
        </ResourceField>

        <ResourceField label="DNS 账户">
          <p class="truncate text-[11px] text-base-content/65">
            {{ providers.nameOf(task.provider_id) }}
          </p>
          <p class="mono mt-0.5 truncate text-[10.5px] text-base-content/45">
            来源：{{ task.ip_source === 'api' ? '外部接口' : task.source_val }}
          </p>
        </ResourceField>

        <ResourceField label="状态">
          <span class="inline-flex items-center gap-1.5 text-[11px] text-base-content/55">
            <span class="status status-xs" :class="statusInfo(task).class" aria-hidden="true"></span>
            {{ statusInfo(task).label }}
          </span>
        </ResourceField>

        <ResourceField label="上次同步">
          <p class="text-[11px] text-base-content/55">{{ formatRelative(task.last_sync_at) }}</p>
        </ResourceField>
      </ResourceRow>
    </ResourceList>

    <DrawerShell
      :open="drawerOpen"
      :title="
        confirmRemove ? '确认删除该任务？' : editingId === null ? '新建解析任务' : '编辑解析任务'
      "
      :subtitle="confirmRemove ? '' : form.domain"
      :eyebrow="confirmRemove ? '危险操作' : '动态解析'"
      id="starm-ddns-drawer"
      @close="closeDrawer"
    >
      <div v-if="confirmRemove" class="space-y-4">
        <div class="alert alert-warning alert-soft py-3 text-xs">
          <CircleAlert class="size-4 shrink-0" />
          <span>删除后该任务不再自动更新解析记录，DNS 记录会停留在最后一次同步的值。</span>
        </div>
        <p class="text-sm leading-relaxed text-base-content/70">
          确认永久删除任务
          <span class="font-semibold text-base-content">{{ form.name }}</span>？
        </p>
      </div>

      <div v-else class="space-y-6">
        <label class="block">
          <span class="field-label">任务名称</span>
          <input
            v-model="form.name"
            type="text"
            class="input input-bordered w-full"
            placeholder="例如 家庭入口"
          />
        </label>

        <label class="block">
          <span class="field-label">完整域名</span>
          <input
            v-model="form.domain"
            type="text"
            class="input input-bordered mono w-full"
            placeholder="ddns.example.com"
          />
        </label>

        <div>
          <label class="block">
            <span class="field-label">DNS 服务商</span>
            <select v-model.number="form.provider_id" class="select select-bordered w-full">
              <option :value="0">请选择 DNS 账户</option>
              <option v-for="provider in providers.items" :key="provider.id" :value="provider.id">
                {{ provider.name }}（{{ dnsVendorLabel(provider.vendor) }}）
              </option>
            </select>
            <span class="hint">需要先在「DNS账户」中创建并选择对应的账户</span>
          </label>
          <RouterLink
            to="/dns-accounts?new=1"
            class="link link-hover mt-1 inline-flex text-[11px] text-primary"
          >
            前往添加或管理 DNS 账户
          </RouterLink>
        </div>

        <div>
          <p class="field-label">IP 版本</p>
          <div class="join segmented">
            <button
              v-for="option in ipVersions"
              :key="option.value"
              type="button"
              class="btn join-item btn-sm flex-1"
              :class="form.ip_version === option.value ? 'btn-neutral' : 'btn-ghost'"
              @click="form.ip_version = option.value"
            >
              {{ option.label }}
            </button>
          </div>
        </div>

        <fieldset>
          <legend class="field-label">IP 来源</legend>
          <div class="space-y-2">
            <label
              class="flex cursor-pointer items-center gap-3 rounded-field border px-3.5 py-2.5 transition-colors"
              :class="
                form.ip_source === 'api'
                  ? 'border-primary bg-primary/5'
                  : 'border-base-300 hover:border-base-content/25'
              "
            >
              <input
                v-model="form.ip_source"
                type="radio"
                name="ip-source"
                value="api"
                class="radio radio-primary radio-sm"
              />
              <span class="min-w-0">
                <span class="block text-[13px] font-medium">外部接口查询</span>
                <span class="mt-0.5 block text-[10.5px] text-base-content/55">
                  请求 HTTP 接口获取公网 IP
                </span>
              </span>
            </label>
            <label
              class="flex cursor-pointer items-center gap-3 rounded-field border px-3.5 py-2.5 transition-colors"
              :class="
                form.ip_source === 'interface'
                  ? 'border-primary bg-primary/5'
                  : 'border-base-300 hover:border-base-content/25'
              "
            >
              <input
                v-model="form.ip_source"
                type="radio"
                name="ip-source"
                value="interface"
                class="radio radio-primary radio-sm"
              />
              <span class="min-w-0">
                <span class="block text-[13px] font-medium">本机网络接口</span>
                <span class="mt-0.5 block text-[10.5px] text-base-content/55">
                  直接读取指定网卡的地址
                </span>
              </span>
            </label>
          </div>
        </fieldset>

        <label class="block">
          <span class="field-label">
            {{ form.ip_source === 'api' ? 'IP 查询地址' : '网络接口名称' }}
          </span>
          <input
            v-model="form.source_val"
            type="text"
            class="input input-bordered mono w-full"
            :placeholder="form.ip_source === 'api' ? 'https://api.ipify.org' : 'en0'"
          />
          <span class="hint">{{ sourceHint }}</span>
        </label>

        <label
          class="flex items-center justify-between gap-4 rounded-field border border-base-300 px-3.5 py-2.5"
        >
          <span class="min-w-0">
            <span class="block text-[13px] font-medium">启用自动同步</span>
            <span class="mt-0.5 block text-[10.5px] text-base-content/55">
              定时检测 IP 变化并更新 DNS 记录
            </span>
          </span>
          <input v-model="form.enabled" type="checkbox" class="toggle toggle-success toggle-sm shrink-0" />
        </label>
      </div>

      <template #footer>
        <template v-if="confirmRemove">
          <button type="button" class="btn btn-ghost btn-sm" @click="confirmRemove = false">
            返回编辑
          </button>
          <button type="button" class="btn btn-error btn-sm" :disabled="removing" @click="remove">
            <LoaderCircle v-if="removing" class="size-4 animate-spin" />
            确认删除
          </button>
        </template>
        <template v-else>
          <button
            v-if="editingId !== null"
            type="button"
            class="btn btn-ghost btn-sm mr-auto gap-1.5 text-error"
            @click="confirmRemove = true"
          >
            <Trash2 class="size-3.5" />
            删除
          </button>
          <button type="button" class="btn btn-ghost btn-sm" @click="closeDrawer">取消</button>
          <button type="button" class="btn btn-neutral btn-sm" :disabled="saving" @click="save">
            <LoaderCircle v-if="saving" class="size-4 animate-spin" />
            {{ saving ? '保存中…' : '保存' }}
          </button>
        </template>
      </template>
    </DrawerShell>
  </div>
</template>
