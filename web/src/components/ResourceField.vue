<script setup lang="ts">
defineProps<{
  label: string
}>()
</script>

<template>
  <div class="col-span-2 min-w-0 xl:col-span-1">
    <p class="mb-1 text-[10px] font-medium text-base-content/45 xl:hidden">{{ label }}</p>
    <slot />
  </div>
</template>
