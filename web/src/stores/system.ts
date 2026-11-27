import { defineStore } from 'pinia'
import { computed, ref } from 'vue'
import { dashboardApi, systemApi } from '../api/endpoints'
import { openAuthedSocket } from '../api/socket'
import type { DashboardStats, LogEntry, LogSocketMessage, SystemInfo } from '../api/types'

const MAX_LOGS = 400

export const useSystemStore = defineStore('system', () => {
  const stats = ref<DashboardStats | null>(null)
  const statsError = ref('')
  const statsLoading = ref(false)

  const info = ref<SystemInfo | null>(null)
  const infoError = ref('')
  const infoLoading = ref(false)

  const logs = ref<LogEntry[]>([])
  const logConnected = ref(false)
  const logLevel = ref<'all' | 'info' | 'warn' | 'error'>('all')

  let socket: WebSocket | null = null
  let reconnectTimer = 0
  let closedByUser = false
  let connectSeq = 0

  const visibleLogs = computed(() => {
    const entries = logs.value
    if (logLevel.value === 'all') return entries
    if (logLevel.value === 'error') return entries.filter((entry) => entry.level === 'ERROR')
    if (logLevel.value === 'warn') {
      return entries.filter((entry) => entry.level === 'WARN' || entry.level === 'ERROR')
    }
    return entries.filter((entry) => entry.level !== 'ERROR' && entry.level !== 'WARN')
  })

  async function refreshStats(): Promise<void> {
    statsLoading.value = true
    statsError.value = ''
    try {
      stats.value = await dashboardApi.stats()
    } catch (err) {
      statsError.value = err instanceof Error ? err.message : '获取运行指标失败'
    } finally {
      statsLoading.value = false
    }
  }

  async function refreshInfo(): Promise<void> {
    infoLoading.value = true
    infoError.value = ''
    try {
      info.value = await systemApi.info()
    } catch (err) {
      infoError.value = err instanceof Error ? err.message : '获取系统信息失败'
    } finally {
      infoLoading.value = false
    }
  }

  function append(entry: LogEntry): void {
    const next = logs.value.length >= MAX_LOGS ? logs.value.slice(logs.value.length - MAX_LOGS + 1) : logs.value.slice()
    next.push(entry)
    logs.value = next
  }

  function scheduleLogReconnect(): void {
    if (closedByUser) return
    window.clearTimeout(reconnectTimer)
    reconnectTimer = window.setTimeout(() => {
      void connectLogs()
    }, 4000)
  }

  async function connectLogs(): Promise<void> {
    closedByUser = false
    if (socket && (socket.readyState === WebSocket.OPEN || socket.readyState === WebSocket.CONNECTING)) {
      return
    }
    const seq = ++connectSeq
    let next: WebSocket
    try {
      next = await openAuthedSocket('/api/v1/ws/logs')
    } catch {
      if (seq !== connectSeq || closedByUser) return
      logConnected.value = false
      scheduleLogReconnect()
      return
    }
    if (seq !== connectSeq || closedByUser) {
      next.close()
      return
    }
    socket = next

    next.onopen = () => {
      if (socket === next) logConnected.value = true
    }

    next.onmessage = (event) => {
      let payload: LogSocketMessage
      try {
        payload = JSON.parse(String(event.data)) as LogSocketMessage
      } catch {
        return
      }
      if (payload.type === 'snapshot') {
        logs.value = payload.entries ?? []
        return
      }
      if (payload.type === 'log' && payload.entry) {
        append(payload.entry)
      }
    }

    next.onclose = () => {
      if (socket !== next) return
      logConnected.value = false
      socket = null
      scheduleLogReconnect()
    }

    next.onerror = () => {
      if (socket === next) logConnected.value = false
    }
  }

  function disconnectLogs(): void {
    closedByUser = true
    connectSeq++
    window.clearTimeout(reconnectTimer)
    if (socket) {
      socket.close()
      socket = null
    }
    logConnected.value = false
  }

  function clearLogs(): void {
    logs.value = []
  }

  function setLogLevel(level: 'all' | 'info' | 'warn' | 'error'): void {
    logLevel.value = level
  }

  return {
    stats,
    statsError,
    statsLoading,
    info,
    infoError,
    infoLoading,
    logs,
    visibleLogs,
    logConnected,
    logLevel,
    refreshStats,
    refreshInfo,
    setLogLevel,
    connectLogs,
    disconnectLogs,
    clearLogs,
  }
})
