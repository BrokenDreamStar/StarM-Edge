<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { storeToRefs } from 'pinia'
import { ArrowRight, CircleAlert, LoaderCircle, Pencil, Plus, Search, Trash2 } from 'lucide-vue-next'
import DrawerShell from '../components/DrawerShell.vue'
import PageHeader from '../components/PageHeader.vue'
import ResourceActions from '../components/ResourceActions.vue'
import ResourceField from '../components/ResourceField.vue'
import ResourceList from '../components/ResourceList.vue'
import ResourceRow from '../components/ResourceRow.vue'
import StateBlock from '../components/StateBlock.vue'
import { useStreamStore } from '../stores/streams'
import { useSystemStore } from '../stores/system'
import { useToastStore } from '../stores/toast'
import { formatRelative } from '../lib/format'
import type { StreamForward, StreamProtocol } from '../api/types'

const streams = useStreamStore()
const system = useSystemStore()
const toast = useToastStore()

const { items, loading, error, loaded } = storeToRefs(streams)

const keyword = ref('')
const filter = ref<'all' | 'on' | 'off'>('all')

const filters = [
  { value: 'all', label: '全部' },
  { value: 'on', label: '已启用' },
  { value: 'off', label: '已停用' },
] as const

const listColumns = [
  { label: '规则' },
  { label: '转发路径' },
  { label: '更新' },
  { label: '开关', align: 'center' as const },
  { label: '操作', align: 'center' as const },
]

const drawerOpen = ref(false)
const editingId = ref<number | null>(null)
const saving = ref(false)
const removing = ref(false)
const confirmRemove = ref(false)

const form = reactive({
  name: '',
  protocol: 'tcp' as StreamProtocol,
  listen_port: 0,
  target_addr: '',
  enabled: true,
})

const protocols = [
  { value: 'tcp', label: 'TCP', text: '仅转发 TCP 连接' },
  { value: 'udp', label: 'UDP', text: '仅转发 UDP 数据报' },
  { value: 'both', label: 'TCP + UDP', text: '同时监听两种协议' },
] as const

const visible = computed(() => {
  const term = keyword.value.trim().toLowerCase()
  return items.value.filter((item) => {
    if (filter.value === 'on' && !item.enabled) return false
    if (filter.value === 'off' && item.enabled) return false
    if (!term) return true
    return (
      item.name.toLowerCase().includes(term) ||
      item.target_addr.toLowerCase().includes(term) ||
      String(item.listen_port).includes(term)
    )
  })
})

const stats = computed(() => ({
  total: items.value.length,
  enabled: items.value.filter((item) => item.enabled).length,
}))

function resetForm(): void {
  form.name = ''
  form.protocol = 'tcp'
  form.listen_port = 0
  form.target_addr = ''
  form.enabled = true
  confirmRemove.value = false
}

function openCreate(): void {
  editingId.value = null
  resetForm()
  drawerOpen.value = true
}

function openEdit(item: StreamForward): void {
  editingId.value = item.id
  form.name = item.name
  form.protocol = item.protocol
  form.listen_port = item.listen_port
  form.target_addr = item.target_addr
  form.enabled = item.enabled
  confirmRemove.value = false
  drawerOpen.value = true
}

function closeDrawer(): void {
  drawerOpen.value = false
  confirmRemove.value = false
}

function validate(): string | null {
  if (!form.name.trim()) return '请填写规则名称'
  if (!Number.isInteger(form.listen_port) || form.listen_port < 1 || form.listen_port > 65535) {
    return '监听端口必须在 1 到 65535 之间'
  }
  const target = form.target_addr.trim()
  if (!target) return '请填写目标地址'
  if (!/^[^:\s]+:\d{1,5}$/.test(target)) return '目标地址必须是 host:port 格式'
  const port = Number(target.split(':').pop())
  if (!Number.isInteger(port) || port < 1 || port > 65535) return '目标端口必须在 1 到 65535 之间'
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
    name: form.name.trim(),
    protocol: form.protocol,
    listen_port: Number(form.listen_port),
    target_addr: form.target_addr.trim(),
    enabled: form.enabled,
  }

  try {
    if (editingId.value === null) {
      await streams.create(payload)
      toast.success('转发规则已创建', `${payload.name} 正在监听 ${payload.listen_port}`)
    } else {
      await streams.update(editingId.value, payload)
      toast.success('转发规则已更新', payload.name)
    }
    closeDrawer()
    void system.refreshStats()
  } catch (err) {
    toast.error('保存失败', err instanceof Error ? err.message : '未知错误')
  } finally {
    saving.value = false
  }
}

