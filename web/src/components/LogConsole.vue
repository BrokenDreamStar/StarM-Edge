<script setup lang="ts">
import { Pause, Play, Trash2 } from 'lucide-vue-next'
import { nextTick, ref, watch } from 'vue'
import { storeToRefs } from 'pinia'
import { useSystemStore } from '../stores/system'
import { formatClock } from '../lib/format'

withDefaults(
  defineProps<{
    expand?: boolean
  }>(),
  {
    expand: false,
  },
)

const system = useSystemStore()
const { visibleLogs, logConnected, logLevel } = storeToRefs(system)

const autoScroll = ref(true)
const viewport = ref<HTMLElement | null>(null)

const levelTone: Record<string, string> = {
  DEBUG: 'text-base-content/55',
  INFO: 'text-info',
  WARN: 'text-warning',
  ERROR: 'text-error',
}

const levelFilters = [
  { value: 'all', label: '全部' },
  { value: 'info', label: '常规' },
  { value: 'warn', label: '警告' },
  { value: 'error', label: '异常' },
] as const

function attrsText(attrs?: Record<string, unknown>): string {
  if (!attrs) return ''
  const entries = Object.entries(attrs)
  if (!entries.length) return ''
  return entries.map(([key, value]) => `${key}=${String(value)}`).join(' ')
}

watch(
  () => visibleLogs.value.length,
  async () => {
    if (!autoScroll.value) return
    await nextTick()
    const element = viewport.value
    if (element) element.scrollTop = element.scrollHeight
  },
)

function jumpToLatest(): void {
  autoScroll.value = true
  const element = viewport.value
  if (element) element.scrollTop = element.scrollHeight
}
</script>

<template>
  <section class="card card-border bg-base-100">
    <div class="flex flex-wrap items-center justify-between gap-3 border-b border-base-300 px-5 py-3">
      <div class="flex items-center gap-2">
        <span
          class="status status-xs"
          :class="logConnected ? 'status-success' : 'status-error'"
          aria-hidden="true"
        ></span>
        <h2 class="text-[13px] font-semibold tracking-tight">实时日志</h2>
        <span class="text-[11px] text-base-content/55">
          {{ logConnected ? '已连接' : '连接中断' }}
        </span>
      </div>

      <div class="flex items-center gap-1.5">
        <div class="join segmented">
          <button
            v-for="item in levelFilters"
            :key="item.value"
            type="button"
            class="btn join-item btn-xs"
            :class="logLevel === item.value ? 'btn-neutral' : 'btn-ghost'"
            @click="system.setLogLevel(item.value)"
          >
            {{ item.label }}
          </button>
        </div>
        <button
          type="button"
          class="btn btn-ghost btn-xs btn-square text-base-content/55"
          :class="autoScroll ? '' : 'text-primary'"
          :aria-label="autoScroll ? '暂停自动滚动' : '恢复自动滚动'"
          :title="autoScroll ? '暂停自动滚动' : '恢复自动滚动'"
          @click="autoScroll = !autoScroll"
        >
          <Play v-if="!autoScroll" class="size-3.5" />
          <Pause v-else class="size-3.5" />
        </button>
        <button
          type="button"
          class="btn btn-ghost btn-xs btn-square text-base-content/55"
          aria-label="清空日志"
          title="清空日志"
          @click="system.clearLogs()"
        >
          <Trash2 class="size-3.5" />
        </button>
      </div>
    </div>

    <div
      ref="viewport"
      class="overflow-y-auto bg-base-200/35 px-4 py-3"
      :class="expand ? 'h-[calc(100dvh-17rem)] min-h-[20rem]' : 'max-h-[24rem] min-h-[13rem]'"
      @scroll="
        autoScroll = viewport
          ? viewport.scrollTop + viewport.clientHeight >= viewport.scrollHeight - 24
          : true
      "
    >
      <p
        v-if="!visibleLogs.length"
        class="flex h-full min-h-[11rem] items-center justify-center text-xs text-base-content/55"
      >
        {{ logConnected ? '等待新的日志输出…' : '日志通道未连接' }}
      </p>

      <div
        v-for="(entry, index) in visibleLogs"
        :key="`${entry.time}-${index}`"
        class="mono grid grid-cols-[4.25rem_2.75rem_minmax(0,1fr)] items-baseline gap-2 py-0.5 text-[11.5px] leading-[1.5]"
      >
        <span class="truncate text-base-content/55">{{ formatClock(entry.time) }}</span>
        <span
          class="truncate text-[10px] font-semibold uppercase tracking-wide"
          :class="levelTone[entry.level] ?? 'text-base-content/55'"
        >
          {{ entry.level }}
        </span>
        <span class="min-w-0 break-words text-base-content/75">
          {{ entry.message }}
          <span v-if="attrsText(entry.attrs)" class="text-base-content/50">
            {{ attrsText(entry.attrs) }}
          </span>
        </span>
      </div>
    </div>

    <div v-if="!autoScroll" class="flex items-center justify-center border-t border-base-300 py-1.5">
      <button type="button" class="btn btn-ghost btn-xs gap-1.5 text-primary" @click="jumpToLatest">
        <Play class="size-3" />
        回到底部
      </button>
    </div>
  </section>
</template>
