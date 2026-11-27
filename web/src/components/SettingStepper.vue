<script setup lang="ts">
import { computed } from 'vue'
import { Minus, Plus } from 'lucide-vue-next'

const props = withDefaults(
  defineProps<{
    unit: string
    min: number
    max: number
    step?: number
    inputLabel: string
    decreaseLabel: string
    increaseLabel: string
  }>(),
  { step: 1 },
)

const model = defineModel<string>({ required: true })
const emit = defineEmits<{
  (event: 'adjust'): void
  (event: 'commit'): void
}>()

const value = computed(() => {
  const raw = model.value.trim()
  if (!raw) return null
  const parsed = Number(raw)
  return Number.isInteger(parsed) ? parsed : null
})

const maxLength = computed(() => String(props.max).length)
const canDecrease = computed(() => value.value !== null && value.value > props.min)
const canIncrease = computed(() => value.value !== null && value.value < props.max)

function adjust(delta: number): void {
  const current = value.value
  if (current === null) return
  const next = Math.min(props.max, Math.max(props.min, current + delta * props.step))
  if (next === current) return
  model.value = String(next)
  emit('adjust')
}

function commit(): void {
  if (value.value !== null) model.value = String(value.value)
  emit('commit')
}
</script>

<template>
  <div class="join segmented h-8 w-28 border-base-content" role="group" :aria-label="inputLabel">
    <button
      type="button"
      class="btn btn-ghost btn-sm join-item h-full w-6 px-0"
      :aria-label="decreaseLabel"
      :disabled="!canDecrease"
      @click="adjust(-1)"
    >
      <Minus class="size-3.5" />
    </button>

    <label
      class="join-item flex h-full min-w-0 flex-1 cursor-text items-center justify-center gap-0.5 border-x border-base-300 px-1"
    >
      <input
        v-model="model"
        type="text"
        inputmode="numeric"
        pattern="[0-9]*"
        autocomplete="off"
        spellcheck="false"
        class="mono shrink-0 border-0 bg-transparent p-0 text-right text-[12px] font-semibold leading-none"
        :style="{ width: `${maxLength}ch` }"
        :maxlength="maxLength"
        :aria-label="inputLabel"
        @blur="commit"
        @keydown.enter.prevent="commit"
      />
      <span class="shrink-0 text-[10px] leading-none text-base-content/55">{{ unit }}</span>
    </label>

    <button
      type="button"
      class="btn btn-ghost btn-sm join-item h-full w-6 px-0"
      :aria-label="increaseLabel"
      :disabled="!canIncrease"
      @click="adjust(1)"
    >
      <Plus class="size-3.5" />
    </button>
  </div>
</template>
