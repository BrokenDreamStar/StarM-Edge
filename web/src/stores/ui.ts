import { defineStore } from 'pinia'
import { ref } from 'vue'

const STORAGE_KEY = 'starm-edge.sidebar-collapsed'

function initialCollapsed(): boolean {
  try {
    return window.localStorage.getItem(STORAGE_KEY) === '1'
  } catch {
    return false
  }
}

export const useUiStore = defineStore('ui', () => {
  // 仅作用于 lg 及以上；移动端仍是完整标签的抽屉导航。
  const sidebarCollapsed = ref(initialCollapsed())

  function setSidebarCollapsed(value: boolean): void {
    sidebarCollapsed.value = value
    try {
      window.localStorage.setItem(STORAGE_KEY, value ? '1' : '0')
    } catch {
      /* 忽略隐私模式错误 */
    }
  }

  function toggleSidebar(): void {
    setSidebarCollapsed(!sidebarCollapsed.value)
  }

  return { sidebarCollapsed, setSidebarCollapsed, toggleSidebar }
})
