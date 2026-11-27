<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { storeToRefs } from 'pinia'
import { RouterLink } from 'vue-router'
import {
  ArrowDown,
  ArrowLeftRight,
  ArrowUp,
  ChevronDown,
  Cloud,
  Copy,
  FileText,
  Globe,
  Network,
  Router,
  ShieldCheck,
} from 'lucide-vue-next'
import PageHeader from '../components/PageHeader.vue'
import StateBlock from '../components/StateBlock.vue'
import { useCopy } from '../lib/clipboard'
import { useCertStore } from '../stores/certs'
import { useDdnsStore } from '../stores/ddns'
import { useHostStore } from '../stores/hosts'
import { useStreamStore } from '../stores/streams'
import { useSystemStore } from '../stores/system'
import { useTunnelStore } from '../stores/tunnels'
import { daysUntil, formatBytes, formatUptime } from '../lib/format'
import type { Component } from 'vue'
import type { IPv6Address } from '../api/types'

const system = useSystemStore()
const hosts = useHostStore()
const streams = useStreamStore()
const tunnels = useTunnelStore()
const ddns = useDdnsStore()
const certs = useCertStore()
const { copyText } = useCopy()
const { info, infoLoading, infoError } = storeToRefs(system)

/** 与后端采样器的 2 秒节奏一致；标签页隐藏时暂停，重新可见时立即补一次。 */
const REFRESH_INTERVAL_MS = 2000
let refreshTimer = 0

function refresh(): void {
  if (document.visibilityState === 'hidden' || infoLoading.value) return
  void system.refreshInfo()
}

function handleVisibility(): void {
  if (document.visibilityState === 'visible') refresh()
}

onMounted(() => {
  refresh()
  refreshTimer = window.setInterval(refresh, REFRESH_INTERVAL_MS)
  document.addEventListener('visibilitychange', handleVisibility)
  void Promise.all([
    hosts.ensureLoaded(),
    streams.ensureLoaded(),
    tunnels.ensureLoaded(),
    ddns.ensureLoaded(),
    certs.ensureLoaded(),
  ])
})

onUnmounted(() => {
  window.clearInterval(refreshTimer)
  document.removeEventListener('visibilitychange', handleVisibility)
})

function clampPercent(value: number): number {
  if (!Number.isFinite(value) || value <= 0) return 0
  return Math.min(100, Math.round(value * 10) / 10)
}

function percentLabel(value: number): string {
  return clampPercent(value).toFixed(1)
}

/** 优先用后端给出的使用率；缺失时按已用/总量现算，避免出现 0% 的假读数。 */
function usagePercent(used: number, total: number, reported: number | undefined): number {
  if (reported !== undefined && Number.isFinite(reported) && reported > 0) {
    return clampPercent(reported)
  }
  if (Number.isFinite(total) && total > 0) return clampPercent((used / total) * 100)
  return 0
}

function progressTone(percent: number): string {
  if (percent >= 92) return 'progress-error'
  if (percent >= 80) return 'progress-warning'
  return 'progress-primary'
}

function formatRate(bytesPerSecond: number): string {
  if (!Number.isFinite(bytesPerSecond) || bytesPerSecond <= 0) return ''
  return `${formatBytes(bytesPerSecond)}/s`
}

function addressIP(address: string): string {
  return (address.split('/')[0] ?? '').replace(/^\[|\]$/g, '')
}

/** IPv6 在窄屏放不下时只在中间分组处换行，避免把地址劈成两行。 */
function splitIPv6(address: string): { head: string; tail: string } {
  if (!address) return { head: '', tail: '' }
  const groups = address.split(':')
  if (groups.length < 6) return { head: address, tail: '' }
  const cut = Math.ceil(groups.length / 2)
  return {
    head: `${groups.slice(0, cut).join(':')}:`,
    tail: groups.slice(cut).join(':'),
  }
}

const host = computed(() => info.value?.host)
const metrics = computed(() => info.value?.metrics)

const cpuPercent = computed(() => clampPercent(metrics.value?.cpu_percent ?? 0))
const memoryPercent = computed(() => {
  const current = metrics.value
  if (!current) return 0
  return usagePercent(current.mem_used, current.mem_total, current.mem_percent)
})
const swapPercent = computed(() => {
  const current = metrics.value
  if (!current) return 0
  return usagePercent(current.swap_used ?? 0, current.swap_total ?? 0, current.swap_percent)
})

