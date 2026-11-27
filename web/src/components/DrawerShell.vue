<script setup lang="ts">
import { X } from 'lucide-vue-next'
import { onBeforeUnmount, watch } from 'vue'

const props = withDefaults(
  defineProps<{
    open: boolean
    title: string
    subtitle?: string
    eyebrow?: string
    panelClass?: string
    id?: string
  }>(),
  {
    subtitle: '',
    eyebrow: '',
    panelClass: 'max-w-lg',
    id: 'starm-edit-drawer',
  },
)

const emit = defineEmits<{ (event: 'close'): void }>()

function onToggle(event: Event): void {
  const target = event.target as HTMLInputElement
  if (!target.checked) emit('close')
}

function onKeydown(event: KeyboardEvent): void {
  if (event.key === 'Escape' && props.open) emit('close')
}

watch(
  () => props.open,
  (open) => {
    if (open) {
      window.addEventListener('keydown', onKeydown)
    } else {
      window.removeEventListener('keydown', onKeydown)
    }
  },
  { immediate: true },
)

onBeforeUnmount(() => {
  window.removeEventListener('keydown', onKeydown)
})
</script>

<template>
  <div class="drawer drawer-end" :class="{ 'drawer-panel-active': open }">
    <input
      :id="props.id"
      type="checkbox"
      class="drawer-toggle"
      :checked="open"
      @change="onToggle"
    />
    <div class="drawer-side z-50!">
      <label class="drawer-overlay" aria-label="关闭面板" @click.prevent="emit('close')"></label>
      <section
        class="relative z-10 flex h-full w-full flex-col border-l border-base-300 bg-base-100"
        :class="panelClass"
      >
        <header class="flex items-start justify-between gap-4 border-b border-base-300 px-5 py-4">
          <div class="min-w-0">
            <p v-if="eyebrow" class="mb-1 text-[11px] font-medium text-base-content/50">
              {{ eyebrow }}
            </p>
            <h2 class="truncate text-base font-semibold tracking-tight">{{ title }}</h2>
            <p v-if="subtitle" class="mono mt-1 truncate text-xs text-base-content/55">
              {{ subtitle }}
            </p>
          </div>
          <button
            type="button"
            class="btn btn-ghost btn-sm btn-square shrink-0 text-base-content/50"
            aria-label="关闭"
            @click="emit('close')"
          >
            <X class="size-4" />
          </button>
        </header>

        <div class="min-h-0 flex-1 overflow-y-auto px-5 py-5">
          <slot />
        </div>

        <footer
          v-if="$slots.footer"
          class="flex items-center justify-end gap-2 border-t border-base-300 bg-base-200/40 px-5 py-3.5"
        >
          <slot name="footer" />
        </footer>
      </section>
    </div>
  </div>
</template>
