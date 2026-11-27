<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { storeToRefs } from 'pinia'
import { useRoute, useRouter } from 'vue-router'
import { CircleAlert, KeyRound, LoaderCircle, Pencil, Plus, RefreshCw, Trash2 } from 'lucide-vue-next'
import DrawerShell from '../components/DrawerShell.vue'
import PageHeader from '../components/PageHeader.vue'
import ResourceActions from '../components/ResourceActions.vue'
import ResourceField from '../components/ResourceField.vue'
import ResourceList from '../components/ResourceList.vue'
import ResourceRow from '../components/ResourceRow.vue'
import StateBlock from '../components/StateBlock.vue'
import { useProviderStore } from '../stores/providers'
import { useToastStore } from '../stores/toast'
import { formatRelative } from '../lib/format'
import { DNS_VENDORS, dnsVendorLabel } from '../lib/dnsVendors'
import type { ProviderVendor } from '../api/types'

const providers = useProviderStore()
const toast = useToastStore()
const route = useRoute()
const router = useRouter()

const { items, loading, error } = storeToRefs(providers)

const drawerOpen = ref(false)
const editingId = ref<number | null>(null)
const saving = ref(false)
const removing = ref(false)
const confirmRemove = ref(false)

const form = reactive({
  name: '',
  vendor: 'cloudflare' as ProviderVendor,
  api_token: '',
  zone_token: '',
  access_key_id: '',
  access_key_secret: '',
  secret_id: '',
  secret_key: '',
  api_key: '',
  api_secret: '',
  api_user: '',
  client_ip: '',
  hosted_zone_id: '',
  region: '',
  security_token: '',
})

const listColumns = [
  { label: '账户' },
  { label: '凭据' },
  { label: '更新' },
  { label: '操作', align: 'center' as const },
]

function credentialRows(providerId: number): Array<{ key: string; label: string; value: string }> {
  const provider = providers.byId(providerId)
  if (!provider) return []
  return Object.entries(provider.credentials ?? {}).map(([key, value]) => ({
    key,
    label: credentialLabel(key),
    value: String(value),
  }))
}

function credentialLabel(key: string): string {
  const map: Record<string, string> = {
    api_token: 'API Token',
    zone_token: 'Zone Token',
    api_key: 'API Key',
    api_secret: 'API Secret',
    api_user: 'API User',
    client_ip: 'Client IP',
    access_key_id: 'AccessKey ID',
    access_key_secret: 'AccessKey Secret',
    secret_id: 'Secret ID',
    secret_key: 'Secret Key',
    hosted_zone_id: 'Hosted Zone ID',
    region: '区域',
    security_token: '安全令牌',
  }
  return map[key] ?? key
}

function resetForm(): void {
  form.name = ''
  form.vendor = 'cloudflare'
  form.api_token = ''
  form.zone_token = ''
  form.access_key_id = ''
  form.access_key_secret = ''
  form.secret_id = ''
  form.secret_key = ''
  form.api_key = ''
  form.api_secret = ''
  form.api_user = ''
  form.client_ip = ''
  form.hosted_zone_id = ''
  form.region = ''
  form.security_token = ''
  confirmRemove.value = false
}

function openCreate(): void {
  editingId.value = null
  resetForm()
  drawerOpen.value = true
}

function openEdit(id: number): void {
  const provider = providers.byId(id)
  if (!provider) return
  editingId.value = id
  form.name = provider.name
  form.vendor = provider.vendor
  form.api_token = ''
  form.zone_token = ''
  form.access_key_id = ''
  form.access_key_secret = ''
  form.secret_id = ''
  form.secret_key = ''
  form.api_key = ''
  form.api_secret = ''
  form.api_user = ''
  form.client_ip = ''
  form.hosted_zone_id = ''
  form.region = ''
  form.security_token = ''
  confirmRemove.value = false
  drawerOpen.value = true
}

