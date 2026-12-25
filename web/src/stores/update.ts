import { defineStore } from 'pinia'
import { computed, onScopeDispose, shallowRef } from 'vue'
import { updateApi } from '../api/endpoints'
import type { UpdateCheckResult, UpdatePhase, UpdateState } from '../api/types'
import { useToastStore } from './toast'

const DOWNLOAD_POLL_MS = 500
const STATUS_POLL_MS = 800
const HEALTH_POLL_MS = 1000
const RESTART_TIMEOUT_MS = 75_000
const MAX_STATUS_FAILURES = 3

const ACTIVE_PHASES: readonly UpdatePhase[] = [
  'downloading',
  'verifying',
  'installing',
  'restarting',
]

export const useUpdateStore = defineStore('update', () => {
  const toast = useToastStore()

  const check = shallowRef<UpdateCheckResult | null>(null)
  const checkError = shallowRef('')
  const checking = shallowRef(false)
  const status = shallowRef<UpdateState | null>(null)
  const fallbackSpeed = shallowRef(0)
  const applying = shallowRef(false)
  const waiting = shallowRef(false)
  const waitError = shallowRef('')

  let initialized = false
  let statusTimer = 0
  let healthTimer = 0
  let reloadTimer = 0
  let statusFailures = 0
  let lastSampleAt = 0
  let lastSampleBytes = 0

  const active = computed(() => {
    const phase = status.value?.phase
    return phase ? ACTIVE_PHASES.includes(phase) : false
  })

  const updating = computed(() => applying.value || waiting.value || active.value)

  const percent = computed(() => {
    const current = status.value
    if (!current || !current.total || current.total <= 0) return 0
    return Math.max(0, Math.min(100, Math.round((current.received / current.total) * 100)))
  })

  const speed = computed(() => {
    const current = status.value
    if (!current || current.phase !== 'downloading' || waiting.value) return 0
    if (typeof current.speed === 'number') return Math.max(0, current.speed)
    return fallbackSpeed.value
  })

  const resumedFrom = computed(() => Math.max(0, status.value?.resumed_from ?? 0))

  const resumed = computed(() => Boolean(status.value?.resumed && resumedFrom.value > 0))

  /** 本地已保存的未完成安装包字节数（来自错误快照或检查结果）。 */
  const cachedBytes = computed(() => {
    const latest = check.value?.latest
    if (!latest) return 0
    const total = latest.asset_size
    const current = status.value
    const raw =
      current?.phase === 'error' && current.tag === latest.tag
        ? current.received
        : (latest.downloaded_bytes ?? 0)
    if (!Number.isFinite(raw) || raw <= 0) return 0
    if (total > 0 && raw > total) return 0
    return raw
  })

  const phaseLabel = computed(() => {
    const phase = status.value?.phase
    if (waitError.value) return '重启等待超时'
    if (!phase && applying.value) return '正在准备更新'
    if (waiting.value) return '正在重启服务'
    switch (phase) {
      case 'downloading':
        return '正在下载安装包'
      case 'verifying':
        return '正在校验安装包'
      case 'installing':
        return '正在替换程序文件'
      case 'restarting':
        return '正在重启服务'
      case 'error':
        return '更新失败'
      default:
        return ''
    }
  })

  function clearStatusTimer(): void {
    if (statusTimer) {
      window.clearTimeout(statusTimer)
      statusTimer = 0
    }
  }

  function clearHealthTimer(): void {
    if (healthTimer) {
      window.clearTimeout(healthTimer)
      healthTimer = 0
    }
  }

  function clearReloadTimer(): void {
    if (reloadTimer) {
      window.clearTimeout(reloadTimer)
      reloadTimer = 0
    }
  }

  function resetRestartState(): void {
    clearHealthTimer()
    waiting.value = false
    waitError.value = ''
  }

  async function checkNow(force = false, notify = false): Promise<void> {
    if (checking.value || updating.value) return
    if (status.value?.phase === 'error') status.value = null
    waitError.value = ''
    checking.value = true
    checkError.value = ''
    try {
      check.value = await updateApi.check(force)
    } catch {
      checkError.value = '检查失败'
      if (notify) toast.error('检查失败', '请稍后重试')
    } finally {
      checking.value = false
    }
  }

  function resetSpeedFallback(initialBytes = 0): void {
    fallbackSpeed.value = 0
    lastSampleAt = performance.now()
    lastSampleBytes = Math.max(0, initialBytes)
  }

  function updateSpeedFallback(next: UpdateState): void {
    if (next.phase !== 'downloading') {
      resetSpeedFallback(0)
      return
    }
    if (typeof next.speed === 'number') {
      fallbackSpeed.value = 0
      return
    }
    const now = performance.now()
    if (lastSampleAt <= 0 || next.received < lastSampleBytes) {
      lastSampleAt = now
      lastSampleBytes = next.received
      fallbackSpeed.value = 0
      return
    }
    const dt = (now - lastSampleAt) / 1000
    if (dt >= 0.25) {
      const inst = Math.max(0, (next.received - lastSampleBytes) / dt)
      fallbackSpeed.value =
        fallbackSpeed.value > 0
          ? Math.round(fallbackSpeed.value * 0.4 + inst * 0.6)
          : Math.round(inst)
      lastSampleAt = now
      lastSampleBytes = next.received
    }
  }

  async function refreshStatus(): Promise<UpdateState | null> {
    try {
      const next = await updateApi.status()
      updateSpeedFallback(next)
      status.value = next
      return next
    } catch {
      return null
    }
  }

  /** 首次进入设置页：恢复进行中的更新，否则静默检查一次（服务端缓存 60 秒）。 */
  async function initialize(): Promise<void> {
    if (initialized) return
    initialized = true

    const current = await refreshStatus()
    if (current && ACTIVE_PHASES.includes(current.phase)) {
      applying.value = true
      if (current.phase === 'restarting') {
        beginWaiting(current.tag)
      } else {
        scheduleStatus(0)
      }
      return
    }
    await checkNow(false)
  }

  /** 开始更新；返回空字符串表示已受理，否则是展示给用户的错误。 */
  async function apply(tag: string): Promise<string> {
    if (updating.value) return '已有更新任务在进行中，请等待它完成'
    resetRestartState()
    applying.value = true
    statusFailures = 0
    try {
      const initial = await updateApi.apply(tag)
      resetSpeedFallback(initial.received)
      status.value = initial
    } catch (error) {
      applying.value = false
      return error instanceof Error ? error.message : '无法开始更新'
    }
    scheduleStatus(250)
    return ''
  }

  function nextPollDelay(phase?: UpdatePhase): number {
    return phase === 'downloading' ? DOWNLOAD_POLL_MS : STATUS_POLL_MS
  }

  function scheduleStatus(delay = STATUS_POLL_MS): void {
    clearStatusTimer()
    statusTimer = window.setTimeout(() => {
      void pollStatus()
    }, delay)
  }

  async function pollStatus(): Promise<void> {
    try {
      const next = await updateApi.status()
      statusFailures = 0
      updateSpeedFallback(next)
      status.value = next

      if (next.phase === 'error') {
        applying.value = false
        if (check.value?.latest && check.value.latest.tag === next.tag) {
          check.value = {
            ...check.value,
            latest: {
              ...check.value.latest,
              downloaded_bytes: next.received,
            },
          }
        }
        toast.error('更新失败', next.error || '更新过程中出现错误')
        return
      }
      if (next.phase === 'restarting' || (next.phase === 'idle' && applying.value)) {
        beginWaiting(next.tag)
        return
      }
      if (ACTIVE_PHASES.includes(next.phase)) {
        scheduleStatus(nextPollDelay(next.phase))
        return
      }
      applying.value = false
    } catch {
      statusFailures += 1
      if (statusFailures >= MAX_STATUS_FAILURES) {
        beginWaiting(status.value?.tag || check.value?.latest?.tag || '')
        return
      }
      scheduleStatus(nextPollDelay(status.value?.phase))
    }
  }

  /**
   * 更新阶段的最终可观察状态是 restarting；之后管理端会短暂不可达。
   * 轮询公开的 /health，直到看到目标 Release tag，再自动刷新页面。
   */
  function beginWaiting(tag: string): void {
    if (waiting.value) return
    const targetTag = tag || check.value?.latest?.tag || ''
    if (!targetTag) {
      applying.value = false
      waitError.value = '无法确定更新目标，请刷新页面后重试'
      return
    }

    clearStatusTimer()
    clearHealthTimer()
    waiting.value = true
    applying.value = true
    waitError.value = ''

    const targetVersion = check.value?.latest?.tag === targetTag ? check.value.latest.version : ''
    const deadline = Date.now() + RESTART_TIMEOUT_MS

    const pollHealth = async (): Promise<void> => {
      if (!waiting.value) return
      try {
        const response = await fetch('/api/v1/health', { cache: 'no-store' })
        if (response.ok) {
          const payload = (await response.json()) as {
            data?: { version?: string; release?: string }
          }
          const release = payload.data?.release ?? ''
          const version = payload.data?.version ?? ''
          const matches = release
            ? release === targetTag
            : targetVersion !== '' && version === targetVersion
          if (matches) {
            finishWaiting(targetTag)
            return
          }
        }
      } catch {
        // 重启窗口内连接会被拒绝，继续等待即可。
      }
      if (Date.now() >= deadline) {
        waiting.value = false
        applying.value = false
        status.value = null
        waitError.value = '服务未在预期时间内恢复，请手动刷新页面或检查服务日志'
        return
      }
      healthTimer = window.setTimeout(() => {
        void pollHealth()
      }, HEALTH_POLL_MS)
    }

    void pollHealth()
  }

  function finishWaiting(tag: string): void {
    clearHealthTimer()
    clearStatusTimer()
    waiting.value = false
    applying.value = false
    waitError.value = ''
    status.value = null
    check.value = null
    initialized = false
    toast.success('更新完成', `已更新到 ${tag}，页面即将刷新`)
    clearReloadTimer()
    reloadTimer = window.setTimeout(() => {
      window.location.reload()
    }, 1200)
  }

  function reloadPage(): void {
    window.location.reload()
  }

  function clearWaitError(): void {
    waitError.value = ''
  }

  onScopeDispose(() => {
    clearStatusTimer()
    clearHealthTimer()
    clearReloadTimer()
  })

  return {
    check,
    checkError,
    checking,
    status,
    applying,
    waiting,
    waitError,
    active,
    updating,
    percent,
    speed,
    resumed,
    resumedFrom,
    cachedBytes,
    phaseLabel,
    initialize,
    checkNow,
    apply,
    reloadPage,
    clearWaitError,
  }
})
