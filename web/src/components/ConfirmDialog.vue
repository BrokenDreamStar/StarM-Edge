<script setup lang="ts">
import { onMounted, useTemplateRef, watch } from 'vue'
import { X } from 'lucide-vue-next'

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
    id: 'starm-confirm-dialog',
  },
)

const emit = defineEmits<{ (event: 'close'): void }>()

const dialog = useTemplateRef<HTMLDialogElement>('dialog')
const titleId = `${props.id}-title`

function sync(open: boolean): void {
  const element = dialog.value
  if (!element) return
  if (open) {
    if (!element.open) element.showModal()
    return
  }
  if (element.open) element.close()
}

watch(
  () => props.open,
  (open) => sync(open),
  { flush: 'post' },
)

onMounted(() => sync(props.open))

function onCancel(event: Event): void {
  event.preventDefault()
  emit('close')
}

function onNativeClose(): void {
  if (props.open) emit('close')
}
</script>

<template>
  <dialog
    :id="props.id"
    ref="dialog"
    class="modal"
    :aria-labelledby="titleId"
    @cancel="onCancel"
    @close="onNativeClose"
  >
    <div class="modal-box p-0" :class="panelClass">
      <header class="flex items-start justify-between gap-4 px-5 py-4">
        <div class="min-w-0">
          <p v-if="eyebrow" class="mb-1 text-[11px] font-medium text-base-content/50">
            {{ eyebrow }}
          </p>
          <h2 :id="titleId" class="text-base font-semibold tracking-tight">{{ title }}</h2>
          <p v-if="subtitle" class="mt-1 text-xs text-base-content/55">{{ subtitle }}</p>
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

      <div class="px-5 py-5">
        <slot />
      </div>

      <footer
        v-if="$slots.footer"
        class="flex items-center justify-end gap-2 border-t border-base-300 bg-base-200/40 px-5 py-3.5"
      >
        <slot name="footer" />
      </footer>
    </div>

    <form method="dialog" class="modal-backdrop" @submit.prevent="emit('close')">
      <button>关闭</button>
    </form>
  </dialog>
</template>
