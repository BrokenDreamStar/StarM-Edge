<script setup lang="ts">
import { computed, onMounted, onUnmounted, reactive, ref, shallowRef, watch } from 'vue'
import { storeToRefs } from 'pinia'
import { useRoute } from 'vue-router'
import {
  CircleAlert,
  Cloud,
  LoaderCircle,
  Network,
  Pencil,
  Plus,
  Search,
  Trash2,
  X,
} from 'lucide-vue-next'
import DrawerShell from '../components/DrawerShell.vue'
import PageHeader from '../components/PageHeader.vue'
import ResourceActions from '../components/ResourceActions.vue'
import ResourceField from '../components/ResourceField.vue'
import ResourceList from '../components/ResourceList.vue'
import ResourceRow from '../components/ResourceRow.vue'
import StateBlock from '../components/StateBlock.vue'
import { useProviderStore } from '../stores/providers'
import { useSystemStore } from '../stores/system'
import { useToastStore } from '../stores/toast'
import { useTunnelStore } from '../stores/tunnels'
import { formatRelative } from '../lib/format'
import type { Tunnel, TunnelType } from '../api/types'

interface FrpRow {
  uid: number
  name: string
  type: 'tcp' | 'udp' | 'http' | 'https' | 'stcp'
  localIP: string
  localPort: string
  remotePort: string
  domains: string
  subdomain: string
  hostHeaderRewrite: string
  secretKey: string
}

interface CfRow {
  uid: number
  hostname: string
  service: string
}

let nextRowUid = 1

const route = useRoute()
const tunnels = useTunnelStore()
const providers = useProviderStore()
const system = useSystemStore()
const toast = useToastStore()

const { items, loading, error, loaded } = storeToRefs(tunnels)

const mode = computed<TunnelType | null>(() => {
  const value = route.meta.tunnelType
  return value === 'frp' || value === 'cf_tunnel' ? value : null
})

const modeLabel = computed(() => {
  if (mode.value === 'cf_tunnel') return 'Cloudflare Tunnel'
  if (mode.value === 'frp') return 'frp'
  return '隧道'
})

const pageTitle = computed(() => (route.meta.title as string) ?? '隧道')
const pageSubtitle = computed(() => (route.meta.subtitle as string) ?? '')

const drawerTitle = computed(() => {
  if (confirmRemove.value) return '确认删除该隧道？'
  const action = editingId.value === null ? '新建' : '编辑'
  return `${action}${mode.value ? ' ' : ''}${modeLabel.value}`
})

const keyword = shallowRef('')
const filter = shallowRef<'all' | 'on' | 'off'>('all')

const filters = [
  { value: 'all', label: '全部' },
  { value: 'on', label: '已启用' },
  { value: 'off', label: '已停用' },
] as const

const listColumns = [
  { label: '隧道' },
  { label: '服务端' },
  { label: '状态' },
  { label: '更新' },
  { label: '开关', align: 'center' as const },
  { label: '操作', align: 'center' as const },
]

const drawerOpen = shallowRef(false)
const editingId = shallowRef<number | null>(null)
const saving = shallowRef(false)
const removing = shallowRef(false)
const confirmRemove = shallowRef(false)

const form = reactive({
  name: '',
  tunnel_type: 'frp' as TunnelType,
  enabled: true,
  server_addr: '',
  server_port: 7000,
  auth_token: '',
  user: '',
  provider_id: 0,
  account_id: '',
  tunnel_id: '',
  tunnel_token: '',
})

const frpRows = ref<FrpRow[]>([])
const cfRows = ref<CfRow[]>([])

const frpTypes = [
  { value: 'tcp', label: 'TCP', needsRemote: true },
  { value: 'udp', label: 'UDP', needsRemote: true },
  { value: 'http', label: 'HTTP', needsRemote: false },
  { value: 'https', label: 'HTTPS', needsRemote: false },
  { value: 'stcp', label: 'STCP', needsRemote: false },
] as const

const scopedItems = computed(() =>
  mode.value ? items.value.filter((item) => item.tunnel_type === mode.value) : items.value,
)

const visible = computed(() => {
  const term = keyword.value.trim().toLowerCase()
  return scopedItems.value.filter((item) => {
    if (filter.value === 'on' && !item.enabled) return false
    if (filter.value === 'off' && item.enabled) return false
    if (!term) return true
    return (
      item.name.toLowerCase().includes(term) ||
      serverSummary(item).toLowerCase().includes(term) ||
      proxySummary(item).some((line) => line.toLowerCase().includes(term))
    )
  })
})

