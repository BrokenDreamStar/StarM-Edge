<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { storeToRefs } from 'pinia'
import { useRouter } from 'vue-router'
import {
  CircleAlert,
  LoaderCircle,
  Pencil,
  Plus,
  RefreshCw,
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
import { useProviderStore } from '../stores/providers'
import { useSystemStore } from '../stores/system'
import { useToastStore } from '../stores/toast'
import { daysUntil, expiryPercent, formatDateTime, formatRelative } from '../lib/format'
import { dnsVendorLabel } from '../lib/dnsVendors'
import type { Certificate, CertSourceType } from '../api/types'


const certs = useCertStore()
const providers = useProviderStore()
const system = useSystemStore()
const toast = useToastStore()
const router = useRouter()

const { items: certItems, loading: certLoading, error: certError, loaded: certLoaded } =
  storeToRefs(certs)

const certDrawerOpen = ref(false)
const certEditingId = ref<number | null>(null)
const certSaving = ref(false)
const certRemoving = ref(false)
const certConfirmRemove = ref(false)
const renewingId = ref<number | null>(null)

const certForm = reactive({
  domains: '',
  source_type: 'acme' as CertSourceType,
  provider_id: 0,
  acme_email: '',
  cert_pem: '',
  key_pem: '',
  expires_at: '',
  last_status: '',
})

const certListColumns = [
  { label: '证书' },
  { label: '来源' },
  { label: '到期' },
  { label: '更新' },
  { label: '操作', align: 'center' as const },
]

const certSources = computed(() => providers.items)

function expiryInfo(cert: Certificate): { days: number | null; percent: number; tone: string } {
  const days = daysUntil(cert.expires_at)
  const percent = expiryPercent(cert.expires_at)
  if (days === null) return { days: null, percent: 0, tone: 'text-base-content/50' }
  if (days <= 0) return { days, percent: 0, tone: 'text-error' }
  if (days <= 15) return { days, percent, tone: 'text-warning' }
  return { days, percent, tone: 'text-success' }
}

function expiryBar(cert: Certificate): string {
  const days = daysUntil(cert.expires_at)
  if (days === null) return 'progress-neutral'
  if (days <= 0) return 'progress-error'
  if (days <= 15) return 'progress-warning'
  return 'progress-success'
}

function certStatusDot(cert: Certificate): string {
  return certStatus(cert).cls.replace('badge-', 'status-').replace('status-ghost', 'status-neutral')
}

function certStatus(cert: Certificate): { cls: string; label: string } {
  const status = (cert.last_status ?? '').toLowerCase()
  if (status.startsWith('error')) return { cls: 'badge-error', label: '签发失败' }
  if (status === 'pending') return { cls: 'badge-info', label: '签发中' }
  if (status === 'issued') return { cls: 'badge-success', label: '已签发' }
  return { cls: 'badge-ghost', label: cert.last_status || '未知' }
}

// ── 证书 ────────────────────────────────────────────────────────

function resetCertForm(): void {
  certForm.domains = ''
  certForm.source_type = 'acme'
  certForm.provider_id = certSources.value[0]?.id ?? 0
  certForm.acme_email = ''
  certForm.cert_pem = ''
  certForm.key_pem = ''
  certConfirmRemove.value = false
}

function openCertCreate(): void {
  certEditingId.value = null
  resetCertForm()
  certDrawerOpen.value = true
}

function openCertEdit(cert: Certificate): void {
  certEditingId.value = cert.id
  certForm.domains = cert.domains
  certForm.source_type = cert.source_type
  certForm.provider_id = cert.provider_id ?? 0
  certForm.acme_email = cert.acme_email
  certForm.cert_pem = cert.cert_pem
  certForm.key_pem = ''
  certForm.expires_at = cert.expires_at
  certForm.last_status = cert.last_status
  certConfirmRemove.value = false
  certDrawerOpen.value = true
}

function closeCertDrawer(): void {
  certDrawerOpen.value = false
  certConfirmRemove.value = false
}

async function saveCert(): Promise<void> {
  if (!certForm.domains.trim()) {
    toast.warning('请检查表单', '请至少填写一个域名')
    return
  }
  if (certForm.source_type === 'acme') {
    if (!certForm.provider_id) {
      toast.warning('请检查表单', 'ACME 签发需要选择 DNS 服务商')
      return
    }
  } else if (!certForm.cert_pem.trim() || !certForm.key_pem.trim()) {
    toast.warning('请检查表单', '手动上传需要同时提供证书与私钥')
    return
  }

  certSaving.value = true
  const payload = {
    domains: certForm.domains.trim(),
    source_type: certForm.source_type,
    provider_id: certForm.source_type === 'acme' ? Number(certForm.provider_id) : null,
    acme_email: certForm.acme_email.trim(),
    cert_pem: certForm.cert_pem.trim(),
    key_pem: certForm.key_pem.trim(),
  }

  try {
    if (certEditingId.value === null) {
      await certs.create(payload)
      toast.success(
        payload.source_type === 'acme' ? '证书申请已提交' : '证书已上传',
        payload.domains,
      )
    } else {
      toast.info('证书不支持直接编辑', '请删除后重新申请，或使用手动上传方式替换')
      closeCertDrawer()
      return
    }
    closeCertDrawer()
    window.setTimeout(() => void certs.refresh(), 2000)
  } catch (err) {
    toast.error('保存失败', err instanceof Error ? err.message : '未知错误')
  } finally {
    certSaving.value = false
  }
}

async function renew(cert: Certificate): Promise<void> {
  renewingId.value = cert.id
  try {
    await certs.renew(cert.id)
    toast.success('已触发续期', cert.domains)
    window.setTimeout(() => void certs.refresh(), 2500)
  } catch (err) {
    toast.error('续期失败', err instanceof Error ? err.message : '未知错误')
  } finally {
    renewingId.value = null
  }
}

async function removeCert(): Promise<void> {
  if (certEditingId.value === null) return
  certRemoving.value = true
  try {
    await certs.remove(certEditingId.value)
    toast.success('证书已删除')
    closeCertDrawer()
  } catch (err) {
    toast.error('删除失败', err instanceof Error ? err.message : '未知错误')
  } finally {
    certRemoving.value = false
  }
}

function openDnsAccounts(): void {
  closeCertDrawer()
  void router.push('/dns-accounts?new=1')
}

onMounted(async () => {
  await Promise.all([certs.refresh(), providers.refresh()])
})
</script>

<template>
  <div>
    <PageHeader title="SSL/TLS 证书" subtitle="ACME 自动签发与续期，证书按 SNI 自动匹配" />

    <div class="mb-4 flex flex-wrap items-center justify-between gap-3">
      <p class="text-[11px] text-base-content/50">
        证书按 SNI 精确与通配符匹配，30 天内到期自动续期
      </p>
      <div class="flex flex-wrap items-center gap-3">
        <p class="mono text-[11px] text-base-content/50">共 {{ certItems.length }} 张</p>
        <button type="button" class="btn btn-neutral btn-sm" @click="openCertCreate">
          <Plus class="size-3.5" />
          申请证书
        </button>
      </div>
    </div>

    <!-- 证书 -->
      <StateBlock v-if="certLoading && !certLoaded" state="loading" title="正在加载证书" />

      <StateBlock v-else-if="certError" state="error" title="证书加载失败" :description="certError">
        <button type="button" class="btn btn-sm" @click="certs.refresh()">重新加载</button>
      </StateBlock>

      <StateBlock
        v-else-if="!certItems.length"
        state="empty"
        title="还没有证书"
        description="通过 ACME 自动签发或手动上传 PEM，让站点支持 HTTPS。"
      >
        <button type="button" class="btn btn-neutral btn-sm" @click="openCertCreate">
          <Plus class="size-3.5" />
          申请证书
        </button>
      </StateBlock>

      <ResourceList
        v-else
        label="证书列表"
        :columns="certListColumns"
        grid="minmax(0,1.2fr) minmax(0,0.8fr) minmax(0,1fr) 6.5rem 8rem"
      >
        <ResourceRow v-for="cert in certItems" :key="cert.id">
          <div class="min-w-0">
            <p class="mono truncate text-[13.5px] font-semibold tracking-tight" :title="cert.domains">
              {{ cert.domains }}
            </p>
            <div class="mt-1 flex items-center gap-2 whitespace-nowrap text-[10.5px] text-base-content/50">
              <span class="inline-flex shrink-0 items-center gap-1.5">
                <span class="status status-xs" :class="certStatusDot(cert)" aria-hidden="true"></span>
                {{ certStatus(cert).label }}
              </span>
              <span>·</span>
              <span class="truncate">{{ cert.has_key ? '私钥已保存' : '无私钥' }}</span>
            </div>
          </div>

          <ResourceActions>
            <button
              v-if="cert.source_type === 'acme'"
              type="button"
              class="btn btn-ghost btn-xs gap-1 text-primary"
              :disabled="renewingId === cert.id"
              :aria-label="`为 ${cert.domains} 续期`"
              @click="renew(cert)"
            >
              <RefreshCw class="size-3.5" :class="renewingId === cert.id ? 'animate-spin' : ''" />
              <span class="hidden xl:inline">续期</span>
            </button>
            <button
              type="button"
              class="btn btn-ghost btn-xs gap-1"
              :aria-label="`查看 ${cert.domains} 证书详情`"
              @click="openCertEdit(cert)"
            >
              <Pencil class="size-3.5" />
              <span class="hidden xl:inline">详情</span>
            </button>
          </ResourceActions>

          <ResourceField label="来源">
            <p class="text-[11px] text-base-content/65">
              {{ cert.source_type === 'acme' ? 'ACME 自动签发' : '手动上传' }}
            </p>
            <p
              v-if="cert.source_type === 'acme' && cert.provider_id"
              class="mt-0.5 truncate text-[10.5px] text-base-content/45"
            >
              {{ providers.nameOf(cert.provider_id) }}
            </p>
          </ResourceField>

          <ResourceField label="到期">
            <div class="flex items-center gap-2">
              <span class="mono text-[11px] font-medium" :class="expiryInfo(cert).tone">
                {{ expiryInfo(cert).days === null ? '—' : `${expiryInfo(cert).days} 天` }}
              </span>
              <progress
                class="progress h-1.5 w-16"
                :class="expiryBar(cert)"
                :value="expiryInfo(cert).percent"
                max="100"
                :aria-label="`${cert.domains} 证书有效期剩余 ${expiryInfo(cert).percent}%`"
              ></progress>
            </div>
            <p class="mt-1 text-[10.5px] text-base-content/45">
              到期于 {{ formatDateTime(cert.expires_at) }}
            </p>
          </ResourceField>

          <ResourceField label="更新">
            <p class="text-[11px] text-base-content/55">{{ formatRelative(cert.updated_at) }}</p>
            <p
              v-if="cert.last_status && cert.last_status.startsWith('error')"
              class="mono mt-1 truncate text-[10.5px] text-error"
              :title="cert.last_status"
            >
              {{ cert.last_status }}
            </p>
          </ResourceField>
        </ResourceRow>
      </ResourceList>

    <!-- 证书抽屉 -->
    <DrawerShell
      :open="certDrawerOpen"
      :title="
        certConfirmRemove
          ? '确认删除该证书？'
          : certEditingId === null
            ? '申请新证书'
            : '证书详情'
      "
      :subtitle="certConfirmRemove ? '' : certForm.domains"
      :eyebrow="certConfirmRemove ? '危险操作' : 'TLS 证书'"
      panel-class="max-w-xl"
      id="starm-cert-drawer"
      @close="closeCertDrawer"
    >
      <div v-if="certConfirmRemove" class="space-y-4">
        <div class="alert alert-warning alert-soft py-3 text-xs">
          <CircleAlert class="size-4 shrink-0" />
          <span>删除后使用该证书的站点会立即失去 HTTPS 能力。</span>
        </div>
        <p class="text-sm leading-relaxed text-base-content/70">
          确认永久删除证书
          <span class="mono font-semibold text-base-content">{{ certForm.domains }}</span>？
        </p>
      </div>

      <div v-else-if="certEditingId !== null" class="space-y-5">
        <dl class="space-y-0 text-[11px]">
          <div class="flex items-center justify-between gap-3 border-b border-base-300 py-2.5">
            <dt class="text-base-content/50">覆盖域名</dt>
            <dd class="mono truncate text-base-content/75">{{ certForm.domains }}</dd>
          </div>
          <div class="flex items-center justify-between gap-3 border-b border-base-300 py-2.5">
            <dt class="text-base-content/50">来源</dt>
            <dd class="text-base-content/75">
              {{ certForm.source_type === 'acme' ? 'ACME 自动签发' : '手动上传' }}
            </dd>
          </div>
          <div class="flex items-center justify-between gap-3 border-b border-base-300 py-2.5">
            <dt class="text-base-content/50">到期时间</dt>
            <dd class="text-base-content/75">{{ formatDateTime(certForm.expires_at) }}</dd>
          </div>
          <div class="flex items-center justify-between gap-3 border-b border-base-300 py-2.5">
            <dt class="text-base-content/50">最近状态</dt>
            <dd class="text-base-content/75">{{ certForm.last_status || '—' }}</dd>
          </div>
        </dl>

        <div v-if="certForm.cert_pem" class="space-y-1.5">
          <p class="field-label">证书 PEM</p>
          <pre
            class="mono max-h-56 overflow-auto rounded-field border border-base-300 bg-base-200/50 p-3 text-[10px] leading-relaxed text-base-content/65"
          >{{ certForm.cert_pem }}</pre>
        </div>

        <div class="alert alert-info alert-soft py-2.5 text-xs">
          <CircleAlert class="size-4 shrink-0" />
          <span>证书无法直接修改。如需更换，请删除后重新申请或重新上传。</span>
        </div>
      </div>

      <div v-else class="space-y-6">
        <div>
          <p class="field-label">签发方式</p>
          <div class="grid grid-cols-2 gap-3">
            <label
              class="flex cursor-pointer items-start gap-3 rounded-field border p-3 transition-colors"
              :class="
                certForm.source_type === 'acme'
                  ? 'border-primary bg-primary/5'
                  : 'border-base-300 hover:border-base-content/25'
              "
            >
              <input
                v-model="certForm.source_type"
                type="radio"
                name="cert-source"
                value="acme"
                class="radio radio-primary radio-sm mt-0.5"
              />
              <span class="min-w-0">
                <span class="block text-[13px] font-medium">ACME 自动签发</span>
                <span class="mt-1 block text-[10.5px] leading-relaxed text-base-content/55">
                  DNS-01 验证，支持通配符
                </span>
              </span>
            </label>
            <label
              class="flex cursor-pointer items-start gap-3 rounded-field border p-3 transition-colors"
              :class="
                certForm.source_type === 'manual'
                  ? 'border-primary bg-primary/5'
                  : 'border-base-300 hover:border-base-content/25'
              "
            >
              <input
                v-model="certForm.source_type"
                type="radio"
                name="cert-source"
                value="manual"
                class="radio radio-primary radio-sm mt-0.5"
              />
              <span class="min-w-0">
                <span class="block text-[13px] font-medium">手动上传</span>
                <span class="mt-1 block text-[10.5px] leading-relaxed text-base-content/55">
                  直接粘贴 PEM 证书与私钥
                </span>
              </span>
            </label>
          </div>
        </div>

        <label class="block">
          <span class="field-label">域名</span>
          <textarea
            v-model="certForm.domains"
            class="textarea textarea-bordered mono h-20 w-full text-xs"
            placeholder="example.com, *.example.com"
            spellcheck="false"
          ></textarea>
          <span class="hint">多个域名用逗号、空格或换行分隔，支持 *. 通配符</span>
        </label>

        <template v-if="certForm.source_type === 'acme'">
          <div>
            <label class="block">
              <span class="field-label">DNS 服务商</span>
              <select v-model.number="certForm.provider_id" class="select select-bordered w-full">
                <option :value="0">请选择 DNS 账户</option>
                <option v-for="provider in certSources" :key="provider.id" :value="provider.id">
                  {{ provider.name }} · {{ dnsVendorLabel(provider.vendor) }}
                </option>
              </select>
              <span class="hint">用于完成 DNS-01 验证，需要具备修改 TXT 记录的权限</span>
            </label>
            <button
              type="button"
              class="btn btn-ghost btn-xs mt-1 gap-1 px-0 text-primary"
              @click="openDnsAccounts"
            >
              <Plus class="size-3" />
              添加 DNS 账户
            </button>
          </div>

          <label class="block">
            <span class="field-label">账户邮箱</span>
            <input
              v-model="certForm.acme_email"
              type="email"
              class="input input-bordered w-full"
              placeholder="admin@example.com"
            />
            <span class="hint">用于 ACME 账户注册与到期提醒</span>
          </label>
        </template>

        <template v-else>
          <label class="block">
            <span class="field-label">证书 PEM</span>
            <textarea
              v-model="certForm.cert_pem"
              class="textarea textarea-bordered mono h-32 w-full text-[10px]"
              placeholder="-----BEGIN CERTIFICATE-----"
              spellcheck="false"
            ></textarea>
          </label>
          <label class="block">
            <span class="field-label">私钥 PEM</span>
            <textarea
              v-model="certForm.key_pem"
              class="textarea textarea-bordered mono h-32 w-full text-[10px]"
              placeholder="-----BEGIN PRIVATE KEY-----"
              spellcheck="false"
            ></textarea>
            <span class="hint">私钥加密存储，接口不会回显</span>
          </label>
        </template>
      </div>

      <template #footer>
        <template v-if="certConfirmRemove">
          <button type="button" class="btn btn-ghost btn-sm" @click="certConfirmRemove = false">
            返回
          </button>
          <button type="button" class="btn btn-error btn-sm" :disabled="certRemoving" @click="removeCert">
            <LoaderCircle v-if="certRemoving" class="size-4 animate-spin" />
            确认删除
          </button>
        </template>
        <template v-else>
          <button
            v-if="certEditingId !== null"
            type="button"
            class="btn btn-ghost btn-sm mr-auto gap-1.5 text-error"
            @click="certConfirmRemove = true"
          >
            <Trash2 class="size-3.5" />
            删除
          </button>
          <button type="button" class="btn btn-ghost btn-sm" @click="closeCertDrawer">关闭</button>
          <button
            v-if="certEditingId === null"
            type="button"
            class="btn btn-neutral btn-sm"
            :disabled="certSaving"
            @click="saveCert"
          >
            <LoaderCircle v-if="certSaving" class="size-4 animate-spin" />
            {{ certSaving ? '提交中…' : '提交申请' }}
          </button>
        </template>
      </template>
    </DrawerShell>

  </div>
</template>
