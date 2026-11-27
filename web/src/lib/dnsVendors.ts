import type { ProviderVendor } from '../api/types'

export interface DnsVendorOption {
  value: ProviderVendor
  label: string
  hint: string
}

/** 与后端 dnsprovider 工厂保持一致的服务商清单。 */
export const DNS_VENDORS: readonly DnsVendorOption[] = [
  { value: 'cloudflare', label: 'Cloudflare', hint: 'API Token' },
  { value: 'alidns', label: '阿里云 DNS', hint: 'AccessKey' },
  { value: 'dnspod', label: 'DNSPod', hint: 'SecretId' },
  { value: 'huaweicloud', label: '华为云 DNS', hint: 'AccessKey' },
  { value: 'route53', label: 'AWS Route 53', hint: 'AccessKey' },
  { value: 'godaddy', label: 'GoDaddy', hint: 'API Key' },
  { value: 'namecheap', label: 'Namecheap', hint: 'API Key' },
]

const LABELS: Record<string, string> = Object.fromEntries(
  DNS_VENDORS.map((vendor) => [vendor.value, vendor.label]),
)

export function dnsVendorLabel(vendor: string): string {
  return LABELS[vendor] ?? vendor
}