async function toggle(item: StreamForward): Promise<void> {
  try {
    await streams.toggle(item.id)
    toast.success(item.enabled ? '规则已停用' : '规则已启用', item.name)
    void system.refreshStats()
  } catch (err) {
    toast.error('状态切换失败', err instanceof Error ? err.message : '未知错误')
  }
}

async function remove(): Promise<void> {
  if (editingId.value === null) return
  removing.value = true
  try {
    await streams.remove(editingId.value)
    toast.success('转发规则已删除')
    closeDrawer()
    void system.refreshStats()
  } catch (err) {
    toast.error('删除失败', err instanceof Error ? err.message : '未知错误')
  } finally {
    removing.value = false
  }
}

onMounted(() => void streams.refresh())
</script>

<template>
  <div>
    <PageHeader title="端口转发" subtitle="TCP / UDP 端口透传，监听后立即生效" />

    <section class="mb-4 flex flex-wrap items-center gap-2.5">
      <label class="input input-sm flex w-full items-center gap-2 sm:w-64">
        <Search class="size-3.5 shrink-0 text-base-content/30" />
        <input
          v-model="keyword"
          type="search"
          class="grow bg-transparent outline-none"
          placeholder="搜索名称、端口或目标"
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
        {{ stats.enabled }} / {{ stats.total }} 条规则生效
      </span>

      <button type="button" class="btn btn-neutral btn-sm ml-auto" @click="openCreate">
        <Plus class="size-3.5" />
        新建规则
      </button>
    </section>

    <StateBlock v-if="loading && !loaded" state="loading" title="正在加载转发规则" description="正在读取监听端口配置…" />

    <StateBlock v-else-if="error" state="error" title="转发规则加载失败" :description="error">
      <button type="button" class="btn btn-sm" @click="streams.refresh()">重新加载</button>
    </StateBlock>

    <StateBlock
      v-else-if="!visible.length"
      state="empty"
      :title="items.length ? '没有匹配的规则' : '还没有配置端口转发'"
      :description="
        items.length
          ? '换个关键词或筛选条件试试。'
          : '把公网端口直接透传到内网主机，无需额外的 SSH 跳板。'
      "
    >
      <button v-if="!items.length" type="button" class="btn btn-neutral btn-sm" @click="openCreate">
        <Plus class="size-3.5" />
        新建规则
      </button>
    </StateBlock>

    <ResourceList
      v-else
      label="端口转发规则列表"
      :columns="listColumns"
      grid="minmax(0,0.85fr) minmax(0,1.5fr) 6.5rem 4.5rem 5.5rem"
    >
      <ResourceRow v-for="item in visible" :key="item.id">
        <div class="min-w-0">
          <p class="truncate text-[13.5px] font-semibold tracking-tight" :title="item.name">{{ item.name }}</p>
          <p class="mt-1 flex items-center gap-2 whitespace-nowrap text-[10.5px] text-base-content/50">
            <span>{{ item.protocol === 'both' ? 'TCP + UDP' : item.protocol.toUpperCase() }}</span>
          </p>
        </div>

        <ResourceActions>
          <template #switch>
            <input
              type="checkbox"
              class="toggle toggle-success toggle-sm shrink-0"
              :checked="item.enabled"
              :aria-label="`切换 ${item.name} 的启用状态`"
              @change="toggle(item)"
            />
          </template>
          <button
            type="button"
            class="btn btn-ghost btn-xs gap-1"
            :aria-label="`编辑 ${item.name}`"
            @click="openEdit(item)"
          >
            <Pencil class="size-3.5" />
            <span class="hidden xl:inline">编辑</span>
          </button>
        </ResourceActions>

        <ResourceField label="转发路径">
          <div
            class="flex min-w-0 items-center gap-2"
            :aria-label="`端口 ${item.listen_port} 转发到 ${item.target_addr}`"
          >
            <span class="mono shrink-0 text-[12px] leading-5 text-base-content/75">
              :{{ item.listen_port }}
            </span>
            <ArrowRight class="size-3.5 shrink-0 text-base-content/30" aria-hidden="true" />
            <span
              class="mono min-w-0 truncate text-[12px] leading-5 text-base-content/60"
              :title="item.target_addr"
            >
              {{ item.target_addr }}
            </span>
          </div>
        </ResourceField>

        <ResourceField label="更新">
          <span class="text-[11px] text-base-content/55">
            {{ formatRelative(item.updated_at) }}
          </span>
        </ResourceField>
      </ResourceRow>
    </ResourceList>

    <DrawerShell
      :open="drawerOpen"
      :title="
        confirmRemove ? '确认删除该规则？' : editingId === null ? '新建端口转发' : '编辑端口转发'
      "
      :subtitle="confirmRemove ? '' : form.name"
      :eyebrow="confirmRemove ? '危险操作' : '端口转发'"
      id="starm-stream-drawer"
      @close="closeDrawer"
    >
      <div v-if="confirmRemove" class="space-y-4">
        <div class="alert alert-warning alert-soft py-3 text-xs">
          <CircleAlert class="size-4 shrink-0" />
          <span>删除后监听端口会立即释放，正在经过该端口的连接会被中断。</span>
        </div>
        <p class="text-sm leading-relaxed text-base-content/70">
          确认永久删除规则
          <span class="mono font-semibold text-base-content">{{ form.name }}</span>？
        </p>
      </div>

      <div v-else class="space-y-6">
        <label class="block">
          <span class="field-label">规则名称</span>
          <input
            v-model="form.name"
            type="text"
            class="input input-bordered w-full"
            placeholder="例如 NAS SSH 访问"
          />
        </label>

        <fieldset>
          <legend class="field-label">监听协议</legend>
          <div class="space-y-2">
            <label
              v-for="item in protocols"
              :key="item.value"
              class="flex cursor-pointer items-center gap-3 rounded-field border px-3.5 py-2.5 transition-colors"
              :class="
                form.protocol === item.value
                  ? 'border-primary bg-primary/5'
                  : 'border-base-300 hover:border-base-content/25'
              "
            >
              <input
                v-model="form.protocol"
                type="radio"
                name="protocol"
                :value="item.value"
                class="radio radio-primary radio-sm"
              />
              <span class="min-w-0">
                <span class="block text-[13px] font-medium">{{ item.label }}</span>
                <span class="mt-0.5 block text-[10.5px] text-base-content/55">{{ item.text }}</span>
              </span>
            </label>
          </div>
        </fieldset>

        <label class="block">
          <span class="field-label">监听端口</span>
          <input
            v-model.number="form.listen_port"
            type="number"
            min="1"
            max="65535"
            class="input input-bordered mono w-full"
            placeholder="2222"
          />
          <span class="hint">网关在此端口上监听并转发流量</span>
        </label>

        <label class="block">
          <span class="field-label">目标地址</span>
          <input
            v-model="form.target_addr"
            type="text"
            class="input input-bordered mono w-full"
            placeholder="192.168.1.50:22"
          />
          <span class="hint">内网主机与端口，例如 192.168.1.50:22</span>
        </label>

        <label
          class="flex items-center justify-between gap-4 rounded-field border border-base-300 px-3.5 py-2.5"
        >
          <span class="min-w-0">
            <span class="block text-[13px] font-medium">创建后立即启用</span>
            <span class="mt-0.5 block text-[10.5px] text-base-content/55">
              关闭则仅保存配置，不监听端口
            </span>
          </span>
          <input v-model="form.enabled" type="checkbox" class="toggle toggle-success toggle-sm shrink-0" />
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
