<script setup lang="ts">
interface ListColumn {
  label: string
  align?: 'center'
}

defineProps<{
  label: string
  columns: ListColumn[]
  /** 桌面端列宽模板，写入 CSS 变量供行复用。 */
  grid: string
}>()
</script>

<template>
  <section
    class="overflow-hidden rounded-box border border-base-300 bg-base-100"
    :aria-label="label"
    :style="{ '--starm-list-grid': grid }"
  >
    <div
      class="hidden border-b border-base-300 bg-base-200/35 px-4 py-2 xl:grid xl:grid-cols-[var(--starm-list-grid)] xl:items-center xl:gap-x-5"
    >
      <span
        v-for="(column, index) in columns"
        :key="`${column.label}-${index}`"
        class="text-[10.5px] font-medium tracking-wide text-base-content/45"
        :class="column.align === 'center' ? 'text-center' : ''"
      >
        {{ column.label }}
      </span>
    </div>

    <ul class="divide-y divide-base-300">
      <slot />
    </ul>
  </section>
</template>