const hasSwap = computed(() => (metrics.value?.swap_total ?? 0) > 0)

const cpuDetail = computed(() => {
  const current = host.value
  if (!current) return '—'
  const parts: string[] = []
  if (current.cpu_model) parts.push(current.cpu_model)
  if (current.cores > 0) {
    const physical = current.physical_cores > 0 ? current.physical_cores : current.cores
    parts.push(`${physical} 核心 / ${current.cores} 线程`)
  }
  return parts.join(' · ') || '—'
})

const memoryDetail = computed(() => {
  const current = metrics.value
  if (!current?.mem_total) return '—'
  return `${formatBytes(current.mem_used)} / ${formatBytes(current.mem_total)}`
})

const swapDetail = computed(() => {
  const current = metrics.value
  if (!current || !hasSwap.value) return '未启用交换'
  return `${formatBytes(current.swap_used ?? 0)} / ${formatBytes(current.swap_total ?? 0)}`
})

interface ResourceCard {
  key: string
  label: string
  percent: number
  detail: string
  ariaLabel: string
}

const resourceCards = computed<ResourceCard[]>(() => {
  if (!metrics.value) return []
  return [
    {
      key: 'cpu',
      label: 'CPU',
      percent: cpuPercent.value,
      detail: cpuDetail.value,
      ariaLabel: 'CPU 使用率',
    },
    {
      key: 'memory',
      label: '内存',
      percent: memoryPercent.value,
      detail: memoryDetail.value,
      ariaLabel: '内存使用率',
    },
    {
      key: 'swap',
      label: '交换',
      percent: swapPercent.value,
      detail: swapDetail.value,
      ariaLabel: hasSwap.value ? '交换分区使用率' : '未启用交换分区',
    },
  ]
})

type HealthTone = 'success' | 'pending' | 'error'

const health = computed<{ tone: HealthTone; label: string; detail: string }>(() => {
  if (infoError.value) {
    return {
      tone: 'error',
      label: '状态异常',
      detail: info.value ? '上次刷新失败' : '无法读取系统信息',
    }
  }
  if (!info.value || !metrics.value) {
    return { tone: 'pending', label: '正在读取', detail: '' }
  }
  return {
    tone: 'success',
    label: '运行正常',
    detail: `已运行 ${formatUptime(metrics.value.uptime_seconds)}`,
  }
})

const healthPillTone = computed(() => {
  if (health.value.tone === 'error') return 'text-error'
  if (health.value.tone === 'success') return 'text-success'
  return 'text-base-content/55'
})

const healthDotTone = computed(() => {
  if (health.value.tone === 'error') return 'status-error'
  if (health.value.tone === 'success') return 'status-success'
  return 'status-neutral animate-pulse'
})

const interfaces = computed(() => metrics.value?.interfaces ?? [])

/** 未手动选择时的默认网卡：优先匹配当前管理页访问地址，其次取累计流量最大的接口。 */
const autoInterface = computed(() => {
  const list = interfaces.value
  if (!list.length) return null
  const hostname = window.location.hostname.replace(/^\[|\]$/g, '')
  if (hostname && hostname !== 'localhost' && hostname !== '127.0.0.1' && hostname !== '::1') {
    const matched = list.find((item) =>
      (item.addresses ?? []).some((address) => addressIP(address) === hostname),
    )
    if (matched) return matched
  }
  return (
    [...list].sort(
      (left, right) =>
        right.rx_bytes + right.tx_bytes - (left.rx_bytes + left.tx_bytes),
    )[0] ?? null
  )
})

const selectedIfaceName = ref('')

/** 接口消失（拔线、关闭）时放弃手动选择，回到默认网卡。 */
watch(interfaces, (list) => {
  if (
    selectedIfaceName.value &&
    !list.some((item) => item.name === selectedIfaceName.value)
  ) {
    selectedIfaceName.value = ''
  }
})

const activeInterface = computed(() => {
  const selected = interfaces.value.find((item) => item.name === selectedIfaceName.value)
  return selected ?? autoInterface.value ?? null
})

