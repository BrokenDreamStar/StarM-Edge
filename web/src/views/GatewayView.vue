<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { storeToRefs } from 'pinia'
import { useRoute, useRouter } from 'vue-router'
import {
  CircleAlert,
  FileText,
  LoaderCircle,
  Pencil,
  Plus,
  Router,
  Search,
  ShieldCheck,
  Trash2,
} from 'lucide-vue-next'
import DrawerShell from '../components/DrawerShell.vue'
import PageHeader from '../components/PageHeader.vue'
import ResourceActions from '../components/ResourceActions.vue'
import ResourceField from '../components/ResourceField.vue'
import ResourceList from '../components/ResourceList.vue'
import ResourceRow from '../components/ResourceRow.vue'
import StateBlock from '../components/StateBlock.vue'
import { useCertStore } from '../stores/certs'
import { useHostStore } from '../stores/hosts'
import { useSystemStore } from '../stores/system'
import { useToastStore } from '../stores/toast'
import { useCopy } from '../lib/clipboard'
import { daysUntil, isValidJsonObject, prettyJson } from '../lib/format'
import type { GatewayHost, RouteType } from '../api/types'

const route = useRoute()
const router = useRouter()
const hosts = useHostStore()
const certs = useCertStore()
const system = useSystemStore()
const toast = useToastStore()
const { copyText } = useCopy()

const { items, loading, error, loaded } = storeToRefs(hosts)

const mode = computed<RouteType | null>(() => {
  const value = route.meta.hostType
  return value === 'reverse_proxy' || value === 'static_site' ? value : null
})

const isStatic = computed(() => mode.value === 'static_site')
const hostLabel = computed(() => (form.route_type === 'static_site' ? '网页部署' : '反向代理'))
const modeLabel = computed(() => (isStatic.value ? '网页部署' : '反向代理'))
const pageTitle = computed(() => (route.meta.title as string) ?? '网关与服务')
const pageSubtitle = computed(() => (route.meta.subtitle as string) ?? '')

const keyword = ref('')
const filter = ref<'all' | 'on' | 'off'>('all')

const drawerOpen = ref(false)
const editingId = ref<number | null>(null)
const saving = ref(false)
const removing = ref(false)
const confirmRemove = ref(false)

const form = reactive({
  domain: '',
  route_type: 'reverse_proxy' as RouteType,
  target: '',
  enabled: true,
  static_spa: false,
  compress_gzip: true,
  enable_tls: true,
  force_https: true,
  skip_tls_verify: false,
  cert_id: null as number | null,
  custom_headers: '',
})

const filters = [
  { value: 'all', label: '全部' },
  { value: 'on', label: '已启用' },
  { value: 'off', label: '已停用' },
] as const

const listColumns = [
  { label: '站点' },
  { label: '路由' },
  { label: '证书' },
  { label: '开关', align: 'center' as const },
  { label: '操作', align: 'center' as const },
]

const scopedItems = computed(() =>
  mode.value ? items.value.filter((item) => item.route_type === mode.value) : items.value,
)

const visible = computed(() => {
  const term = keyword.value.trim().toLowerCase()
  return scopedItems.value.filter((item) => {
    if (filter.value === 'on' && !item.enabled) return false
    if (filter.value === 'off' && item.enabled) return false
    if (!term) return true
    return item.domain.toLowerCase().includes(term) || item.target.toLowerCase().includes(term)
  })
})

const targetHint = computed(() =>
  form.route_type === 'static_site'
    ? '站点根目录，例如 /data/www/blog'
    : '上游完整地址，例如 http://192.168.1.10:5000',
)

const headersValid = computed(() => isValidJsonObject(form.custom_headers))

const matchedCert = computed(() => {
  const domain = form.domain.trim().toLowerCase()
  if (!domain) return null
  return certs.matchExact(domain) ?? certs.matchWildcard(domain)
})

const matchedCertDays = computed(() => daysUntil(matchedCert.value?.expires_at))

const stats = computed(() => ({
  total: scopedItems.value.length,
  enabled: scopedItems.value.filter((item) => item.enabled).length,
}))

function resetForm(): void {
  form.domain = ''
  form.route_type = mode.value ?? 'reverse_proxy'
  form.target = ''
  form.enabled = true
  form.static_spa = false
  form.compress_gzip = true
  form.enable_tls = true
  form.force_https = true
  form.skip_tls_verify = false
  form.cert_id = null
  form.custom_headers = ''
  confirmRemove.value = false
}

function openCreate(): void {
  editingId.value = null
  resetForm()
  drawerOpen.value = true
}

