<template>
  <div
    class="col-start-2 row-start-1 flex shrink-0 items-center justify-end justify-self-end gap-0.5 xl:contents"
  >
    <div
      v-if="$slots.switch"
      class="flex shrink-0 items-center justify-end xl:col-start-[-3] xl:col-end-[-2] xl:row-start-1 xl:justify-self-center"
    >
      <slot name="switch" />
    </div>
    <div
      class="flex shrink-0 items-center justify-end gap-0.5 xl:col-start-[-2] xl:col-end-[-1] xl:row-start-1 xl:justify-self-center"
    >
      <slot />
    </div>
  </div>
</template>
