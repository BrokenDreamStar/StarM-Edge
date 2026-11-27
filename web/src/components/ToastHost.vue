<script setup lang="ts">
import { CircleAlert, CircleCheck, Info, TriangleAlert, X } from 'lucide-vue-next'
import { storeToRefs } from 'pinia'
import { useToastStore, type ToastTone } from '../stores/toast'

const toast = useToastStore()
const { toasts } = storeToRefs(toast)

const toneClass: Record<ToastTone, string> = {
  success: 'alert-success',
  error: 'alert-error',
  warning: 'alert-warning',
  info: 'alert-info',
}

const toneIconClass: Record<ToastTone, string> = {
  success: 'text-success',
  error: 'text-error',
  warning: 'text-warning',
  info: 'text-info',
}

const toneIcon: Record<ToastTone, unknown> = {
  success: CircleCheck,
  error: CircleAlert,
  warning: TriangleAlert,
  info: Info,
}
</script>

<template>
  <div class="toast toast-end toast-top z-[70] mt-3">
    <div
      v-for="item in toasts"
      :key="item.id"
      role="alert"
      class="alert alert-soft w-[min(24rem,calc(100vw-2rem))] items-start border-base-300 text-base-content shadow-lg"
      :class="toneClass[item.tone]"
    >
      <component
        :is="toneIcon[item.tone]"
        class="mt-0.5 size-4 shrink-0"
        :class="toneIconClass[item.tone]"
      />
      <div class="min-w-0 flex-1">
        <p class="text-sm font-medium leading-snug">{{ item.title }}</p>
        <p v-if="item.detail" class="mt-0.5 text-xs leading-relaxed opacity-80">{{ item.detail }}</p>
      </div>
      <button
        type="button"
        class="btn btn-ghost btn-xs btn-square shrink-0"
        aria-label="关闭提示"
        @click="toast.dismiss(item.id)"
      >
        <X class="size-3.5" />
      </button>
    </div>
  </div>
</template>
