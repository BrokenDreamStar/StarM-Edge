import { defineStore } from 'pinia'
import { computed, onScopeDispose, ref } from 'vue'

const STORAGE_KEY = 'starm-edge.theme'

/** 主题配色过渡时长，与 `--motion-spring` 的响应时间保持一致。 */
const TRANSITION_MS = 320

export type ThemeName = 'starm' | 'starm-dark'

/** 外观偏好：显式选定浅色或深色，也可以跟随设备外观实时切换。 */
export type ThemePreference = ThemeName | 'system'

const systemScheme = window.matchMedia('(prefers-color-scheme: dark)')

let fadeTimer: number | undefined

function systemPrefersDark(): boolean {
  return systemScheme.matches
}

function prefersReducedMotion(): boolean {
  try {
    return window.matchMedia('(prefers-reduced-motion: reduce)').matches
  } catch {
    return false
  }
}

/** 把外观偏好解析为当前实际生效的主题名。 */
function resolveTheme(preference: ThemePreference): ThemeName {
  if (preference === 'system') return systemPrefersDark() ? 'starm-dark' : 'starm'
  return preference
}

function initialPreference(): ThemePreference {
  try {
    const saved = window.localStorage.getItem(STORAGE_KEY)
    if (saved === 'starm' || saved === 'starm-dark' || saved === 'system') return saved
    // 旧版浅色主题名，迁移到新的浅色主题。
    if (saved === 'starm-day') return 'starm'
  } catch {
    /* 忽略隐私模式错误 */
  }
  // 未选择过时跟随设备外观，选择之后以保存的偏好为准。
  return 'system'
}

function applyTheme(name: ThemeName): void {
  document.documentElement.setAttribute('data-theme', name)
}

function persistPreference(preference: ThemePreference): void {
  try {
    window.localStorage.setItem(STORAGE_KEY, preference)
  } catch {
    /* 忽略隐私模式错误 */
  }
}

/**
 * 临时打开全局颜色过渡后写入主题。所有使用主题色的元素在同一时刻
 * 开始、同一时刻结束，选中态与状态卡不会因位置不同而滞后。
 */
function transitionTo(update: () => void): void {
  if (prefersReducedMotion()) {
    update()
    return
  }

  const root = document.documentElement
  window.clearTimeout(fadeTimer)
  root.classList.add('theme-fading')
  // 先让浏览器记录旧配色，再写入新主题，颜色过渡才会生效。
  void root.offsetWidth
  update()
  fadeTimer = window.setTimeout(() => {
    root.classList.remove('theme-fading')
    fadeTimer = undefined
  }, TRANSITION_MS + 40)
}

export const useThemeStore = defineStore('theme', () => {
  const preference = ref<ThemePreference>(initialPreference())
  const theme = ref<ThemeName>(resolveTheme(preference.value))

  const isDark = computed(() => theme.value === 'starm-dark')

  function apply(): void {
    theme.value = resolveTheme(preference.value)
    applyTheme(theme.value)
  }

  function set(next: ThemePreference): void {
    const resolved = resolveTheme(next)
    if (next === preference.value && resolved === theme.value) return

    // 偏好变化但生效配色没变（如显式深色切到跟随系统的深色）时无需颜色过渡。
    if (resolved === theme.value) {
      preference.value = next
      persistPreference(next)
      return
    }

    transitionTo(() => {
      preference.value = next
      theme.value = resolved
      persistPreference(next)
      applyTheme(resolved)
    })
  }

  function toggle(): void {
    set(isDark.value ? 'starm' : 'starm-dark')
  }

  /** 跟随系统时，设备外观变化需要实时反映到界面。 */
  function onSystemSchemeChange(): void {
    if (preference.value !== 'system') return
    const resolved = resolveTheme('system')
    if (resolved === theme.value) return
    transitionTo(() => {
      theme.value = resolved
      applyTheme(resolved)
    })
  }

  systemScheme.addEventListener('change', onSystemSchemeChange)
  onScopeDispose(() => {
    systemScheme.removeEventListener('change', onSystemSchemeChange)
  })

  apply()

  return { preference, theme, isDark, set, toggle, apply }
})
