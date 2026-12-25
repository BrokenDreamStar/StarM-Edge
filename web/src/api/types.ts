/** 与后端 JSON 契约一一对应的实体类型。 */

export interface ApiEnvelope<T> {
  code: number
  message: string
  data: T
}

export interface LoginPayload {
  token: string
  username: string
  expires_at: string
}

export type RouteType = 'reverse_proxy' | 'static_site'
export type StreamProtocol = 'tcp' | 'udp' | 'both'
export type CertSourceType = 'acme' | 'manual'
export type TunnelType = 'frp' | 'cf_tunnel'
export type IpVersion = 'ipv4' | 'ipv6'
export type IpSource = 'api' | 'interface'
export type ProviderVendor =
  | 'cloudflare'
  | 'alidns'
  | 'dnspod'
  | 'huaweicloud'
  | 'route53'
  | 'godaddy'
  | 'namecheap'

export interface GatewayHost {
  id: number
  enabled: boolean
  domain: string
  route_type: RouteType
  target: string
  static_spa: boolean
  compress_gzip: boolean
  enable_tls: boolean
  force_https: boolean
  cert_id: number | null
  skip_tls_verify: boolean
  custom_headers: string
  created_at: string
  updated_at: string
  cert_domain?: string
  cert_expires_at?: string
}

export interface GatewayHostInput {
  enabled?: boolean
  domain: string
  route_type: RouteType
  target: string
  static_spa?: boolean
  compress_gzip?: boolean
  enable_tls?: boolean
  force_https?: boolean
  cert_id?: number | null
  skip_tls_verify?: boolean
  custom_headers?: string
}

export interface StreamForward {
  id: number
  name: string
  enabled: boolean
  protocol: StreamProtocol
  listen_port: number
  target_addr: string
  created_at: string
  updated_at: string
}

export interface StreamForwardInput {
  name: string
  enabled?: boolean
  protocol: StreamProtocol
  listen_port: number
  target_addr: string
}

export interface Certificate {
  id: number
  domains: string
  source_type: CertSourceType
  provider_id: number | null
  acme_email: string
  cert_pem: string
  expires_at: string
  last_status: string
  created_at: string
  updated_at: string
  has_key: boolean
}

export interface CertificateInput {
  domains: string
  source_type: CertSourceType
  provider_id?: number | null
  acme_email?: string
  cert_pem?: string
  key_pem?: string
}

export interface DdnsTask {
  id: number
  name: string
  enabled: boolean
  provider_id: number
  domain: string
  ip_version: IpVersion
  ip_source: IpSource
  source_val: string
  last_ip: string
  last_sync_at: string
  last_status: string
  created_at: string
  updated_at: string
}

export interface DdnsTaskInput {
  name: string
  enabled?: boolean
  provider_id: number
  domain: string
  ip_version: IpVersion
  ip_source: IpSource
  source_val: string
}

export interface FrpServerConfig {
  server_addr: string
  server_port: number
  auth_token?: string
  user?: string
}

export interface FrpProxyConfig {
  name: string
  type: 'tcp' | 'udp' | 'http' | 'https' | 'stcp'
  localIP?: string
  localPort: number
  remotePort?: number
  customDomains?: string[]
  subdomain?: string
  hostHeaderRewrite?: string
  secretKey?: string
}

export interface CfServerConfig {
  provider_id: number
  account_id: string
  tunnel_id: string
  tunnel_token?: string
}

export interface CfIngressConfig {
  hostname: string
  service: string
}

export interface Tunnel {
  id: number
  name: string
  enabled: boolean
  tunnel_type: TunnelType
  server_cfg: FrpServerConfig | CfServerConfig
  proxies_cfg: (FrpProxyConfig | CfIngressConfig)[]
  status: string
  created_at: string
  updated_at: string
}

export interface TunnelInput {
  name: string
  enabled?: boolean
  tunnel_type: TunnelType
  server_cfg: Record<string, unknown>
  proxies_cfg: Record<string, unknown>[]
}

export interface Provider {
  id: number
  name: string
  vendor: ProviderVendor
  credentials: Record<string, string>
  created_at: string
  updated_at: string
}

export interface ProviderInput {
  name: string
  vendor: ProviderVendor
  credentials: Record<string, string>
}

export interface DashboardStats {
  memory_alloc: number
  goroutines: number
  uptime_seconds: number
  hosts: number
  hosts_enabled: number
  streams: number
  streams_enabled: number
  certificates: number
  certs_expiring: number
  ddns_tasks: number
  tunnels: number
  tunnels_running: number
}

export interface SystemHost {
  hostname: string
  os: string
  platform: string
  arch: string
  kernel: string
  cpu_model: string
  cores: number
  physical_cores: number
  mem_total: number
  disk_total: number
  boot_time: number
}

/** 内核给出的单个 IPv6 地址状态；平台不支持时两个标记均为 false。 */
export interface IPv6Address {
  address: string
  temporary: boolean
  deprecated: boolean
}

