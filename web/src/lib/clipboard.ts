import { useClipboard } from '@vueuse/core'
import { useToastStore } from '../stores/toast'

/** 复制到剪贴板并给出统一反馈。 */
export function useCopy() {
  const toast = useToastStore()
  const { copy, isSupported } = useClipboard()

  async function copyText(text: string, label = '内容'): Promise<void> {
    if (!isSupported.value) {
      toast.warning('当前浏览器不支持剪贴板写入')
      return
    }
    try {
      await copy(text)
      toast.success(`${label}已复制到剪贴板`)
    } catch {
      toast.error('复制失败', '请手动选中内容后复制')
    }
  }

  return { copyText }
}
