<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { RouterLink, RouterView, useRoute, useRouter } from 'vue-router'
import { storeToRefs } from 'pinia'
import { Menu, Moon, PanelLeftClose, PanelLeftOpen, Sun } from 'lucide-vue-next'
import BrandMark from '../components/BrandMark.vue'
import ToastHost from '../components/ToastHost.vue'
import { NAV_ITEMS } from '../router/nav'
import { useAuthStore } from '../stores/auth'
import { useEventsStore } from '../stores/events'
import { useSystemStore } from '../stores/system'
import { useThemeStore } from '../stores/theme'
import { useUiStore } from '../stores/ui'
import { UNAUTHORIZED_EVENT } from '../api/client'

const route = useRoute()
const router = useRouter()
const auth = useAuthStore()
const liveEvents = useEventsStore()
const system = useSystemStore()
const theme = useThemeStore()
const ui = useUiStore()

const { isDark } = storeToRefs(theme)
const { sidebarCollapsed } = storeToRefs(ui)

const groups = computed(() => {
  const map = new Map<string, typeof NAV_ITEMS>()
  for (const item of NAV_ITEMS) {
    if (item.footer) continue
    const bucket = map.get(item.group) ?? []
    bucket.push(item)
    map.set(item.group, bucket)
  }
  return Array.from(map.entries())
})

const footerItems = computed(() => NAV_ITEMS.filter((item) => item.footer))

const navOpen = ref(false)

const desktopQuery = window.matchMedia('(min-width: 64rem)')
const isDesktop = ref(desktopQuery.matches)

interface RailTooltip {
  text: string
  top: number
  left: number
}

const railTooltip = ref<RailTooltip | null>(null)

function onNavToggle(event: Event): void {
  navOpen.value = (event.target as HTMLInputElement).checked
}

function showRailTooltip(event: Event, text: string): void {
  if (!sidebarCollapsed.value || !isDesktop.value) return
  const target = event.currentTarget as HTMLElement | null
  if (!target) return
  const rect = target.getBoundingClientRect()
  railTooltip.value = {
    text,
    top: Math.min(Math.max(rect.top + rect.height / 2, 28), window.innerHeight - 28),
    left: rect.right + 10,
  }
}

function hideRailTooltip(): void {
  railTooltip.value = null
}

function onDesktopChange(event: MediaQueryListEvent): void {
  isDesktop.value = event.matches
  if (event.matches) {
    navOpen.value = false
  } else {
    hideRailTooltip()
  }
}

watch(
  () => route.path,
  () => {
    navOpen.value = false
    hideRailTooltip()
  },
)

watch(sidebarCollapsed, () => {
  hideRailTooltip()
})

function isActive(path: string): boolean {
  return route.path === path
}

function handleUnauthorized(): void {
  auth.logout()
  system.disconnectLogs()
  liveEvents.disconnect()
  router.push('/login')
}

onMounted(() => {
  void auth.ensureProfile()
  window.addEventListener(UNAUTHORIZED_EVENT, handleUnauthorized)
  window.addEventListener('resize', hideRailTooltip)
  desktopQuery.addEventListener('change', onDesktopChange)
  void system.refreshStats()
  system.connectLogs()
  liveEvents.connect()
})

onBeforeUnmount(() => {
  system.disconnectLogs()
  liveEvents.disconnect()
  window.removeEventListener(UNAUTHORIZED_EVENT, handleUnauthorized)
  window.removeEventListener('resize', hideRailTooltip)
  desktopQuery.removeEventListener('change', onDesktopChange)
})
</script>