export interface SystemInterface {
  name: string
  addresses: string[]
  /** 非链路本地 IPv6 地址及其状态；旧版后端没有该字段。 */
  ipv6?: IPv6Address[]
  rx_bytes: number
  tx_bytes: number
  rx_rate: number
  tx_rate: number
}

export interface SystemMetrics {
  collected_at: number
  cpu_percent: number
  cpu_cores?: number[]
  cpu_freq_mhz?: number
  load1: number
  load5: number
  load15: number
  mem_total: number
  mem_used: number
  mem_available: number
  mem_percent: number
  swap_total?: number
  swap_used?: number
  swap_percent?: number
  disk_total: number
  disk_used: number
  disk_percent: number
  disk_read_rate: number
  disk_write_rate: number
  uptime_seconds: number
  net_rx_total: number
  net_tx_total: number
  net_rx_rate: number
  net_tx_rate: number
  process_cpu_percent: number
  process_rss: number
  interfaces: SystemInterface[]
}

export interface SystemProcess {
  pid: number
  version: string
  go_version: string
  started_at: number
  uptime_seconds: number
  goroutines: number
  heap_alloc: number
  heap_sys: number
  gc_count: number
}

export interface SystemInfo {
  version: string
  collected_at: number
  host: SystemHost
  metrics: SystemMetrics
  process: SystemProcess
  paths: {
    data_dir: string
    db_path: string
  }
  public_ip: string
  database_bytes: number
}

/** 软件更新：当前构建的版本信息。 */
export interface UpdateCurrentInfo {
  version: string
  /** 构建期注入的 Release tag；源码构建回退为 v+version。 */
  release: string
  /** 形如 linux-amd64，与发布归档后缀一致。 */
  platform: string
  supported: boolean
  pid: number
}

/** 最新 GitHub Release 的摘要；下载地址只保留在服务端。 */
export interface UpdateReleaseInfo {
  tag: string
  version: string
  published_at: string
  html_url: string
  /** 当前平台归档的文件名；该版本没有对应包时为空。 */
  asset_name: string
  /** 归档字节数，不是解压后的可执行文件大小。 */
  asset_size: number
  /** 本地已缓存的分片字节数，大于 0 时支持断点续传。 */
  downloaded_bytes?: number
}

export interface UpdateCheckResult {
  current: UpdateCurrentInfo
  latest: UpdateReleaseInfo | null
  has_update: boolean
  /** 用户级说明：无法连接 GitHub / 检查失败；接口本身仍为 200。 */
  error: string
  checked_at: number
  releases_url: string
}

export type UpdatePhase =
  | 'idle'
  | 'downloading'
  | 'verifying'
  | 'installing'
  | 'restarting'
  | 'error'

export interface UpdateState {
  phase: UpdatePhase
  tag: string
  received: number
  total: number | null
  /** 当前实时下载速率（字节/秒）；非下载阶段或等待响应时为 0。 */
  speed?: number
  /** 本次下载是否启用了断点续传。 */
  resumed?: boolean
  /** 断点续传的起始字节偏移量。 */
  resumed_from?: number
  error: string
  started_at: number
}

export interface LogEntry {
  time: string
  level: string
  message: string
  attrs?: Record<string, unknown>
}

export interface LogSocketMessage {
  type: 'snapshot' | 'log'
  entries?: LogEntry[]
  entry?: LogEntry
}

export interface AuthStatus {
  initialized: boolean
}

export interface AuthProfile {
  username: string
  expires_at: string
}

export interface WSTicket {
  ticket: string
  expires_in: number
}

export interface SecuritySettings {
  token_ttl_minutes: number
  allow_public_admin: boolean
  allowed_cidrs: string[]
  login_max_attempts: number
  login_lock_minutes: number
}

/** 管理控制台监听器状态；端口修改后由后端热切换监听器。 */
export interface AdminListenerState {
  enabled: boolean
  port: number
  address: string
  tls: boolean
}

export interface SecuritySettingsState extends SecuritySettings {
  current_ip: string
  current_ip_allowed: boolean
  runtime_allow_public: boolean
  admin: AdminListenerState
}

export type SecuritySettingsInput = SecuritySettings

export type BackupMode = 'merge' | 'replace'

export interface BackupCounts {
  providers: number
  hosts: number
  streams: number
  certificates: number
  ddns: number
  tunnels: number
}

/** 导入文件只用于本地预览；字段级校验由后端完成。 */
export interface BackupDocument {
  format: string
  version: number
  created_at: string
  app_version: string
  providers: unknown[]
  hosts: unknown[]
  streams: unknown[]
  certificates: unknown[]
  ddns: unknown[]
  tunnels: unknown[]
}

export interface BackupImportResult {
  mode: BackupMode
  imported: BackupCounts
  warnings?: string[]
}
