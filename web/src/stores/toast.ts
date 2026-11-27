import { defineStore } from 'pinia'
import { ref } from 'vue'

export type ToastTone = 'success' | 'error' | 'warning' | 'info'

export interface Toast {
  id: number
  tone: ToastTone
  title: string
  detail?: string
}

let seed = 0

export const useToastStore = defineStore('toast', () => {
  const toasts = ref<Toast[]>([])

  function push(tone: ToastTone, title: string, detail?: string): number {
    seed += 1
    const id = seed
    toasts.value = [...toasts.value, { id, tone, title, detail }]
    window.setTimeout(() => dismiss(id), tone === 'error' ? 6000 : 3600)
    return id
  }

  function dismiss(id: number): void {
    toasts.value = toasts.value.filter((toast) => toast.id !== id)
  }

  const success = (title: string, detail?: string) => push('success', title, detail)
  const error = (title: string, detail?: string) => push('error', title, detail)
  const warning = (title: string, detail?: string) => push('warning', title, detail)
  const info = (title: string, detail?: string) => push('info', title, detail)

  return { toasts, push, dismiss, success, error, warning, info }
})