<template>
  <div class="drawer lg:drawer-open" :class="{ 'drawer-panel-active': navOpen }">
    <input
      id="starm-nav-drawer"
      type="checkbox"
      class="drawer-toggle"
      :checked="navOpen"
      @change="onNavToggle"
    />

    <div class="drawer-content flex min-h-screen flex-col bg-[var(--page-bg)]">
      <!-- 移动端顶栏 -->
      <header
        class="sticky top-0 z-30 flex items-center gap-2 border-b border-base-300 bg-[var(--page-bg)]/90 px-4 py-2.5 backdrop-blur-md lg:hidden"
      >
        <label
          for="starm-nav-drawer"
          class="btn btn-ghost btn-sm btn-square"
          aria-label="打开导航"
        >
          <Menu class="size-4.5" />
        </label>
        <BrandMark :size="24" wordmark />
        <div class="ml-auto">
          <button
            type="button"
            class="btn btn-ghost btn-sm btn-square text-base-content/55"
            :aria-label="isDark ? '切换到浅色主题' : '切换到深色主题'"
            @click="theme.toggle()"
          >
            <Sun v-if="isDark" class="size-4" />
            <Moon v-else class="size-4" />
          </button>
        </div>
      </header>

      <!-- 页面内容 -->
      <main class="flex-1 px-4 py-5 sm:px-6 lg:px-8 lg:py-7">
        <div class="mx-auto w-full max-w-[1560px]">
          <RouterView v-slot="{ Component }">
            <Transition name="page" mode="out-in">
              <component :is="Component" />
            </Transition>
          </RouterView>
        </div>
      </main>
    </div>

    <!-- 侧边导航：所有图标共用 40px 槽；折叠只改宽度，不改变图标坐标 -->
    <div class="drawer-side z-40">
      <label for="starm-nav-drawer" aria-label="关闭导航" class="drawer-overlay"></label>
      <aside
        id="starm-sidebar"
        class="flex h-full w-[224px] flex-col border-r border-base-300 bg-[var(--sidebar-bg)] p-3 transition-[width] duration-200 ease-out"
        :class="sidebarCollapsed ? 'lg:w-16' : 'lg:w-[224px]'"
        :data-sidebar-collapsed="sidebarCollapsed ? 'true' : 'false'"
      >
        <!-- 品牌：40px 图标槽，折叠时只隐藏文字 -->
        <div class="mb-1 flex h-10 shrink-0 items-center">
          <div class="grid size-10 shrink-0 place-items-center">
            <BrandMark :size="32" />
          </div>
          <span
            class="mono ml-0.5 min-w-0 truncate text-[15px] font-semibold tracking-tight"
            :class="sidebarCollapsed ? 'lg:hidden' : ''"
          >
            StarM-Edge
          </span>
        </div>

        <nav
          class="min-h-0 flex-1 overflow-y-auto pb-1"
          aria-label="主导航"
          @scroll="hideRailTooltip"
        >
          <div v-for="[group, items] in groups" :key="group || 'root'">
            <!-- 分组标题在两种状态下占用同样高度：折叠时文字淡出、分割线出现 -->
            <div v-if="group" class="relative h-7 overflow-hidden">
              <p
                class="pl-3 pt-2 text-[11px] font-medium tracking-wide text-base-content/50 transition-opacity"
                :class="sidebarCollapsed ? 'lg:opacity-0' : ''"
              >
                {{ group }}
              </p>
              <span
                class="pointer-events-none absolute inset-x-1 top-1/2 border-t border-base-300 opacity-0 transition-opacity"
                :class="sidebarCollapsed ? 'lg:opacity-100' : ''"
                aria-hidden="true"
              ></span>
            </div>

            <ul class="space-y-0.5">
              <li v-for="item in items" :key="item.path">
                <div
                  class="w-full"
                  @mouseenter="showRailTooltip($event, item.label)"
                  @mouseleave="hideRailTooltip"
                  @focusin="showRailTooltip($event, item.label)"
                  @focusout="hideRailTooltip"
                >
                  <RouterLink
                    :to="item.path"
                    class="group flex h-9 items-center overflow-hidden rounded-xl text-[13.5px] leading-5 transition-colors"
                    :class="
                      isActive(item.path)
                        ? 'bg-base-100 font-semibold text-base-content ring-1 ring-inset ring-base-300'
                        : 'font-normal text-base-content/65 hover:bg-base-200/80 hover:text-base-content'
                    "
                    :aria-label="item.label"
                    :aria-current="isActive(item.path) ? 'page' : undefined"
                  >
                    <span class="grid h-9 w-10 shrink-0 place-items-center">
                      <component
                        :is="item.icon"
                        class="size-4"
                        :class="
                          isActive(item.path)
                            ? 'text-primary'
                            : 'text-base-content/50 group-hover:text-base-content/65'
                        "
                      />
                    </span>
                    <span
                      class="min-w-0 flex-1 truncate"
                      :class="sidebarCollapsed ? 'lg:hidden' : ''"
                    >
                      {{ item.label }}
                    </span>
                  </RouterLink>
                </div>
              </li>
            </ul>
          </div>

          <!-- 日志/设置与上方分组之间：固定高度的分隔线，两种状态下占位一致 -->
          <div class="relative h-7">
            <span
              class="pointer-events-none absolute inset-x-1 top-1/2 border-t border-base-300"
              aria-hidden="true"
            ></span>
          </div>
          <ul class="space-y-0.5">
            <li v-for="item in footerItems" :key="item.path">
              <div
                class="w-full"
                @mouseenter="showRailTooltip($event, item.label)"
                @mouseleave="hideRailTooltip"
                @focusin="showRailTooltip($event, item.label)"
                @focusout="hideRailTooltip"
              >
                <RouterLink
                  :to="item.path"
                  class="group flex h-9 items-center overflow-hidden rounded-xl text-[13.5px] leading-5 transition-colors"
                  :class="
                    isActive(item.path)
                      ? 'bg-base-100 font-semibold text-base-content ring-1 ring-inset ring-base-300'
                      : 'font-normal text-base-content/65 hover:bg-base-200/80 hover:text-base-content'
                  "
                  :aria-label="item.label"
                  :aria-current="isActive(item.path) ? 'page' : undefined"
                >
                  <span class="grid h-9 w-10 shrink-0 place-items-center">
                    <component
                      :is="item.icon"
                      class="size-4"
                      :class="
                        isActive(item.path)
                          ? 'text-primary'
                          : 'text-base-content/50 group-hover:text-base-content/65'
                      "
                    />
                  </span>
                  <span
                    class="min-w-0 flex-1 truncate"
                    :class="sidebarCollapsed ? 'lg:hidden' : ''"
                  >
                    {{ item.label }}
                  </span>
                </RouterLink>
              </div>
            </li>
          </ul>
        </nav>

        <!-- 底部工具与折叠按钮：折叠按钮固定在最后一行，图标与导航同轴 -->
        <div class="-mx-3 shrink-0 border-t border-base-300 px-3 pt-1.5">
          <button
            type="button"
            class="btn btn-ghost h-10 min-h-0 w-10 rounded-xl p-0 text-base-content/55"
            :aria-label="isDark ? '切换到浅色主题' : '切换到深色主题'"
            :title="isDark ? '切换到浅色主题' : '切换到深色主题'"
            @click="theme.toggle()"
          >
            <Sun v-if="isDark" class="size-4" />
            <Moon v-else class="size-4" />
          </button>

          <button
            type="button"
            class="mt-1.5 hidden h-9 w-full items-center overflow-hidden rounded-xl text-left text-[13px] text-base-content/60 transition-colors hover:bg-base-200/80 hover:text-base-content lg:flex"
            :aria-label="sidebarCollapsed ? '展开侧边栏' : '折叠侧边栏'"
            :title="sidebarCollapsed ? '展开侧边栏' : '折叠侧边栏'"
            :aria-expanded="!sidebarCollapsed"
            aria-controls="starm-sidebar"
            @click="ui.toggleSidebar()"
          >
            <span class="grid h-9 w-10 shrink-0 place-items-center">
              <PanelLeftOpen v-if="sidebarCollapsed" class="size-4" />
              <PanelLeftClose v-else class="size-4" />
            </span>
            <span
              class="ml-0.5 min-w-0 flex-1 truncate"
              :class="sidebarCollapsed ? 'lg:hidden' : ''"
            >
              {{ sidebarCollapsed ? '展开侧边栏' : '收起侧边栏' }}
            </span>
          </button>
        </div>
      </aside>
    </div>
  </div>

  <ToastHost />

  <Teleport to="body">
    <div
      v-if="railTooltip"
      role="tooltip"
      class="pointer-events-none fixed z-[60] -translate-y-1/2 whitespace-nowrap rounded-field bg-neutral px-2.5 py-1 text-xs font-normal text-neutral-content shadow-md"
      :style="{ top: `${railTooltip.top}px`, left: `${railTooltip.left}px` }"
    >
      {{ railTooltip.text }}
    </div>
  </Teleport>
</template>
