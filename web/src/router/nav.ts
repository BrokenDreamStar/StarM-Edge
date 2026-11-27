import {
  ArrowLeftRight,
  Cloud,
  FileText,
  Globe,
  KeyRound,
  LayoutDashboard,
  Network,
  Router,
  ScrollText,
  Settings,
  ShieldCheck,
} from 'lucide-vue-next'
import type { Component } from 'vue'

export interface NavItem {
  path: string
  label: string
  icon: Component
  group: string
  footer?: boolean
}

/** 导航分组：概览 / 网关与服务 / 内网穿透 / 域名与证书。 */
export const NAV_ITEMS: NavItem[] = [
  {
    path: '/overview',
    label: '概览',
    icon: LayoutDashboard,
    group: '',
  },
  {
    path: '/sites',
    label: '网页部署',
    icon: FileText,
    group: '网关与服务',
  },
  {
    path: '/proxy',
    label: '反向代理',
    icon: Router,
    group: '网关与服务',
  },
  {
    path: '/streams',
    label: '端口转发',
    icon: ArrowLeftRight,
    group: '网关与服务',
  },
  {
    path: '/cf-tunnels',
    label: 'Cloudflare Tunnel',
    icon: Cloud,
    group: '内网穿透',
  },
  {
    path: '/frp',
    label: 'frp',
    icon: Network,
    group: '内网穿透',
  },
  {
    path: '/dns-accounts',
    label: 'DNS 账户',
    icon: KeyRound,
    group: '域名与证书',
  },
  {
    path: '/ddns',
    label: 'DDNS',
    icon: Globe,
    group: '域名与证书',
  },
  {
    path: '/certificates',
    label: 'SSL/TLS 证书',
    icon: ShieldCheck,
    group: '域名与证书',
  },
  {
    path: '/logs',
    label: '日志',
    icon: ScrollText,
    group: '',
    footer: true,
  },
  {
    path: '/settings',
    label: '设置',
    icon: Settings,
    group: '',
    footer: true,
  },
]
