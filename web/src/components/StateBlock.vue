<script setup lang="ts">
import { CircleAlert, Inbox } from 'lucide-vue-next'

withDefaults(
  defineProps<{
    state: 'loading' | 'empty' | 'error'
    title?: string
    description?: string
    compact?: boolean
  }>(),
  {
    title: '',
    description: '',
    compact: false,
  },
)
</script>

<template>
  <div
    class="flex flex-col items-center justify-center rounded-box border border-dashed border-base-300 text-center"
    :class="compact ? 'gap-2 px-6 py-8' : 'gap-2.5 px-6 py-14'"
  >
    <span
      v-if="state === 'error'"
      class="grid size-9 place-items-center rounded-full bg-error/10 text-error"
    >
      <CircleAlert class="size-4" />
    </span>
    <span
      v-else-if="state === 'empty'"
      class="grid size-9 place-items-center rounded-full bg-base-200 text-base-content/55"
    >
      <Inbox class="size-4" />
    </span>
    <span v-else class="loading loading-spinner loading-sm text-primary"></span>

    <p class="mt-1 text-sm font-medium text-base-content/80">
      {{ title || (state === 'loading' ? '正在加载' : state === 'error' ? '加载失败' : '暂无数据') }}
    </p>
    <p v-if="description" class="max-w-md text-xs leading-relaxed text-base-content/55">
      {{ description }}
    </p>
    <div v-if="$slots.default" class="mt-3">
      <slot />
    </div>
  </div>
</template>
