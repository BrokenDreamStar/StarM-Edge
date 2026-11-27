<script setup lang="ts">
import type { ThemeName } from '../stores/theme'

defineProps<{ layers: ThemeName[] }>()

/**
 * 单层铺满整块；「跟随系统」展示两套主题各自的左半部分：
 * 浅色层裁掉右半，深色层整体右移半格后再裁掉右半，两半都从侧栏开始。
 */
function layerClass(layers: number, index: number): string {
  if (layers === 1) return 'inset-0'
  return index === 0
    ? 'inset-0 [clip-path:inset(0_50%_0_0)]'
    : 'inset-y-0 left-1/2 w-full [clip-path:inset(0_50%_0_0)]'
}
</script>

<template>
  <span class="relative block aspect-[16/9] w-full bg-base-200" aria-hidden="true">
    <svg
      v-for="(layer, index) in layers"
      :key="layer"
      :data-theme="layer"
      viewBox="0 0 160 90"
      class="absolute h-full w-full"
      :class="layerClass(layers.length, index)"
      focusable="false"
    >
      <rect width="160" height="90" class="fill-base-200" />
      <rect x="8" y="8" width="23" height="74" rx="3" class="fill-base-100/70" />
      <rect x="14" y="14" width="11" height="5" rx="2.5" class="fill-base-content/15" />
      <rect x="14" y="24" width="11" height="5" rx="2.5" class="fill-primary/60" />
      <rect x="14" y="34" width="11" height="5" rx="2.5" class="fill-base-content/10" />
      <rect x="39" y="8" width="113" height="74" rx="3" class="fill-base-100" />
    </svg>
  </span>
</template>
