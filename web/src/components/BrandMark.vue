<script setup lang="ts">
withDefaults(
  defineProps<{
    size?: number
    wordmark?: boolean
    subtitle?: string
  }>(),
  {
    size: 26,
    wordmark: false,
    subtitle: '',
  },
)

// 黄金分割几何，与 web/public/favicon.svg 同源（1000 单位画布）：
// 圆角 = 1000/φ³ ≈ 236.07；图形外接框 = 1000/φ；星外径 = 1000/φ⁴；
// 星内径 = 外径/φ²（黄金五角星）；射线起点 = 1000/φ³；线宽 = 1000/(2φ⁵)。
const PHI = (1 + Math.sqrt(5)) / 2
const VIEW = 1000
const CENTER = VIEW / 2
const TILE_RADIUS = VIEW / PHI ** 3
const STROKE = VIEW / (2 * PHI ** 5)
const STAR_OUTER = VIEW / PHI ** 4
const STAR_INNER = STAR_OUTER / PHI ** 2
const RAY_START = VIEW / PHI ** 3
const RAY_END = VIEW / (2 * PHI) - STROKE / 2
// 星芒与射线整体放大 10%，方块底尺寸保持不变
const GLYPH_SCALE = 1.1

type Point = [number, number]

function polar(radius: number, degrees: number): Point {
  const angle = (degrees * Math.PI) / 180
  return [CENTER + radius * Math.cos(angle), CENTER + radius * Math.sin(angle)]
}

function vertex([x, y]: Point): string {
  return `${x.toFixed(2)} ${y.toFixed(2)}`
}

const starPoints: Point[] = []
for (let k = 0; k < 5; k += 1) {
  starPoints.push(polar(STAR_OUTER, -90 + 72 * k))
  starPoints.push(polar(STAR_INNER, -90 + 36 + 72 * k))
}
const starPath = `M ${starPoints.map(vertex).join(' L ')} Z`

const rayPath = [0, 45, 90, 135, 180, 225, 270, 315]
  .map((angle) => {
    const [x1, y1] = polar(RAY_START, angle)
    const [x2, y2] = polar(RAY_END, angle)
    return `M ${vertex([x1, y1])} L ${vertex([x2, y2])}`
  })
  .join(' ')
</script>

<template>
  <div class="flex min-w-0 items-center gap-2.5">
    <svg
      :width="size"
      :height="size"
      viewBox="0 0 1000 1000"
      class="shrink-0"
      aria-hidden="true"
    >
      <rect width="1000" height="1000" :rx="TILE_RADIUS" fill="#4EA1FF" />
      <g
        :transform="`translate(${CENTER} ${CENTER}) scale(${GLYPH_SCALE}) translate(-${CENTER} -${CENTER})`"
        fill="none"
        stroke="#FFFFFF"
        :stroke-width="STROKE"
        stroke-linecap="round"
        stroke-linejoin="round"
      >
        <path :d="starPath" fill="#FFFFFF" />
        <path :d="rayPath" />
      </g>
    </svg>

    <span v-if="wordmark" class="min-w-0 leading-none">
      <span class="mono block truncate text-[15px] font-semibold tracking-tight">
        StarM-Edge
      </span>
      <span v-if="subtitle" class="mt-1 block truncate text-[11px] text-base-content/55">
        {{ subtitle }}
      </span>
    </span>
  </div>
</template>
