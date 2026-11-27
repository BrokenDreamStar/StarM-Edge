import { defineStore } from 'pinia'
import { ref } from 'vue'
import { securityApi } from '../api/endpoints'
import type { SecuritySettingsInput, SecuritySettingsState } from '../api/types'

export const useSecurityStore = defineStore('security', () => {
  const settings = ref<SecuritySettingsState | null>(null)
  const loading = ref(false)
  const saving = ref(false)
  const error = ref('')

  async function load(force = false): Promise<void> {
    if (loading.value) return
    if (settings.value && !force) return
    loading.value = true
    error.value = ''
    try {
      settings.value = await securityApi.get()
    } catch (err) {
      error.value = err instanceof Error ? err.message : '读取安全策略失败'
    } finally {
      loading.value = false
    }
  }

  async function save(input: SecuritySettingsInput): Promise<string | null> {
    saving.value = true
    try {
      settings.value = await securityApi.update(input)
      error.value = ''
      return null
    } catch (err) {
      const message = err instanceof Error ? err.message : '保存安全策略失败'
      error.value = message
      return message
    } finally {
      saving.value = false
    }
  }

  async function changeAdminPort(port: number): Promise<string | null> {
    saving.value = true
    try {
      const admin = await securityApi.updateAdminPort(port)
      if (settings.value) settings.value = { ...settings.value, admin }
      error.value = ''
      return null
    } catch (err) {
      const message = err instanceof Error ? err.message : '修改项目端口失败'
      error.value = message
      return message
    } finally {
      saving.value = false
    }
  }

  return { settings, loading, saving, error, load, save, changeAdminPort }
})