const selectedIface = computed<string>({
  get: () => activeInterface.value?.name ?? '',
  set: (name) => {
    selectedIfaceName.value = name
  },
})

const activeIPv4s = computed(() =>
  (activeInterface.value?.addresses ?? [])
    .filter((address) => !address.includes(':'))
    .map((address) => addressIP(address)),
)
/**
 * 后端在 Linux / macOS 上会带上每个 IPv6 地址的内核状态（临时、已弃用）；
 * 其它平台或旧版后端没有该字段，此时退化为按地址列表顺序展示。
 */
const activeIPv6Entries = computed<IPv6Address[]>(() => {
  const iface = activeInterface.value
  if (!iface) return []
  if (iface.ipv6?.length) return iface.ipv6
  return (iface.addresses ?? [])
    .filter((address) => address.includes(':'))
    .map((address) => ({ address, temporary: false, deprecated: false }))
})

function isUniqueLocal(address: string): boolean {
  const first = (address.split('/')[0] ?? '').split(':')[0] ?? ''
  const head = Number.parseInt(first, 16)
  return Number.isFinite(head) && (head & 0xfe00) === 0xfc00
}

/**
 * 排序权重：稳定地址 > 已弃用的稳定地址 > 临时地址 > 已弃用的临时地址，
 * 同一档优先全局单播而非 ULA——概览要回答的是「对外用哪个地址」。
 */
function ipv6Score(item: IPv6Address): number {
  const temporary = item.temporary === true
  const deprecated = item.deprecated === true
  const tier = temporary ? (deprecated ? 3 : 2) : deprecated ? 1 : 0
  return tier * 2 + (isUniqueLocal(item.address) ? 1 : 0)
}

const ipv6Entries = computed(() =>
  activeIPv6Entries.value
    .map((item, index) => ({ item, index, score: ipv6Score(item) }))
    .sort((left, right) => left.score - right.score || left.index - right.index)
    .map((entry) => entry.item),
)

/** 概览首屏只展示排序最靠前的那一条，全部地址在 popover 里。 */
const primaryIPv6 = computed(() => addressIP(ipv6Entries.value[0]?.address ?? ''))
const ipv6PrimaryParts = computed(() => splitIPv6(primaryIPv6.value))
const ipv6Count = computed(() => ipv6Entries.value.length)
/**
 * 列表里的地址按冒号分组拆开渲染：分组之间插入 <wbr>，
 * 窄屏需要换行时只会在冒号处断开，不会把 1b0e 劈成 1b0 与 e。
 */
const ipv6Rows = computed(() =>
  ipv6Entries.value.map((item) => {
    const address = addressIP(item.address)
    const temporary = item.temporary === true
    const deprecated = item.deprecated === true
    let label = ''
    if (temporary && deprecated) label = '临时·弃用'
    else if (temporary) label = '临时'
    else if (deprecated) label = '已弃用'
    return {
      full: address,
      chunks: address.split(/(?<=:)/),
      label,
      muted: deprecated,
    }
  }),
)
const ipv6PopoverId = 'overview-ipv6-addresses'
const ipv6AnchorName = `--${ipv6PopoverId}`

const rxRateLabel = computed(() => formatRate(activeInterface.value?.rx_rate ?? 0) || '0 B/s')
const txRateLabel = computed(() => formatRate(activeInterface.value?.tx_rate ?? 0) || '0 B/s')

const hostRows = computed(() => {
  const current = host.value
  if (!current) return []
  return [
    { label: '主机名', value: current.hostname || '—' },
    { label: '系统', value: current.platform || current.os || '—' },
    { label: '内核', value: current.kernel || '—' },
    { label: '架构', value: current.arch || '—' },
  ]
})

interface ServiceCell {
  key: string
  label: string
  icon: Component
  to: string
  /** 大数字：启用（运行）数量；证书无启停概念，展示总数。 */
  active: number
  total: number
  warn?: string
}

const enabledCount = <T extends { enabled: boolean }>(items: T[]): number =>
  items.filter((item) => item.enabled).length

