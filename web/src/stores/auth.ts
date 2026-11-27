import { defineStore } from 'pinia'
import { computed, ref } from 'vue'
import { authApi } from '../api/endpoints'
import {
  ApiError,
  readToken,
  tokenExpiredLocally,
  writeExpiresAt,
  writeToken,
} from '../api/client'
import type { LoginPayload } from '../api/types'

export const useAuthStore = defineStore('auth', () => {
  const token = ref<string | null>(readToken())
  const username = ref('')
  const expiresAt = ref('')
  const initialized = ref<boolean | null>(null)
  const pending = ref(false)
  const error = ref('')

  let statusPromise: Promise<void> | null = null
  let profileLoaded = false

  const isAuthenticated = computed(() => Boolean(token.value))
  const hasSession = computed(() => Boolean(token.value) && !tokenExpiredLocally())

  function applySession(result: LoginPayload): void {
    token.value = result.token
    username.value = result.username
    expiresAt.value = result.expires_at
    writeToken(result.token)
    writeExpiresAt(result.expires_at)
    profileLoaded = true
  }

  /** 读取一次初始化状态；未初始化时前台会强制进入向导。 */
  async function ensureStatus(force = false): Promise<void> {
    if (!force && initialized.value !== null) return
    if (!force && statusPromise) return statusPromise
    statusPromise = authApi
      .status()
      .then((state) => {
        initialized.value = state.initialized
      })
      .catch(() => {
        // 服务不可达时先按已初始化处理，让登录页展示真实错误。
        initialized.value = true
      })
      .finally(() => {
        statusPromise = null
      })
    return statusPromise
  }

  async function setup(name: string, password: string): Promise<boolean> {
    pending.value = true
    error.value = ''
    try {
      const result = await authApi.setup(name, password)
      initialized.value = true
      applySession(result)
      return true
    } catch (err) {
      if (err instanceof ApiError && err.status === 409) {
        initialized.value = true
      }
      error.value = err instanceof Error ? err.message : '初始化失败'
      return false
    } finally {
      pending.value = false
    }
  }

  async function login(name: string, password: string): Promise<boolean> {
    pending.value = true
    error.value = ''
    try {
      const result = await authApi.login(name, password)
      initialized.value = true
      applySession(result)
      return true
    } catch (err) {
      if (err instanceof ApiError && err.status === 409) {
        initialized.value = false
      }
      error.value = err instanceof Error ? err.message : '登录失败'
      return false
    } finally {
      pending.value = false
    }
  }

  /** 刷新页面后用 /auth/me 恢复用户名与到期时间。 */
  async function ensureProfile(): Promise<void> {
    if (profileLoaded || !token.value) return
    try {
      const profile = await authApi.me()
      username.value = profile.username
      expiresAt.value = profile.expires_at
      writeExpiresAt(profile.expires_at)
      profileLoaded = true
    } catch (err) {
      if (err instanceof ApiError && err.status === 401) {
        logout()
      }
    }
  }

  async function rename(nextUsername: string, current: string): Promise<string | null> {
    try {
      const result = await authApi.rename(nextUsername, current)
      applySession(result)
      return null
    } catch (err) {
      return err instanceof Error ? err.message : '用户名修改失败'
    }
  }

  async function changePassword(current: string, next: string): Promise<string | null> {
    try {
      const result = await authApi.changePassword(current, next)
      token.value = result.token
      expiresAt.value = result.expires_at
      writeToken(result.token)
      writeExpiresAt(result.expires_at)
      return null
    } catch (err) {
      return err instanceof Error ? err.message : '密码修改失败'
    }
  }

  async function revokeAll(): Promise<string | null> {
    try {
      await authApi.logoutAll()
      return null
    } catch (err) {
      return err instanceof Error ? err.message : '退出所有设备失败'
    }
  }

  function logout(): void {
    token.value = null
    username.value = ''
    expiresAt.value = ''
    profileLoaded = false
    writeToken(null)
  }

  return {
    token,
    username,
    expiresAt,
    initialized,
    pending,
    error,
    isAuthenticated,
    hasSession,
    ensureStatus,
    ensureProfile,
    setup,
    login,
    rename,
    changePassword,
    revokeAll,
    logout,
  }
})
