import { ref } from 'vue'
import type { Ref } from 'vue'

/**
 * 列表状态的可复用部分：数据、加载态、错误态与本地增删。
 * 各领域 store 在其之上叠加具体动作。
 */
export function useListState<T extends { id: number }>(fetcher: () => Promise<T[]>) {
  const items = ref([]) as Ref<T[]>
  const loading = ref(false)
  const error = ref('')
  const loaded = ref(false)

  async function refresh(): Promise<void> {
    if (loading.value) return
    loading.value = true
    error.value = ''
    try {
      items.value = await fetcher()
      loaded.value = true
    } catch (err) {
      error.value = err instanceof Error ? err.message : '加载失败'
    } finally {
      loading.value = false
    }
  }

  /** 仅在尚未加载时请求，供外壳导航徽标等场景复用。 */
  async function ensureLoaded(): Promise<void> {
    if (loaded.value || loading.value) return
    await refresh()
  }

  function upsert(item: T): void {
    const index = items.value.findIndex((row) => row.id === item.id)
    if (index >= 0) {
      const next = items.value.slice()
      next[index] = item
      items.value = next
    } else {
      items.value = [...items.value, item]
    }
  }

  function drop(id: number): void {
    items.value = items.value.filter((row) => row.id !== id)
  }

  function reset(): void {
    items.value = []
    loaded.value = false
    error.value = ''
  }

  return { items, loading, error, loaded, refresh, ensureLoaded, upsert, drop, reset }
}