function closeDrawer(): void {
  drawerOpen.value = false
  confirmRemove.value = false
}

function buildCredentials(): Record<string, string> {
  const credentials: Record<string, string> = {}
  const add = (key: string, value: string) => {
    if (value.trim()) credentials[key] = value.trim()
  }
  switch (form.vendor) {
    case 'cloudflare':
      add('api_token', form.api_token)
      add('zone_token', form.zone_token)
      break
    case 'alidns':
      add('access_key_id', form.access_key_id)
      add('access_key_secret', form.access_key_secret)
      add('region', form.region)
      add('security_token', form.security_token)
      break
    case 'dnspod':
      add('secret_id', form.secret_id)
      add('secret_key', form.secret_key)
      add('region', form.region)
      add('security_token', form.security_token)
      break
    case 'huaweicloud':
      add('access_key_id', form.access_key_id)
      add('access_key_secret', form.access_key_secret)
      add('region', form.region)
      break
    case 'route53':
      add('access_key_id', form.access_key_id)
      add('access_key_secret', form.access_key_secret)
      add('region', form.region)
      add('security_token', form.security_token)
      add('hosted_zone_id', form.hosted_zone_id)
      break
    case 'godaddy':
      add('api_key', form.api_key)
      add('api_secret', form.api_secret)
      break
    case 'namecheap':
      add('api_user', form.api_user)
      add('api_key', form.api_key)
      add('client_ip', form.client_ip)
      break
  }
  return credentials
}

async function save(): Promise<void> {
  if (!form.name.trim()) {
    toast.warning('请检查表单', '请填写账户名称')
    return
  }
  const credentials = buildCredentials()
  const editing = editingId.value !== null
  if (!editing) {
    const missing: Record<ProviderVendor, string[]> = {
      cloudflare: ['api_token'],
      alidns: ['access_key_id', 'access_key_secret'],
      dnspod: ['secret_id', 'secret_key'],
      huaweicloud: ['access_key_id', 'access_key_secret'],
      route53: ['access_key_id', 'access_key_secret'],
      godaddy: ['api_key', 'api_secret'],
      namecheap: ['api_user', 'api_key'],
    }
    if (missing[form.vendor].some((key) => !credentials[key])) {
      toast.warning('请检查表单', `请填写 ${dnsVendorLabel(form.vendor)} 所需的全部凭据`)
      return
    }
  }

  saving.value = true
  try {
    if (editing) {
      await providers.update(editingId.value as number, {
        name: form.name.trim(),
        vendor: form.vendor,
        credentials,
      })
      toast.success('DNS 账户已更新', form.name.trim())
    } else {
      await providers.create({
        name: form.name.trim(),
        vendor: form.vendor,
        credentials,
      })
      toast.success('DNS 账户已创建', form.name.trim())
    }
    closeDrawer()
  } catch (err) {
    toast.error('保存失败', err instanceof Error ? err.message : '未知错误')
  } finally {
    saving.value = false
  }
}

async function remove(): Promise<void> {
  if (editingId.value === null) return
  removing.value = true
  try {
    await providers.remove(editingId.value)
    toast.success('DNS 账户已删除')
    closeDrawer()
  } catch (err) {
    toast.error('删除失败', err instanceof Error ? err.message : '未知错误')
  } finally {
    removing.value = false
  }
}

onMounted(async () => {
  await providers.refresh()
  if (route.query.new === '1') {
    openCreate()
    void router.replace({ query: {} })
  }
})
</script>