const stats = computed(() => ({
  total: scopedItems.value.length,
  enabled: scopedItems.value.filter((item) => item.enabled).length,
}))

const cloudflareProviders = computed(() =>
  providers.items.filter((item) => item.vendor === 'cloudflare'),
)

function statusTone(status: string): string {
  const value = (status ?? '').toLowerCase()
  if (value.startsWith('error')) return 'status-error'
  if (value === 'running') return 'status-success'
  if (value === 'starting') return 'status-info'
  return 'status-neutral'
}

function statusLabel(status: string): string {
  const value = (status ?? '').toLowerCase()
  if (value.startsWith('error')) return '错误'
  if (value === 'running') return '运行中'
  if (value === 'starting') return '启动中'
  if (value === 'stopped') return '已停止'
  return status || '未知'
}

function hasError(status: string): boolean {
  return (status ?? '').toLowerCase().startsWith('error')
}

function isFrp(type: TunnelType): boolean {
  return type === 'frp'
}

function serverSummary(tunnel: Tunnel): string {
  const cfg = tunnel.server_cfg as Record<string, unknown>
  if (tunnel.tunnel_type === 'frp') {
    const addr = String(cfg.server_addr ?? '')
    const port = Number(cfg.server_port ?? 7000)
    return `${addr}:${port}`
  }
  return String(cfg.tunnel_id ?? '')
}

function proxyRows(tunnel: Tunnel): Array<Record<string, unknown>> {
  return Array.isArray(tunnel.proxies_cfg)
    ? (tunnel.proxies_cfg as Array<Record<string, unknown>>)
    : []
}

function formatFrpTarget(rawIP: unknown, rawPort: unknown): string {
  const ip = String(rawIP ?? '').trim() || '127.0.0.1'
  const port = String(rawPort ?? '')
  return ip.includes(':') ? `[${ip}]:${port}` : `${ip}:${port}`
}

function proxySummary(tunnel: Tunnel): string[] {
  return proxyRows(tunnel).map((row) => {
    if (tunnel.tunnel_type === 'frp') {
      const kind = String(row.type ?? '').toUpperCase()
      const target = formatFrpTarget(row.localIP, row.localPort)
      if ((row.type === 'tcp' || row.type === 'udp') && row.remotePort) {
        return `${row.name} · ${kind} :${row.remotePort} → ${target}`
      }
      const customDomain =
        Array.isArray(row.customDomains) && row.customDomains.length
          ? String(row.customDomains[0])
          : ''
      const sub = String(row.subdomain ?? row.subDomain ?? '').trim()
      const domainLabel = customDomain || (sub ? `${sub}.*` : '')
      return `${row.name} · ${kind} ${target}${domainLabel ? ` @ ${domainLabel}` : ''}`
    }
    return `${row.hostname} → ${row.service}`
  })
}

function resetForm(): void {
  form.name = ''
  form.tunnel_type = mode.value ?? 'frp'
  form.enabled = true
  form.server_addr = ''
  form.server_port = 7000
  form.auth_token = ''
  form.user = ''
  form.provider_id = 0
  form.account_id = ''
  form.tunnel_id = ''
  form.tunnel_token = ''
  frpRows.value = [emptyFrpRow()]
  cfRows.value = [emptyCfRow()]
  confirmRemove.value = false
}

function emptyFrpRow(): FrpRow {
  return {
    uid: nextRowUid++,
    name: '',
    type: 'tcp',
    localIP: '',
    localPort: '',
    remotePort: '',
    domains: '',
    subdomain: '',
    hostHeaderRewrite: '',
    secretKey: '',
  }
}

function parsePort(value: string): number | null {
  const trimmed = String(value ?? '').trim()
  if (!trimmed) return null
  const port = Number(trimmed)
  return Number.isInteger(port) && port >= 1 && port <= 65535 ? port : null
}

function parseDomains(raw: string): string[] {
  return raw
    .split(',')
    .map((item) => item.trim())
    .filter(Boolean)
}

function isFrpRowTouched(row: FrpRow): boolean {
  return Boolean(
    row.name.trim() ||
      row.localIP.trim() ||
      String(row.localPort ?? '').trim() ||
      String(row.remotePort ?? '').trim() ||
      row.domains.trim() ||
      row.subdomain.trim() ||
      row.hostHeaderRewrite.trim() ||
      row.secretKey.trim(),
  )
}