const services = computed<ServiceCell[]>(() => {
  const proxies = hosts.items.filter((item) => item.route_type === 'reverse_proxy')
  const sites = hosts.items.filter((item) => item.route_type === 'static_site')
  const frps = tunnels.items.filter((item) => item.tunnel_type === 'frp')
  const cfTunnels = tunnels.items.filter((item) => item.tunnel_type === 'cf_tunnel')
  const expiring = certs.items.filter((item) => {
    const days = daysUntil(item.expires_at)
    return days !== null && days <= 30
  }).length
  return [
    { key: 'proxy', label: '反向代理', icon: Router, to: '/proxy', active: enabledCount(proxies), total: proxies.length },
    { key: 'site', label: '网页部署', icon: FileText, to: '/sites', active: enabledCount(sites), total: sites.length },
    { key: 'stream', label: '端口转发', icon: ArrowLeftRight, to: '/streams', active: enabledCount(streams.items), total: streams.items.length },
    { key: 'frp', label: 'frp', icon: Network, to: '/frp', active: enabledCount(frps), total: frps.length },
    { key: 'cf', label: 'Cloudflare Tunnel', icon: Cloud, to: '/cf-tunnels', active: enabledCount(cfTunnels), total: cfTunnels.length },
    { key: 'ddns', label: 'DDNS', icon: Globe, to: '/ddns', active: enabledCount(ddns.items), total: ddns.items.length },
    {
      key: 'cert',
      label: '证书',
      icon: ShieldCheck,
      to: '/certificates',
      active: certs.items.length,
      total: certs.items.length,
      warn: expiring > 0 ? `${expiring} 个 30 天内到期` : undefined,
    },
  ]
})
</script>