<template>
  <div>
    <PageHeader title="DNS账户" subtitle="DDNS 与 ACME 证书签发共用的 DNS 服务商凭据" />

    <div class="mb-4 flex flex-wrap items-center justify-between gap-3">
      <p class="text-[11px] text-base-content/50">
        凭据经 AES-GCM 加密存储，接口仅返回掩码后的密钥字段
      </p>
      <div class="flex flex-wrap items-center gap-3">
        <p class="mono text-[11px] text-base-content/50">共 {{ items.length }} 个账户</p>
        <button type="button" class="btn btn-neutral btn-sm" @click="openCreate">
          <Plus class="size-3.5" />
          添加账户
        </button>
      </div>
    </div>

    <StateBlock v-if="loading && !items.length" state="loading" title="正在加载 DNS 账户" />

    <StateBlock v-else-if="error" state="error" title="DNS 账户加载失败" :description="error">
      <button type="button" class="btn btn-sm" @click="providers.refresh()">重新加载</button>
    </StateBlock>

    <StateBlock
      v-else-if="!items.length"
      state="empty"
      title="还没有 DNS 账户"
      description="添加 Cloudflare、阿里云、DNSPod、华为云、Route 53、GoDaddy 或 Namecheap 凭据，即可使用 DDNS 与 ACME 签发。"
    >
      <button type="button" class="btn btn-neutral btn-sm" @click="openCreate">
        <Plus class="size-3.5" />
        添加账户
      </button>
    </StateBlock>

    <ResourceList
      v-else
      label="DNS 账户列表"
      :columns="listColumns"
      grid="minmax(0,0.9fr) minmax(0,1.9fr) 7rem 5rem"
    >
      <ResourceRow v-for="provider in items" :key="provider.id">
        <div class="flex min-w-0 items-center gap-2.5">
          <span
            class="grid size-8 shrink-0 place-items-center rounded-field border border-base-300 text-base-content/55"
          >
            <KeyRound class="size-4" />
          </span>
          <div class="min-w-0">
            <p class="truncate text-[13.5px] font-semibold tracking-tight">{{ provider.name }}</p>
            <p class="mt-0.5 text-[10.5px] text-base-content/50">
              {{ dnsVendorLabel(provider.vendor) }}
            </p>
          </div>
        </div>

        <ResourceActions>
          <button
            type="button"
            class="btn btn-ghost btn-xs gap-1"
            :aria-label="`编辑 ${provider.name}`"
            @click="openEdit(provider.id)"
          >
            <Pencil class="size-3.5" />
            <span class="hidden xl:inline">编辑</span>
          </button>
        </ResourceActions>

        <ResourceField label="凭据">
          <div
            v-if="credentialRows(provider.id).length"
            class="flex items-center gap-4 overflow-hidden whitespace-nowrap text-[10.5px]"
          >
            <span
              v-for="row in credentialRows(provider.id)"
              :key="row.key"
              class="inline-flex min-w-0 items-center gap-1.5"
              :title="`${row.label} ${row.value}`"
            >
              <span class="shrink-0 text-base-content/45">{{ row.label }}</span>
              <span class="mono truncate text-base-content/65">{{ row.value }}</span>
            </span>
          </div>
          <p v-else class="text-[10.5px] text-base-content/55">暂无凭据字段</p>
        </ResourceField>

        <ResourceField label="更新">
          <p class="text-[11px] text-base-content/55">
            更新于 {{ formatRelative(provider.updated_at) }}
          </p>
        </ResourceField>
      </ResourceRow>
    </ResourceList>

    <DrawerShell
      :open="drawerOpen"
      :title="confirmRemove ? '确认删除该 DNS 账户？' : editingId === null ? '添加 DNS 账户' : '编辑 DNS 账户'"
      :subtitle="confirmRemove ? '' : form.name"
      :eyebrow="confirmRemove ? '危险操作' : 'DNS 服务商凭据'"
      id="starm-dns-account-drawer"
      @close="closeDrawer"
    >
      <div v-if="confirmRemove" class="space-y-4">
        <div class="alert alert-warning alert-soft py-3 text-xs">
          <CircleAlert class="size-4 shrink-0" />
          <span>如果该账户仍被证书或 DDNS 任务引用，删除会被拒绝。</span>
        </div>
        <p class="text-sm leading-relaxed text-base-content/70">
          确认永久删除 DNS 账户
          <span class="font-semibold text-base-content">{{ form.name }}</span>？
        </p>
      </div>

      <div v-else class="space-y-6">
        <label class="block">
          <span class="field-label">名称</span>
          <input
            v-model="form.name"
            type="text"
            class="input input-bordered w-full"
            placeholder="例如 Cloudflare 主账号"
          />
        </label>

        <label class="block">
          <span class="field-label">服务商类型</span>
          <select v-model="form.vendor" class="select select-bordered w-full">
            <option v-for="option in DNS_VENDORS" :key="option.value" :value="option.value">
              {{ option.label }}
            </option>
          </select>
          <span class="hint">切换服务商后，下方凭据字段会随之变化</span>
        </label>

        <div v-if="editingId !== null" class="alert alert-info alert-soft py-2.5 text-xs">
          <CircleAlert class="size-4 shrink-0" />
          <span>凭据留空表示保持现有值不变。</span>
        </div>

        <template v-if="form.vendor === 'cloudflare'">
          <label class="block">
            <span class="field-label">API Token <span class="text-error">*</span></span>
            <input
              v-model="form.api_token"
              type="password"
              class="input input-bordered w-full"
              placeholder="cf_api_token"
            />
            <span class="hint">需要 Zone.DNS 与 Zone.Zone 读取权限</span>
          </label>
          <label class="block">
            <span class="field-label">Zone Token</span>
            <input
              v-model="form.zone_token"
              type="password"
              class="input input-bordered w-full"
              placeholder="可选，用于单独的区域凭据"
            />
          </label>
        </template>

        <template v-else-if="form.vendor === 'alidns'">
          <label class="block">
            <span class="field-label">AccessKey ID <span class="text-error">*</span></span>
            <input
              v-model="form.access_key_id"
              type="password"
              class="input input-bordered mono w-full"
            />
          </label>
          <label class="block">
            <span class="field-label">AccessKey Secret <span class="text-error">*</span></span>
            <input
              v-model="form.access_key_secret"
              type="password"
              class="input input-bordered mono w-full"
            />
          </label>
          <div class="grid grid-cols-2 gap-3">
            <label class="block">
              <span class="field-label">区域</span>
              <input
                v-model="form.region"
                type="text"
                class="input input-bordered mono w-full"
                placeholder="cn-hangzhou"
              />
            </label>
            <label class="block">
              <span class="field-label">安全令牌</span>
              <input
                v-model="form.security_token"
                type="password"
                class="input input-bordered mono w-full"
                placeholder="可选"
              />
            </label>
          </div>
        </template>

        <template v-else-if="form.vendor === 'dnspod'">
          <label class="block">
            <span class="field-label">Secret ID <span class="text-error">*</span></span>
            <input
              v-model="form.secret_id"
              type="password"
              class="input input-bordered mono w-full"
            />
          </label>
          <label class="block">
            <span class="field-label">Secret Key <span class="text-error">*</span></span>
            <input
              v-model="form.secret_key"
              type="password"
              class="input input-bordered mono w-full"
            />
          </label>
          <div class="grid grid-cols-2 gap-3">
            <label class="block">
              <span class="field-label">区域</span>
              <input
                v-model="form.region"
                type="text"
                class="input input-bordered mono w-full"
                placeholder="ap-guangzhou"
              />
            </label>
            <label class="block">
              <span class="field-label">安全令牌</span>
              <input
                v-model="form.security_token"
                type="password"
                class="input input-bordered mono w-full"
                placeholder="可选"
              />
            </label>
          </div>
        </template>

        <template v-else-if="form.vendor === 'huaweicloud'">
          <label class="block">
            <span class="field-label">AccessKey ID <span class="text-error">*</span></span>
            <input
              v-model="form.access_key_id"
              type="password"
              class="input input-bordered mono w-full"
            />
          </label>
          <label class="block">
            <span class="field-label">AccessKey Secret <span class="text-error">*</span></span>
            <input
              v-model="form.access_key_secret"
              type="password"
              class="input input-bordered mono w-full"
            />
          </label>
          <label class="block">
            <span class="field-label">区域</span>
            <input
              v-model="form.region"
              type="text"
              class="input input-bordered mono w-full"
              placeholder="cn-south-1"
            />
            <span class="hint">留空时默认 cn-south-1，需与 DNS 服务所在区域一致</span>
          </label>
        </template>

        <template v-else-if="form.vendor === 'route53'">
          <label class="block">
            <span class="field-label">AccessKey ID <span class="text-error">*</span></span>
            <input
              v-model="form.access_key_id"
              type="password"
              class="input input-bordered mono w-full"
            />
          </label>
          <label class="block">
            <span class="field-label">Secret Access Key <span class="text-error">*</span></span>
            <input
              v-model="form.access_key_secret"
              type="password"
              class="input input-bordered mono w-full"
            />
          </label>
          <div class="grid grid-cols-2 gap-3">
            <label class="block">
              <span class="field-label">区域</span>
              <input
                v-model="form.region"
                type="text"
                class="input input-bordered mono w-full"
                placeholder="us-east-1"
              />
            </label>
            <label class="block">
              <span class="field-label">Session Token</span>
              <input
                v-model="form.security_token"
                type="password"
                class="input input-bordered mono w-full"
                placeholder="可选"
              />
            </label>
          </div>
          <label class="block">
            <span class="field-label">Hosted Zone ID</span>
            <input
              v-model="form.hosted_zone_id"
              type="text"
              class="input input-bordered mono w-full"
              placeholder="可选，留空时自动查找"
            />
            <span class="hint">需要 route53:ChangeResourceRecordSets 与 ListHostedZones 权限</span>
          </label>
        </template>

        <template v-else-if="form.vendor === 'godaddy'">
          <label class="block">
            <span class="field-label">API Key <span class="text-error">*</span></span>
            <input
              v-model="form.api_key"
              type="password"
              class="input input-bordered mono w-full"
            />
          </label>
          <label class="block">
            <span class="field-label">API Secret <span class="text-error">*</span></span>
            <input
              v-model="form.api_secret"
              type="password"
              class="input input-bordered mono w-full"
            />
            <span class="hint">在 GoDaddy 开发者控制台创建 Production API Key</span>
          </label>
        </template>

        <template v-else-if="form.vendor === 'namecheap'">
          <label class="block">
            <span class="field-label">API User <span class="text-error">*</span></span>
            <input
              v-model="form.api_user"
              type="text"
              class="input input-bordered mono w-full"
              placeholder="Namecheap 用户名"
            />
          </label>
          <label class="block">
            <span class="field-label">API Key <span class="text-error">*</span></span>
            <input
              v-model="form.api_key"
              type="password"
              class="input input-bordered mono w-full"
            />
          </label>
          <label class="block">
            <span class="field-label">Client IP</span>
            <input
              v-model="form.client_ip"
              type="text"
              class="input input-bordered mono w-full"
              placeholder="可选，留空自动探测"
            />
            <span class="hint">需在 Namecheap 账户中启用 API，并把公网出口 IP 加入白名单</span>
          </label>
        </template>
      </div>

      <template #footer>
        <template v-if="confirmRemove">
          <button type="button" class="btn btn-ghost btn-sm" @click="confirmRemove = false">
            返回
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
          <button
            type="button"
            class="btn btn-neutral btn-sm"
            :disabled="saving"
            @click="save"
          >
            <LoaderCircle v-if="saving" class="size-4 animate-spin" />
            {{ saving ? '保存中…' : '保存' }}
          </button>
        </template>
      </template>
    </DrawerShell>
  </div>
</template>