function openEdit(host: GatewayHost): void {
  editingId.value = host.id
  form.domain = host.domain
  form.route_type = host.route_type
  form.target = host.target
  form.enabled = host.enabled
  form.static_spa = host.static_spa
  form.compress_gzip = host.compress_gzip
  form.enable_tls = host.enable_tls
  form.force_https = host.force_https
  form.skip_tls_verify = host.skip_tls_verify
  form.cert_id = host.cert_id ?? null
  form.custom_headers = prettyJson(host.custom_headers)
  confirmRemove.value = false
  drawerOpen.value = true
}

function openFromQuery(): void {
  const raw = route.query.edit
  if (typeof raw !== 'string') return
  const id = Number(raw)
  if (!Number.isFinite(id)) return
  const host = items.value.find((item) => item.id === id)
  if (host) openEdit(host)
}

function closeDrawer(): void {
  drawerOpen.value = false
  confirmRemove.value = false
  if (typeof route.query.edit === 'string') {
    const query = { ...route.query }
    delete query.edit
    void router.replace({ query })
  }
}

function validate(): string | null {
  const domain = form.domain.trim()
  if (!domain) return '请填写域名'
  if (!/^(\*\.)?[a-z0-9-]+(\.[a-z0-9-]+)+$/i.test(domain)) return '域名格式不正确'
  if (!form.target.trim()) {
    return form.route_type === 'static_site' ? '请填写站点根目录' : '请填写上游地址'
  }
  if (form.route_type === 'reverse_proxy' && !/^https?:\/\/.+/i.test(form.target.trim())) {
    return '上游地址必须以 http:// 或 https:// 开头'
  }
  if (!headersValid.value) return '自定义请求头必须是合法的 JSON 对象'
  return null
}

async function save(): Promise<void> {
  const problem = validate()
  if (problem) {
    toast.warning('请检查表单', problem)
    return
  }

  saving.value = true
  const payload = {
    domain: form.domain.trim(),
    route_type: form.route_type,
    target: form.target.trim(),
    enabled: form.enabled,
    static_spa: form.route_type === 'static_site' ? form.static_spa : false,
    compress_gzip: form.compress_gzip,
    enable_tls: form.enable_tls,
    force_https: form.force_https,
    skip_tls_verify: form.skip_tls_verify,
    cert_id: form.cert_id,
    custom_headers: form.custom_headers.trim(),
  }

  try {
    if (editingId.value === null) {
      await hosts.create(payload)
      toast.success('站点已创建', `${payload.domain} 已加入路由表`)
    } else {
      await hosts.update(editingId.value, payload)
      toast.success('站点已更新', payload.domain)
    }
    closeDrawer()
    void system.refreshStats()
  } catch (err) {
    toast.error('保存失败', err instanceof Error ? err.message : '未知错误')
  } finally {
    saving.value = false
  }
}

async function toggle(host: GatewayHost): Promise<void> {
  try {
    await hosts.toggle(host.id)
    toast.success(host.enabled ? '站点已停用' : '站点已启用', host.domain)
    void system.refreshStats()
  } catch (err) {
    toast.error('状态切换失败', err instanceof Error ? err.message : '未知错误')
  }
}

async function remove(): Promise<void> {
  if (editingId.value === null) return
  removing.value = true
  try {
    await hosts.remove(editingId.value)
    toast.success('站点已删除')
    closeDrawer()
    void system.refreshStats()
  } catch (err) {
    toast.error('删除失败', err instanceof Error ? err.message : '未知错误')
  } finally {
    removing.value = false
  }
}

function sslLabel(host: GatewayHost): { text: string; tone: string } {
  if (!host.enable_tls) return { text: '仅 HTTP', tone: 'text-base-content/55' }
  const days = daysUntil(host.cert_expires_at)
  if (!host.cert_domain) return { text: '未匹配证书', tone: 'text-warning' }
  if (days === null) return { text: host.cert_domain, tone: 'text-base-content/55' }
  if (days <= 0) return { text: `${host.cert_domain} 已过期`, tone: 'text-error' }
  if (days <= 15) return { text: `${host.cert_domain} · ${days} 天`, tone: 'text-warning' }
  return { text: `${host.cert_domain} · ${days} 天`, tone: 'text-base-content/55' }
}

function featureLine(host: GatewayHost): string {
  const chips: string[] = []
  if (host.enable_tls) chips.push('TLS')
  if (host.force_https) chips.push('强制 HTTPS')
  if (host.compress_gzip) chips.push('Gzip')
  if (host.static_spa) chips.push('SPA')
  if (host.skip_tls_verify) chips.push('跳过上游校验')
  return chips.join(' · ')
}

