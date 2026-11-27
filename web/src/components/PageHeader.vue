<script setup lang="ts">
import { computed } from 'vue'

const props = withDefaults(
  defineProps<{
    title: string
    subtitle?: string
    size?: 'default' | 'large'
  }>(),
  {
    subtitle: '',
    size: 'default',
  },
)

const isLarge = computed(() => props.size === 'large')
</script>

<template>
  <header
    class="flex flex-wrap justify-between gap-x-4 gap-y-3"
    :class="isLarge ? 'mb-8 items-start' : 'mb-5 items-end'"
  >
    <div class="min-w-0">
      <h1
        class="font-semibold tracking-tight text-base-content"
        :class="isLarge ? 'text-[32px] leading-[1.12] sm:text-[38px]' : 'text-xl'"
      >
        {{ title }}
      </h1>
      <p
        v-if="subtitle"
        :class="
          isLarge
            ? 'mt-2.5 text-[14px] leading-relaxed text-base-content/55 sm:text-[15px]'
            : 'mt-1 text-[13px] leading-relaxed text-base-content/50'
        "
      >
        {{ subtitle }}
      </p>
    </div>

    <div class="flex items-center gap-2.5">
      <slot name="actions" />
    </div>
  </header>
</template>