<template>
  <div>
    <PageHeader title="概览" subtitle="系统信息与运行状态">
      <template #actions>
        <span
          class="inline-flex h-9 max-w-full items-center gap-2 rounded-full border border-base-300 bg-base-100 px-3.5 text-[12px] font-medium"
          :class="healthPillTone"
          :title="infoError || undefined"
        >
          <span class="status status-sm shrink-0" :class="healthDotTone" aria-hidden="true"></span>
          <span class="whitespace-nowrap">{{ health.label }}</span>
          <template v-if="health.detail">
            <span class="whitespace-nowrap opacity-40" aria-hidden="true">·</span>
            <span class="min-w-0 truncate whitespace-nowrap">{{ health.detail }}</span>
          </template>
        </span>
      </template>
    </PageHeader>

    <StateBlock
      v-if="infoLoading && !info"
      state="loading"
      title="正在读取系统信息"
      description="采集主机、进程与网络指标…"
    />

    <StateBlock
      v-else-if="infoError && !info"
      state="error"
      :title="infoError"
      description="请确认后端服务可访问后重试。"
    >
      <button type="button" class="btn btn-neutral btn-sm" @click="system.refreshInfo()">
        重试
      </button>
    </StateBlock>

    <template v-else-if="info && host && metrics">
      <section class="overflow-hidden rounded-box border border-base-300 bg-base-100" aria-label="资源使用率">
        <div class="grid divide-y divide-base-300 sm:grid-cols-3 sm:divide-x sm:divide-y-0">
          <div v-for="card in resourceCards" :key="card.key" class="min-w-0 px-4 py-4">
            <div class="flex items-baseline justify-between gap-3">
              <h2 class="text-[13px] font-medium text-base-content/60">{{ card.label }}</h2>
              <p class="flex items-baseline gap-0.5">
                <span class="mono text-[22px] font-semibold leading-none tracking-tight tabular-nums">
                  {{ percentLabel(card.percent) }}
                </span>
                <span class="text-[12px] font-medium text-base-content/50">%</span>
              </p>
            </div>
            <p class="mt-1.5 truncate text-[10.5px] text-base-content/50" :title="card.detail">
              {{ card.detail }}
            </p>
            <progress
              class="progress mt-3 h-1.5 w-full bg-base-300"
              :class="progressTone(card.percent)"
              :value="card.percent"
              max="100"
              :aria-label="card.ariaLabel"
              :aria-valuetext="`${percentLabel(card.percent)}%`"
            ></progress>
          </div>
        </div>
      </section>

      <section class="mt-4 overflow-hidden rounded-box border border-base-300 bg-base-100" aria-label="服务速览">
        <div class="grid grid-cols-2 gap-px bg-base-300 sm:grid-cols-4 xl:grid-cols-7">
          <RouterLink
            v-for="service in services"
            :key="service.key"
            :to="service.to"
            class="group min-w-0 bg-base-100 px-4 py-3.5 transition-colors hover:bg-base-200/40"
          >
            <p class="flex items-center justify-between gap-2">
              <span class="truncate text-[10.5px] font-medium text-base-content/50">{{ service.label }}</span>
              <component :is="service.icon" class="size-3.5 shrink-0 text-base-content/40 transition-colors group-hover:text-base-content/60" aria-hidden="true" />
            </p>
            <p class="mt-1.5 flex items-baseline gap-1 tabular-nums">
              <span class="mono text-[20px] font-semibold leading-none tracking-tight">{{ service.active }}</span>
              <span v-if="service.total !== service.active" class="text-[11px] text-base-content/45">/ {{ service.total }}</span>
              <span
                v-if="service.warn"
                class="ml-0.5 rounded-[5px] bg-warning/10 px-1.5 py-0.5 text-[10px] font-medium text-warning"
                :title="service.warn"
              >
                {{ service.warn }}
              </span>
            </p>
          </RouterLink>
        </div>
      </section>

      <div class="mt-4 grid items-stretch gap-4 xl:grid-cols-[1.15fr_1fr]">
        <!-- 网络 -->
        <section class="flex flex-col overflow-hidden rounded-box border border-base-300 bg-base-100" aria-label="网络">
          <header
            class="flex flex-wrap items-center justify-between gap-2 border-b border-base-300 bg-base-200/35 px-4 py-2"
          >
            <h2 class="text-[10.5px] font-medium tracking-wide text-base-content/45">网络</h2>
            <select
              v-if="interfaces.length"
              v-model="selectedIface"
              class="select select-bordered select-sm w-full font-mono text-[12px] sm:w-28"
              aria-label="选择网卡"
            >
              <option v-for="iface in interfaces" :key="iface.name" :value="iface.name">
                {{ iface.name }}
              </option>
            </select>
          </header>

          <template v-if="activeInterface">
            <dl class="flex flex-1 flex-col divide-y divide-base-300">
              <div class="flex flex-col gap-1 px-4 py-3 sm:flex-row sm:items-baseline sm:justify-between sm:gap-4">
                <dt class="shrink-0 text-[13px] text-base-content/60">
                  IPv4
                  <span v-if="activeIPv4s.length > 1" class="text-base-content/40">
                    · {{ activeIPv4s.length }}
                  </span>
                </dt>
                <dd class="min-w-0 space-y-0.5 break-all text-[12px] text-base-content/75 sm:text-right">
                  <span v-for="address in activeIPv4s" :key="address" class="mono block">{{ address }}</span>
                  <span v-if="!activeIPv4s.length" class="block text-base-content/45">未分配</span>
                </dd>
              </div>

              <div class="flex flex-col gap-1 px-4 py-3 sm:flex-row sm:items-baseline sm:justify-between sm:gap-4">
                <dt class="shrink-0 text-[13px] text-base-content/60">IPv6</dt>
                <dd class="min-w-0 text-[12px] text-base-content/75 sm:text-right">
                  <span v-if="primaryIPv6" class="mono block break-all"><span class="whitespace-nowrap">{{ ipv6PrimaryParts.head }}</span><wbr /><span class="whitespace-nowrap">{{ ipv6PrimaryParts.tail }}</span></span>
                  <span v-else class="block text-base-content/45">未分配</span>

                  <template v-if="ipv6Count > 1">
                    <button
                      type="button"
                      :popovertarget="ipv6PopoverId"
                      :style="`anchor-name: ${ipv6AnchorName}`"
                      class="mt-1.5 inline-flex cursor-pointer items-center gap-0.5 rounded-[5px] bg-base-200/50 px-2 py-0.5 text-[10.5px] text-base-content/55 transition-colors hover:bg-base-200 hover:text-base-content/75"
                      :aria-label="`查看全部 ${ipv6Count} 个 IPv6 地址`"
                    >
                      共 {{ ipv6Count }} 个
                      <ChevronDown class="size-3 shrink-0" aria-hidden="true" />
                    </button>

                    <div
                      :id="ipv6PopoverId"
                      popover
                      :style="`position-anchor: ${ipv6AnchorName}`"
                      class="dropdown dropdown-end w-[min(27rem,calc(100vw-2rem))] border-0 p-0 text-left [position-try-fallbacks:flip-block]"
                    >
                      <div class="rounded-box border border-base-300 bg-base-100 p-2 shadow-lg">
                        <p class="px-2 pb-1 pt-0.5 text-[10.5px] font-medium tracking-wide text-base-content/45">
                          全部 IPv6 地址
                        </p>
                        <ul class="max-h-64 overflow-y-auto">
                          <li
                            v-for="row in ipv6Rows"
                            :key="row.full"
                            class="flex items-start gap-2 rounded-[5px] px-2 py-1.5 transition-colors hover:bg-base-200/50"
                          >
                            <span class="mono min-w-0 flex-1 break-words text-[10.5px] leading-relaxed text-base-content/75 sm:text-[11px]" :class="row.muted ? 'opacity-60' : ''"><template v-for="(chunk, index) in row.chunks" :key="index"><wbr v-if="index > 0" />{{ chunk }}</template></span>
                            <span
                              v-if="row.full === primaryIPv6"
                              class="mt-0.5 shrink-0 rounded-[4px] bg-primary/10 px-1.5 py-0.5 text-[9.5px] font-medium text-primary"
                            >
                              当前
                            </span>
                            <span
                              v-if="row.label"
                              class="mt-0.5 shrink-0 rounded-[4px] px-1.5 py-0.5 text-[9.5px] font-medium"
                              :class="row.muted ? 'bg-base-200/60 text-base-content/45' : 'bg-base-200/60 text-base-content/60'"
                            >
                              {{ row.label }}
                            </span>
                            <button
                              type="button"
                              class="btn btn-ghost btn-xs btn-square shrink-0"
                              :aria-label="`复制 ${row.full}`"
                              @click="copyText(row.full, 'IPv6 地址')"
                            >
                              <Copy class="size-3" aria-hidden="true" />
                            </button>
                          </li>
                        </ul>
                      </div>
                    </div>
                  </template>
                </dd>
              </div>

              <div class="mt-auto grid grid-cols-2">
                <div class="min-w-0 px-4 py-3.5">
                  <p class="flex items-center gap-1 text-[10.5px] text-base-content/50">
                    <ArrowDown class="size-3 shrink-0" aria-hidden="true" />
                    下行
                  </p>
                  <p class="mono mt-1 truncate text-[17px] font-semibold leading-tight tracking-tight">
                    {{ rxRateLabel }}
                  </p>
                </div>
                <div class="min-w-0 border-l border-base-300 px-4 py-3.5">
                  <p class="flex items-center gap-1 text-[10.5px] text-base-content/50">
                    <ArrowUp class="size-3 shrink-0" aria-hidden="true" />
                    上行
                  </p>
                  <p class="mono mt-1 truncate text-[17px] font-semibold leading-tight tracking-tight">
                    {{ txRateLabel }}
                  </p>
                </div>
              </div>
            </dl>
          </template>

          <p v-else class="px-4 py-5 text-[12px] text-base-content/45">未发现可用网络接口</p>
        </section>

        <!-- 主机信息 -->
        <section class="flex flex-col overflow-hidden rounded-box border border-base-300 bg-base-100" aria-label="主机信息">
          <header class="border-b border-base-300 bg-base-200/35 px-4 py-2">
            <h2 class="text-[10.5px] font-medium tracking-wide text-base-content/45">主机信息</h2>
          </header>
          <dl class="flex flex-1 flex-col divide-y divide-base-300">
            <div
              v-for="row in hostRows"
              :key="row.label"
              class="flex flex-1 items-center justify-between gap-4 px-4 py-3"
            >
              <dt class="shrink-0 text-[13px] text-base-content/60">{{ row.label }}</dt>
              <dd
                class="min-w-0 break-all text-right text-[13px] font-medium"
                :title="row.value"
              >
                {{ row.value }}
              </dd>
            </div>
          </dl>
        </section>
      </div>
    </template>
  </div>
</template>