async function load(): Promise<void> {
  await Promise.all([hosts.refresh(), certs.ensureLoaded()])
  openFromQuery()
}

onMounted(load)
watch(loaded, (value) => { if (value) openFromQuery() })
watch(
  () => route.fullPath,
  () => {
    keyword.value = ''
    filter.value = 'all'
    closeDrawer()
    openFromQuery()
  },
)
</script>

<template>
  <div>
    <PageHeader :title="pageTitle" :subtitle="pageSubtitle" />

    <!-- 工具条 -->
    <section class="mb-4 flex flex-wrap items-center gap-2.5">
      <label class="input input-sm flex w-full items-center gap-2 sm:w-64">
        <Search class="size-3.5 shrink-0 text-base-content/30" />
        <input
          v-model="keyword"
          type="search"
          class="grow bg-transparent outline-none"
          placeholder="搜索域名或目标地址"
        />
      </label>

      <div class="join segmented">
        <button
          v-for="item in filters"
          :key="item.value"
          type="button"
          class="btn join-item btn-sm"
          :class="filter === item.value ? 'btn-neutral' : 'btn-ghost'"
          @click="filter = item.value"
        >
          {{ item.label }}
        </button>
      </div>

      <span class="hidden text-[11px] text-base-content/50 sm:inline">
        {{ stats.enabled }} / {{ stats.total }} 个启用
      </span>

      <button type="button" class="btn btn-neutral btn-sm ml-auto" @click="openCreate">
        <Plus class="size-3.5" />
        新建{{ modeLabel }}
      </button>
    </section>

    <!-- 列表 -->
    <StateBlock
      v-if="loading && !loaded"
      state="loading"
      title="正在加载站点列表"
      description="正在从网关读取路由配置…"
    />

    <StateBlock v-else-if="error" state="error" title="站点列表加载失败" :description="error">
      <button type="button" class="btn btn-sm" @click="hosts.refresh()">重新加载</button>
    </StateBlock>

    <StateBlock
      v-else-if="!visible.length"
      state="empty"
      :title="scopedItems.length ? '没有匹配的站点' : `还没有${modeLabel}配置`"
      :description="
        scopedItems.length
          ? '换个关键词或筛选条件试试。'
          : isStatic
            ? '指定一个本地目录，StarM-Edge 会直接托管其中的静态文件。'
            : '创建一个反向代理，StarM-Edge 会立即接管该域名的流量。'
      "
    >
      <button v-if="!scopedItems.length" type="button" class="btn btn-neutral btn-sm" @click="openCreate">
        <Plus class="size-3.5" />
        新建{{ modeLabel }}
      </button>
    </StateBlock>

    <ResourceList
      v-else
      label="站点列表"
      :columns="listColumns"
      grid="minmax(0,1.05fr) minmax(0,1.2fr) minmax(0,0.8fr) 4.5rem 5.5rem"
    >
      <ResourceRow v-for="host in visible" :key="host.id">
        <div class="min-w-0">
          <div class="flex items-center gap-2">
            <button
              type="button"
              class="mono min-w-0 truncate text-left text-[13.5px] font-semibold tracking-tight hover:text-primary"
              :title="host.domain"
              @click="copyText(host.domain, '域名')"
            >
              {{ host.domain }}
            </button>
          </div>
          <p
            v-if="featureLine(host)"
            class="mt-1 truncate text-[10.5px] text-base-content/50"
            :title="featureLine(host)"
          >
            {{ featureLine(host) }}
          </p>
        </div>

        <ResourceActions>
          <template #switch>
            <input
              type="checkbox"
              class="toggle toggle-success toggle-sm shrink-0"
              :checked="host.enabled"
              :aria-label="`切换 ${host.domain} 的启用状态`"
              @change="toggle(host)"
            />
          </template>
          <button
            type="button"
            class="btn btn-ghost btn-xs gap-1"
            :aria-label="`编辑 ${host.domain}`"
            @click="openEdit(host)"
          >
            <Pencil class="size-3.5" />
            <span class="hidden xl:inline">编辑</span>
          </button>
        </ResourceActions>

        <ResourceField label="路由">
          <span class="mono block truncate text-[12px] text-base-content/75" :title="host.target">
            {{ host.target }}
          </span>
        </ResourceField>

        <ResourceField label="证书">
          <span class="inline-flex min-w-0 items-center gap-1.5 text-[11px]" :class="sslLabel(host).tone">
            <ShieldCheck v-if="host.enable_tls" class="size-3 shrink-0" />
            <span class="truncate">{{ sslLabel(host).text }}</span>
          </span>
        </ResourceField>
      </ResourceRow>
    </ResourceList>

    <!-- 编辑抽屉 -->
    <DrawerShell
      :open="drawerOpen"
      :title="
        confirmRemove
          ? '确认删除该站点？'
          : editingId === null
            ? `新建${modeLabel}`
            : `编辑${hostLabel}`
      "
      :subtitle="confirmRemove ? '' : form.domain"
      :eyebrow="confirmRemove ? '危险操作' : '网关与服务'"
      id="starm-host-drawer"
      @close="closeDrawer"
    >
      <div v-if="confirmRemove" class="space-y-4">
        <div class="alert alert-warning alert-soft py-3 text-xs">
          <CircleAlert class="size-4 shrink-0" />
          <span>删除后该域名的路由规则会立即失效，且无法撤销。</span>
        </div>
        <p class="text-sm leading-relaxed text-base-content/70">
          确认永久删除站点
          <span class="mono font-semibold text-base-content">{{ form.domain }}</span>？
        </p>
      </div>

      <div v-else class="space-y-6">
        <!-- 路由类型 -->
        <div v-if="!mode">
          <p class="field-label">路由类型</p>
          <div class="grid grid-cols-2 gap-3">
            <label
              class="flex cursor-pointer items-start gap-3 rounded-field border p-3 transition-colors"
              :class="
                form.route_type === 'reverse_proxy'
                  ? 'border-primary bg-primary/5'
                  : 'border-base-300 hover:border-base-content/25'
              "
            >
              <input
                v-model="form.route_type"
                type="radio"
                name="route-type"
                value="reverse_proxy"
                class="radio radio-primary radio-sm mt-0.5"
              />
              <span class="min-w-0">
                <span class="flex items-center gap-1.5 text-[13px] font-medium">
                  <Router class="size-3.5" />
                  反向代理
                </span>
                <span class="mt-1 block text-[10.5px] leading-relaxed text-base-content/55">
                  转发到内网 HTTP 服务
                </span>
              </span>
            </label>

            <label
              class="flex cursor-pointer items-start gap-3 rounded-field border p-3 transition-colors"
              :class="
                form.route_type === 'static_site'
                  ? 'border-primary bg-primary/5'
                  : 'border-base-300 hover:border-base-content/25'
              "
            >
              <input
                v-model="form.route_type"
                type="radio"
                name="route-type"
                value="static_site"
                class="radio radio-primary radio-sm mt-0.5"
              />
              <span class="min-w-0">
                <span class="flex items-center gap-1.5 text-[13px] font-medium">
                  <FileText class="size-3.5" />
                  静态站点
                </span>
                <span class="mt-1 block text-[10.5px] leading-relaxed text-base-content/55">
                  托管本地目录，可开启 SPA
                </span>
              </span>
            </label>
          </div>
        </div>

        <div v-else class="flex items-center gap-2 text-[11px] text-base-content/55">
          <component :is="isStatic ? FileText : Router" class="size-3.5" />
          {{ isStatic ? '静态站点托管' : '反向代理转发' }}
        </div>

        <!-- 域名 -->
        <label class="block">
          <span class="field-label">入口域名</span>
          <input
            v-model="form.domain"
            type="text"
            class="input input-bordered mono w-full"
            placeholder="nas.example.com"
          />
          <span class="hint">不含协议与路径，例如 nas.example.com</span>
        </label>

        <div
          v-if="form.domain.trim()"
          class="alert py-2.5 text-xs"
          :class="matchedCert ? 'alert-success alert-soft' : 'alert-warning alert-soft'"
        >
          <ShieldCheck v-if="matchedCert" class="size-4 shrink-0" />
          <CircleAlert v-else class="size-4 shrink-0" />
          <span class="min-w-0">
            <template v-if="matchedCert">
              自动匹配证书：{{ matchedCert.domains }}
              <template v-if="matchedCertDays !== null">（剩余 {{ matchedCertDays }} 天）</template>
            </template>
            <template v-else>没有匹配到证书，该站点将只能以 HTTP 提供服务</template>
          </span>
        </div>

        <!-- 目标 -->
        <label class="block">
          <span class="field-label">
            {{ form.route_type === 'static_site' ? '站点根目录' : '上游地址' }}
          </span>
          <input
            v-model="form.target"
            type="text"
            class="input input-bordered mono w-full"
            :placeholder="
              form.route_type === 'static_site' ? '/data/www/blog' : 'http://192.168.1.10:5000'
            "
          />
          <span class="hint">{{ targetHint }}</span>
        </label>

        <!-- 传输与安全 -->
        <fieldset>
          <legend class="field-label">传输与安全</legend>
          <div class="space-y-2">
            <label
              class="flex items-center justify-between gap-4 rounded-field border border-base-300 px-3.5 py-2.5"
            >
              <span class="min-w-0">
                <span class="block text-[13px] font-medium">启用 TLS</span>
                <span class="mt-0.5 block text-[10.5px] text-base-content/55">
                  使用证书为该域名提供 HTTPS 服务
                </span>
              </span>
              <input v-model="form.enable_tls" type="checkbox" class="toggle toggle-success toggle-sm shrink-0" />
            </label>

            <label
              class="flex items-center justify-between gap-4 rounded-field border border-base-300 px-3.5 py-2.5"
            >
              <span class="min-w-0">
                <span class="block text-[13px] font-medium">强制跳转 HTTPS</span>
                <span class="mt-0.5 block text-[10.5px] text-base-content/55">
                  HTTP 请求返回 301 重定向到 HTTPS
                </span>
              </span>
              <input v-model="form.force_https" type="checkbox" class="toggle toggle-success toggle-sm shrink-0" />
            </label>

            <label
              class="flex items-center justify-between gap-4 rounded-field border border-base-300 px-3.5 py-2.5"
            >
              <span class="min-w-0">
                <span class="block text-[13px] font-medium">开启 Gzip 压缩</span>
                <span class="mt-0.5 block text-[10.5px] text-base-content/55">
                  静态站点响应自动压缩
                </span>
              </span>
              <input v-model="form.compress_gzip" type="checkbox" class="toggle toggle-success toggle-sm shrink-0" />
            </label>

            <label
              v-if="form.route_type === 'static_site'"
              class="flex items-center justify-between gap-4 rounded-field border border-base-300 px-3.5 py-2.5"
            >
              <span class="min-w-0">
                <span class="block text-[13px] font-medium">SPA 回退</span>
                <span class="mt-0.5 block text-[10.5px] text-base-content/55">
                  路径未命中时返回 index.html
                </span>
              </span>
              <input v-model="form.static_spa" type="checkbox" class="toggle toggle-success toggle-sm shrink-0" />
            </label>

            <label
              class="flex items-center justify-between gap-4 rounded-field border border-base-300 px-3.5 py-2.5"
            >
              <span class="min-w-0">
                <span class="block text-[13px] font-medium">跳过上游证书校验</span>
                <span class="mt-0.5 block text-[10.5px] text-base-content/55">
                  上游使用自签名证书时开启
                </span>
              </span>
              <input v-model="form.skip_tls_verify" type="checkbox" class="toggle toggle-warning toggle-sm shrink-0" />
            </label>
          </div>
        </fieldset>

        <label class="block">
          <span class="field-label">绑定证书</span>
          <select v-model="form.cert_id" class="select select-bordered w-full">
            <option :value="null">自动匹配（SNI 通配符）</option>
            <option v-for="cert in certs.items" :key="cert.id" :value="cert.id">
              {{ cert.domains }}
            </option>
          </select>
          <span class="hint">留空时按访问域名自动匹配通配符证书</span>
        </label>

        <label class="block">
          <span class="field-label">自定义请求头</span>
          <textarea
            v-model="form.custom_headers"
            class="textarea textarea-bordered mono h-28 w-full text-xs"
            placeholder='{ "X-Real-IP": "..." }'
            spellcheck="false"
          ></textarea>
          <span class="hint" :class="headersValid ? '' : 'text-error!'">
            {{ headersValid ? 'JSON 对象，将透传到上游请求' : '格式无效：必须是字符串键值 JSON 对象' }}
          </span>
        </label>
      </div>

      <template #footer>
        <template v-if="confirmRemove">
          <button type="button" class="btn btn-ghost btn-sm" @click="confirmRemove = false">
            返回编辑
          </button>
          <button type="button" class="btn btn-error btn-sm" :disabled="removing" @click="remove">
            <LoaderCircle v-if="removing" class="size-4 animate-spin" />
            确认删除
          </button>
        </template>
        <template v-else>
          <button
            v-if="editingId !== null"
            type="button"
            class="btn btn-ghost btn-sm mr-auto gap-1.5 text-error"
            :disabled="removing"
            @click="confirmRemove = true"
          >
            <Trash2 class="size-3.5" />
            删除
          </button>
          <button type="button" class="btn btn-ghost btn-sm" @click="closeDrawer">取消</button>
          <button type="button" class="btn btn-neutral btn-sm" :disabled="saving" @click="save">
            <LoaderCircle v-if="saving" class="size-4 animate-spin" />
            {{ saving ? '保存中…' : '保存' }}
          </button>
        </template>
      </template>
    </DrawerShell>
  </div>
</template>