function normalizeFrpTarget(row: FrpRow): void {
  let raw = row.localIP.trim()
  if (!raw) {
    row.localIP = ''
    return
  }
  if (/^https?:\/\/[^/?#]+\/?$/i.test(raw)) {
    raw = raw.replace(/^https?:\/\//i, '').replace(/\/+$/, '')
  }
  const ipv6WithPort = raw.match(/^\[([^\]]+)\]:(\d{1,5})$/)
  if (ipv6WithPort) {
    const [, host, port] = ipv6WithPort
    if (host && port && parsePort(port) !== null) {
      row.localIP = host
      row.localPort = port
      return
    }
  }
  const ipv6Only = raw.match(/^\[([^\]]+)\]$/)
  if (ipv6Only?.[1]) {
    row.localIP = ipv6Only[1]
    return
  }
  const firstColon = raw.indexOf(':')
  if (firstColon > 0 && firstColon === raw.lastIndexOf(':')) {
    const host = raw.slice(0, firstColon).trim()
    const port = raw.slice(firstColon + 1).trim()
    if (host && parsePort(port) !== null) {
      row.localIP = host
      row.localPort = port
      return
    }
  }
  row.localIP = raw
}

function frpRuleError(): string | null {
  const seen = new Set<string>()
  for (const [index, row] of frpRows.value.entries()) {
    normalizeFrpTarget(row)
    if (!isFrpRowTouched(row)) continue
    const name = row.name.trim()
    if (!name) {
      return `请填写规则 ${index + 1} 的规则名称`
    }
    if (seen.has(name)) {
      return `代理规则名称「${name}」不能重复`
    }
    seen.add(name)

    const ip = row.localIP.trim()
    if (ip) {
      if (ip.includes('://') || /[\s/?#@]/.test(ip)) {
        return `规则「${name}」的目标地址只需填写内网 IP 或主机名（不含协议与路径）`
      }
      const firstColon = ip.indexOf(':')
      if (firstColon >= 0 && firstColon === ip.lastIndexOf(':')) {
        return `规则「${name}」的目标地址不能包含端口，请将端口填在目标端口中`
      }
    }

    if (parsePort(row.localPort) === null) {
      return `规则「${name}」的目标端口必须在 1 到 65535 之间`
    }
    if ((row.type === 'tcp' || row.type === 'udp') && parsePort(row.remotePort) === null) {
      return `规则「${name}」的远程端口必须在 1 到 65535 之间`
    }
    if (row.type === 'http' || row.type === 'https') {
      const domains = parseDomains(row.domains)
      const sub = row.subdomain.trim()
      if (!domains.length && !sub) {
        return `规则「${name}」需要填写绑定域名或子域名`
      }
      if (sub && /[.*\s/]/.test(sub)) {
        return `规则「${name}」的子域名只需填写前缀（不能包含 . 或 *）`
      }
      if (row.type === 'http') {
        const rewrite = row.hostHeaderRewrite.trim()
        if (rewrite && (rewrite.includes('://') || /[\s/]/.test(rewrite))) {
          return `规则「${name}」的 Host 请求头改写只需填写主机名或 IP`
        }
      }
    }
  }
  return null
}

function emptyCfRow(): CfRow {
  return { uid: nextRowUid++, hostname: '', service: '' }
}

function openCreate(): void {
  editingId.value = null
  resetForm()
  drawerOpen.value = true
}

function openEdit(tunnel: Tunnel): void {
  editingId.value = tunnel.id
  const cfg = tunnel.server_cfg as Record<string, unknown>
  form.name = tunnel.name
  form.tunnel_type = tunnel.tunnel_type
  form.enabled = tunnel.enabled
  form.server_addr = String(cfg.server_addr ?? '')
  form.server_port = Number(cfg.server_port ?? 7000)
  form.auth_token = String(cfg.auth_token ?? '')
  form.user = String(cfg.user ?? '')
  form.provider_id = Number(cfg.provider_id ?? 0)
  form.account_id = String(cfg.account_id ?? '')
  form.tunnel_id = String(cfg.tunnel_id ?? '')
  form.tunnel_token = String(cfg.tunnel_token ?? '')

  frpRows.value = []
  cfRows.value = []
  for (const row of proxyRows(tunnel)) {
    if (tunnel.tunnel_type === 'frp') {
      frpRows.value.push({
        uid: nextRowUid++,
        name: String(row.name ?? ''),
        type: (row.type as FrpRow['type']) ?? 'tcp',
        localIP: String(row.localIP ?? ''),
        localPort: Number(row.localPort) > 0 ? String(row.localPort) : '',
        remotePort: Number(row.remotePort) > 0 ? String(row.remotePort) : '',
        domains: Array.isArray(row.customDomains) ? row.customDomains.join(', ') : '',
        subdomain: String(row.subdomain ?? row.subDomain ?? ''),
        hostHeaderRewrite: String(row.hostHeaderRewrite ?? ''),
        secretKey: String(row.secretKey ?? ''),
      })
    } else {
      cfRows.value.push({
        uid: nextRowUid++,
        hostname: String(row.hostname ?? ''),
        service: String(row.service ?? ''),
      })
    }
  }
  if (!frpRows.value.length) frpRows.value = [emptyFrpRow()]
  if (!cfRows.value.length) cfRows.value = [emptyCfRow()]

  confirmRemove.value = false
  drawerOpen.value = true
}

function closeDrawer(): void {
  drawerOpen.value = false
  confirmRemove.value = false
}

function addFrpRow(): void {
  frpRows.value = [...frpRows.value, emptyFrpRow()]
}

function removeFrpRow(index: number): void {
  frpRows.value = frpRows.value.filter((_, position) => position !== index)
}

function addCfRow(): void {
  cfRows.value = [...cfRows.value, emptyCfRow()]
}

function removeCfRow(index: number): void {
  cfRows.value = cfRows.value.filter((_, position) => position !== index)
}

function buildPayload(): {
  server_cfg: Record<string, unknown>
  proxies_cfg: Array<Record<string, unknown>>
} | null {
  if (isFrp(form.tunnel_type)) {
    if (!form.server_addr.trim()) return null
    const proxies = frpRows.value
      .filter((row) => row.name.trim())
      .map((row) => {
        const payload: Record<string, unknown> = {
          name: row.name.trim(),
          type: row.type,
          localPort: Number(row.localPort),
        }
        const localIP = row.localIP.trim()
        if (localIP) {
          payload.localIP = localIP
        }
        if (row.type === 'tcp' || row.type === 'udp') {
          payload.remotePort = Number(row.remotePort)
        }
        if (row.type === 'http' || row.type === 'https') {
          const domains = parseDomains(row.domains)
          if (domains.length) payload.customDomains = domains
          const sub = row.subdomain.trim()
          if (sub) payload.subdomain = sub
          if (row.type === 'http' && row.hostHeaderRewrite.trim()) {
            payload.hostHeaderRewrite = row.hostHeaderRewrite.trim()
          }
        }
        if (row.type === 'stcp' && row.secretKey.trim()) {
          payload.secretKey = row.secretKey.trim()
        }
        return payload
      })
    return {
      server_cfg: {
        server_addr: form.server_addr.trim(),
        server_port: Number(form.server_port) || 7000,
        auth_token: form.auth_token.trim(),
        user: form.user.trim(),
      },
      proxies_cfg: proxies,
    }
  }

  if (!form.account_id.trim() || !form.tunnel_id.trim() || !form.provider_id) return null
  const proxies = cfRows.value
    .filter((row) => row.hostname.trim() && row.service.trim())
    .map((row) => ({ hostname: row.hostname.trim(), service: row.service.trim() }))
  return {
    server_cfg: {
      provider_id: Number(form.provider_id),
      account_id: form.account_id.trim(),
      tunnel_id: form.tunnel_id.trim(),
      tunnel_token: form.tunnel_token.trim(),
    },
    proxies_cfg: proxies,
  }
}

async function save(): Promise<void> {
  if (!form.name.trim()) {
    toast.warning('请检查表单', '请填写隧道名称')
    return
  }
  if (isFrp(form.tunnel_type)) {
    const issue = frpRuleError()
    if (issue) {
      toast.warning('请检查表单', issue)
      return
    }
  }
  const built = buildPayload()
  if (!built) {
    toast.warning(
      '请检查表单',
      isFrp(form.tunnel_type) ? '请填写 FRP 服务端地址' : '请填写 Cloudflare 账户、隧道 ID 与服务商',
    )
    return
  }

  saving.value = true
  const payload = {
    name: form.name.trim(),
    tunnel_type: form.tunnel_type,
    enabled: form.enabled,
    server_cfg: built.server_cfg,
    proxies_cfg: built.proxies_cfg,
  }

  try {
    if (editingId.value === null) {
      await tunnels.create(payload)
      toast.success('隧道已创建', payload.name)
    } else {
      await tunnels.update(editingId.value, payload)
      toast.success('隧道已更新', payload.name)
    }
    closeDrawer()
    void system.refreshStats()
  } catch (err) {
    toast.error('保存失败', err instanceof Error ? err.message : '未知错误')
  } finally {
    saving.value = false
  }
}

async function toggle(tunnel: Tunnel): Promise<void> {
  try {
    await tunnels.toggle(tunnel.id)
    toast.success(tunnel.enabled ? '隧道已停止' : '隧道已启动', tunnel.name)
    void system.refreshStats()
  } catch (err) {
    toast.error('状态切换失败', err instanceof Error ? err.message : '未知错误')
  }
}

async function remove(): Promise<void> {
  if (editingId.value === null) return
  removing.value = true
  try {
    await tunnels.remove(editingId.value)
    toast.success('隧道已删除')
    closeDrawer()
    void system.refreshStats()
  } catch (err) {
    toast.error('删除失败', err instanceof Error ? err.message : '未知错误')
  } finally {
    removing.value = false
  }
}

onMounted(async () => {
  tunnels.connectStatus()
  await Promise.all([tunnels.refresh(), providers.refresh()])
})

onUnmounted(() => {
  tunnels.disconnectStatus()
})

watch(
  () => route.fullPath,
  () => {
    keyword.value = ''
    filter.value = 'all'
    closeDrawer()
  },
)
</script>

<template>
  <div>
    <PageHeader :title="pageTitle" :subtitle="pageSubtitle" />

    <section class="mb-4 flex flex-wrap items-center gap-2.5">
      <label class="input input-sm flex w-full items-center gap-2 sm:w-64">
        <Search class="size-3.5 shrink-0 text-base-content/30" />
        <input
          v-model="keyword"
          type="search"
          class="grow bg-transparent outline-none"
          placeholder="搜索隧道、服务端或目标地址"
        />
      </label>

      <div class="join segmented">
        <button
          v-for="item in filters"
          :key="item.value"
          type="button"
          class="btn join-item btn-sm"
          :class="filter === item.value ? 'btn-neutral' : 'btn-ghost'"
          @click="filter = item.value"
        >
          {{ item.label }}
        </button>
      </div>

      <span class="hidden text-[11px] text-base-content/50 sm:inline">
        {{ stats.enabled }} / {{ stats.total }} 条运行
      </span>

      <button type="button" class="btn btn-neutral btn-sm ml-auto" @click="openCreate">
        <Plus class="size-3.5" />
        新建{{ mode ? ` ${modeLabel}` : '隧道' }}
      </button>
    </section>

    <StateBlock v-if="loading && !loaded" state="loading" title="正在加载隧道" description="正在读取隧道实例与运行状态…" />

    <StateBlock v-else-if="error" state="error" title="隧道加载失败" :description="error">
      <button type="button" class="btn btn-sm" @click="tunnels.refresh()">重新加载</button>
    </StateBlock>

    <StateBlock
      v-else-if="!visible.length"
      state="empty"
      :title="scopedItems.length ? '没有匹配的隧道' : mode ? `还没有配置 ${modeLabel}` : '还没有配置隧道'"
      :description="
        scopedItems.length
          ? '换个关键词或筛选条件试试。'
          : isFrp(mode ?? 'frp')
            ? '连接自建 frps 服务端，把本机或局域网内其他主机的应用映射到公网。'
            : '通过 Cloudflare Zero Trust 暴露内网服务，无需开放入站端口。'
      "
    >
      <button v-if="!scopedItems.length" type="button" class="btn btn-neutral btn-sm" @click="openCreate">
        <Plus class="size-3.5" />
        新建{{ mode ? ` ${modeLabel}` : '隧道' }}
      </button>
    </StateBlock>

    <ResourceList
      v-else
      label="隧道列表"
      :columns="listColumns"
      grid="minmax(0,1fr) minmax(0,1.15fr) 7rem 6.5rem 4.5rem 5.5rem"
    >
      <ResourceRow v-for="tunnel in visible" :key="tunnel.id">
        <div class="min-w-0">
          <div class="flex items-center gap-2">
            <component
              :is="tunnel.tunnel_type === 'frp' ? Network : Cloud"
              class="size-3.5 shrink-0 text-base-content/45"
            />
            <p class="min-w-0 truncate text-[13.5px] font-semibold tracking-tight">{{ tunnel.name }}</p>
          </div>
        </div>

        <ResourceActions>
          <template #switch>
            <input
              type="checkbox"
              class="toggle toggle-success toggle-sm shrink-0"
              :checked="tunnel.enabled"
              :aria-label="`切换 ${tunnel.name} 的启用状态`"
              @change="toggle(tunnel)"
            />
          </template>
          <button
            type="button"
            class="btn btn-ghost btn-xs gap-1"
            :aria-label="`编辑 ${tunnel.name}`"
            @click="openEdit(tunnel)"
          >
            <Pencil class="size-3.5" />
            <span class="hidden xl:inline">编辑</span>
          </button>
        </ResourceActions>

        <ResourceField label="服务端">
          <p class="mono truncate text-[11px] text-base-content/65" :title="serverSummary(tunnel)">
            {{ serverSummary(tunnel) || '未配置服务端' }}
          </p>
          <div
            class="mt-1 flex min-w-0 items-center gap-1.5 whitespace-nowrap"
            :title="proxySummary(tunnel).join('\n')"
          >
            <span
              v-if="proxySummary(tunnel).length"
              class="mono min-w-0 truncate rounded-[5px] bg-base-200/50 px-2 py-0.5 text-[10.5px] text-base-content/55"
            >
              {{ proxySummary(tunnel)[0] }}
            </span>
            <span v-if="proxySummary(tunnel).length > 1" class="shrink-0 text-[10.5px] text-base-content/45">
              +{{ proxySummary(tunnel).length - 1 }}
            </span>
            <span v-if="!proxySummary(tunnel).length" class="text-[10.5px] text-base-content/45">
              尚未配置子规则
            </span>
          </div>
        </ResourceField>

        <ResourceField label="状态">
          <span
            class="inline-flex items-center gap-1.5 text-[11px] text-base-content/55"
            :class="hasError(tunnel.status) ? 'cursor-help' : ''"
            :title="hasError(tunnel.status) ? tunnel.status : undefined"
            :aria-label="hasError(tunnel.status) ? `隧道错误：${tunnel.status}` : undefined"
          >
            <span class="status status-xs" :class="statusTone(tunnel.status)" aria-hidden="true"></span>
            {{ statusLabel(tunnel.status) }}
          </span>
        </ResourceField>

        <ResourceField label="更新">
          <span class="text-[11px] text-base-content/55">
            {{ formatRelative(tunnel.updated_at) }}
          </span>
        </ResourceField>
      </ResourceRow>
    </ResourceList>

    <DrawerShell
      :open="drawerOpen"
      :title="drawerTitle"
      :eyebrow="confirmRemove ? '危险操作' : '隧道控制器'"
      panel-class="max-w-xl"
      id="starm-tunnel-drawer"
      @close="closeDrawer"
    >
      <div v-if="confirmRemove" class="space-y-4">
        <div class="alert alert-warning alert-soft py-3 text-xs">
          <CircleAlert class="size-4 shrink-0" />
          <span>删除后隧道会立即断开，通过该隧道暴露的服务将不再可达。</span>
        </div>
        <p class="text-sm leading-relaxed text-base-content/70">
          确认永久删除隧道
          <span class="font-semibold text-base-content">{{ form.name }}</span>？
        </p>
      </div>

      <div v-else class="space-y-6">
        <div v-if="!mode">
          <p class="field-label">隧道类型</p>
          <div class="grid grid-cols-2 gap-3">
            <label
              class="flex cursor-pointer items-start gap-3 rounded-field border p-3 transition-colors"
              :class="
                form.tunnel_type === 'frp'
                  ? 'border-primary bg-primary/5'
                  : 'border-base-300 hover:border-base-content/25'
              "
            >
              <input
                v-model="form.tunnel_type"
                type="radio"
                name="tunnel-type"
                value="frp"
                class="radio radio-primary radio-sm mt-0.5"
              />
              <span class="min-w-0">
                <span class="flex items-center gap-1.5 text-[13px] font-medium">
                  <Network class="size-3.5" />
                  FRP
                </span>
                <span class="mt-1 block text-[10.5px] leading-relaxed text-base-content/55">
                  连接自建 frps 服务端
                </span>
              </span>
            </label>

            <label
              class="flex cursor-pointer items-start gap-3 rounded-field border p-3 transition-colors"
              :class="
                form.tunnel_type === 'cf_tunnel'
                  ? 'border-primary bg-primary/5'
                  : 'border-base-300 hover:border-base-content/25'
              "
            >
              <input
                v-model="form.tunnel_type"
                type="radio"
                name="tunnel-type"
                value="cf_tunnel"
                class="radio radio-primary radio-sm mt-0.5"
              />
              <span class="min-w-0">
                <span class="flex items-center gap-1.5 text-[13px] font-medium">
                  <Cloud class="size-3.5" />
                  Cloudflare
                </span>
                <span class="mt-1 block text-[10.5px] leading-relaxed text-base-content/55">
                  托管于 Cloudflare Zero Trust
                </span>
              </span>
            </label>
          </div>
        </div>

        <div v-else class="flex items-center gap-1.5 text-[11px] text-base-content/55">
          <component :is="form.tunnel_type === 'frp' ? Network : Cloud" class="size-3.5" />
          {{ form.tunnel_type === 'frp' ? 'FRP 客户端' : 'Cloudflare Tunnel' }}
        </div>

        <label class="block">
          <span class="field-label">隧道名称</span>
          <input
            v-model="form.name"
            type="text"
            class="input input-bordered w-full"
            placeholder="例如 家庭出口节点"
          />
        </label>

        <template v-if="isFrp(form.tunnel_type)">
          <fieldset>
            <legend class="field-label">FRP 服务端</legend>
            <div class="space-y-3">
              <label class="block">
                <span class="field-label">服务端地址</span>
                <input
                  v-model="form.server_addr"
                  type="text"
                  class="input input-bordered mono w-full"
                  placeholder="frps.example.com"
                />
              </label>
              <div class="grid grid-cols-2 gap-3">
                <label class="block">
                  <span class="field-label">服务端端口</span>
                  <input
                    v-model.number="form.server_port"
                    type="number"
                    min="1"
                    max="65535"
                    class="input input-bordered mono w-full"
                  />
                </label>
                <label class="block">
                  <span class="field-label">登录用户</span>
                  <input
                    v-model="form.user"
                    type="text"
                    class="input input-bordered w-full"
                    placeholder="可选"
                  />
                </label>
              </div>
              <label class="block">
                <span class="field-label">鉴权 Token</span>
                <input
                  v-model="form.auth_token"
                  type="password"
                  class="input input-bordered w-full"
                  placeholder="与 frps 端一致的 token"
                />
              </label>
            </div>
          </fieldset>

          <fieldset>
            <legend class="field-label">代理规则</legend>
            <p class="mb-2.5 -mt-0.5 text-[11px] leading-relaxed text-base-content/50">
              目标地址留空默认代理本机（127.0.0.1），填写局域网 IP 或主机名（如 192.168.1.50）即可代理内网其他机器上的应用。
            </p>
            <div class="space-y-2.5">
              <div
                v-for="(row, index) in frpRows"
                :key="row.uid"
                class="space-y-2.5 rounded-field border border-base-300 p-3"
              >
                <div class="flex items-center justify-between">
                  <span class="text-[10.5px] font-medium text-base-content/50">规则 {{ index + 1 }}</span>
                  <button
                    type="button"
                    class="btn btn-ghost btn-xs btn-square text-base-content/55 hover:text-error"
                    aria-label="删除该规则"
                    @click="removeFrpRow(index)"
                  >
                    <X class="size-3.5" />
                  </button>
                </div>

                <div class="grid grid-cols-1 gap-2 sm:grid-cols-[minmax(0,1fr)_7.5rem]">
                  <label class="block min-w-0">
                    <span class="mb-1 block text-[11px] text-base-content/55">规则名称</span>
                    <input
                      v-model="row.name"
                      type="text"
                      class="input input-bordered input-sm w-full"
                      placeholder="例如 nas-web"
                    />
                  </label>
                  <label class="block min-w-0">
                    <span class="mb-1 block text-[11px] text-base-content/55">协议类型</span>
                    <select
                      v-model="row.type"
                      class="select select-bordered select-sm w-full"
                    >
                      <option v-for="type in frpTypes" :key="type.value" :value="type.value">
                        {{ type.label }}
                      </option>
                    </select>
                  </label>
                </div>

                <div class="grid grid-cols-1 gap-2 sm:grid-cols-[minmax(0,1fr)_8.5rem]">
                  <label class="block min-w-0">
                    <span class="mb-1 block text-[11px] text-base-content/55">目标地址（内网 IP / 主机名）</span>
                    <input
                      v-model="row.localIP"
                      type="text"
                      class="input input-bordered input-sm mono w-full"
                      placeholder="默认 127.0.0.1，如 192.168.1.50"
                      @blur="normalizeFrpTarget(row)"
                    />
                  </label>
                  <label class="block min-w-0">
                    <span class="mb-1 block text-[11px] text-base-content/55">目标端口</span>
                    <input
                      v-model="row.localPort"
                      type="number"
                      inputmode="numeric"
                      min="1"
                      max="65535"
                      class="input input-bordered input-sm mono w-full"
                      placeholder="如 8080"
                    />
                  </label>
                </div>

                <label v-if="row.type === 'tcp' || row.type === 'udp'" class="block min-w-0">
                  <span class="mb-1 block text-[11px] text-base-content/55">远程端口（frps 公网端口）</span>
                  <input
                    v-model="row.remotePort"
                    type="number"
                    inputmode="numeric"
                    min="1"
                    max="65535"
                    class="input input-bordered input-sm mono w-full"
                    placeholder="frps 对外监听端口，如 18080"
                  />
                </label>

                <template v-else-if="row.type === 'http' || row.type === 'https'">
                  <div class="grid grid-cols-1 gap-2 sm:grid-cols-[minmax(0,1.4fr)_minmax(0,1fr)]">
                    <label class="block min-w-0">
                      <span class="mb-1 block text-[11px] text-base-content/55">绑定域名</span>
                      <input
                        v-model="row.domains"
                        type="text"
                        class="input input-bordered input-sm mono w-full"
                        placeholder="nas.example.com，多个用逗号分隔"
                      />
                    </label>
                    <label class="block min-w-0">
                      <span class="mb-1 block text-[11px] text-base-content/55">子域名（可选）</span>
                      <input
                        v-model="row.subdomain"
                        type="text"
                        class="input input-bordered input-sm mono w-full"
                        placeholder="如 nas（需 frps 支持）"
                      />
                    </label>
                  </div>
                  <label v-if="row.type === 'http'" class="block min-w-0">
                    <span class="mb-1 block text-[11px] text-base-content/55">Host 请求头改写（可选）</span>
                    <input
                      v-model="row.hostHeaderRewrite"
                      type="text"
                      class="input input-bordered input-sm mono w-full"
                      placeholder="局域网设备校验 Host 时可填其内网 IP，如 192.168.1.50"
                    />
                  </label>
                </template>

                <label v-else class="block min-w-0">
                  <span class="mb-1 block text-[11px] text-base-content/55">STCP 访问密钥</span>
                  <input
                    v-model="row.secretKey"
                    type="password"
                    class="input input-bordered input-sm mono w-full"
                    placeholder="与访问端一致的 secretKey"
                  />
                </label>
              </div>
              <button type="button" class="btn btn-ghost btn-sm gap-1" @click="addFrpRow">
                <Plus class="size-3.5" />
                添加代理规则
              </button>
            </div>
          </fieldset>
        </template>

        <template v-else>
          <fieldset>
            <legend class="field-label">Cloudflare 配置</legend>
            <div class="space-y-3">
              <label class="block">
                <span class="field-label">Cloudflare 服务商</span>
                <select v-model.number="form.provider_id" class="select select-bordered w-full">
                  <option :value="0">请选择服务商</option>
                  <option v-for="provider in cloudflareProviders" :key="provider.id" :value="provider.id">
                    {{ provider.name }}
                  </option>
                </select>
              </label>
              <label class="block">
                <span class="field-label">账户 ID</span>
                <input
                  v-model="form.account_id"
                  type="text"
                  class="input input-bordered mono w-full"
                  placeholder="Cloudflare Account ID"
                />
              </label>
              <label class="block">
                <span class="field-label">隧道 ID</span>
                <input
                  v-model="form.tunnel_id"
                  type="text"
                  class="input input-bordered mono w-full"
                  placeholder="cf tunnel id"
                />
              </label>
              <label class="block">
                <span class="field-label">隧道 Token</span>
                <input
                  v-model="form.tunnel_token"
                  type="password"
                  class="input input-bordered w-full"
                  placeholder="可选，用于托管 cloudflared 进程"
                />
              </label>
            </div>
          </fieldset>

          <fieldset>
            <legend class="field-label">入口规则</legend>
            <div class="space-y-2.5">
              <div
                v-for="(row, index) in cfRows"
                :key="row.uid"
                class="rounded-field border border-base-300 p-3"
              >
                <div class="mb-2 flex items-center justify-between">
                  <span class="text-[10.5px] text-base-content/50">入口 {{ index + 1 }}</span>
                  <button
                    type="button"
                    class="btn btn-ghost btn-xs btn-square text-base-content/55 hover:text-error"
                    aria-label="删除该入口"
                    @click="removeCfRow(index)"
                  >
                    <X class="size-3.5" />
                  </button>
                </div>
                <div class="grid gap-2">
                  <input
                    v-model="row.hostname"
                    type="text"
                    class="input input-bordered input-sm mono w-full"
                    placeholder="alist.example.com"
                  />
                  <input
                    v-model="row.service"
                    type="text"
                    class="input input-bordered input-sm mono w-full"
                    placeholder="http://127.0.0.1:5244"
                  />
                </div>
              </div>
              <button type="button" class="btn btn-ghost btn-sm gap-1" @click="addCfRow">
                <Plus class="size-3.5" />
                添加入口规则
              </button>
            </div>
          </fieldset>
        </template>

        <label
          class="flex items-center justify-between gap-4 rounded-field border border-base-300 px-3.5 py-2.5"
        >
          <span class="min-w-0">
            <span class="block text-[13px] font-medium">保存后立即启动</span>
            <span class="mt-0.5 block text-[10.5px] text-base-content/55">
              关闭则仅保存配置，隧道保持停止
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
