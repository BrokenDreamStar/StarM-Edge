import { createRouter, createWebHistory } from 'vue-router'
import AppShell from '../layouts/AppShell.vue'
import { useAuthStore } from '../stores/auth'

const router = createRouter({
  history: createWebHistory(),
  routes: [
    {
      path: '/login',
      name: 'login',
      component: () => import('../views/LoginView.vue'),
      meta: { public: true, title: '登录' },
    },
    {
      path: '/setup',
      name: 'setup',
      component: () => import('../views/SetupView.vue'),
      meta: { public: true, title: '初始化' },
    },
    {
      path: '/',
      component: AppShell,
      children: [
        { path: '', redirect: '/overview' },
        {
          path: 'overview',
          name: 'overview',
          component: () => import('../views/OverviewView.vue'),
          meta: { title: '概览' },
        },
        {
          path: 'logs',
          name: 'logs',
          component: () => import('../views/LogView.vue'),
          meta: { title: '日志' },
        },
        {
          path: 'proxy',
          name: 'proxy',
          component: () => import('../views/GatewayView.vue'),
          meta: {
            title: '反向代理',
            subtitle: '把域名流量转发到内网 HTTP 服务，支持 WebSocket 与 SSE',
            hostType: 'reverse_proxy',
          },
        },
        {
          path: 'sites',
          name: 'sites',
          component: () => import('../views/GatewayView.vue'),
          meta: {
            title: '网页部署',
            subtitle: '托管本机静态目录，可开启 SPA 回退与 Gzip 压缩',
            hostType: 'static_site',
          },
        },
        {
          path: 'streams',
          name: 'streams',
          component: () => import('../views/StreamView.vue'),
          meta: { title: '端口转发', subtitle: 'TCP / UDP 端口透传，监听后立即生效' },
        },
        {
          path: 'cf-tunnels',
          name: 'cf-tunnels',
          component: () => import('../views/TunnelView.vue'),
          meta: {
            title: 'Cloudflare Tunnel',
            subtitle: '经由 Cloudflare Zero Trust 安全暴露内网服务',
            tunnelType: 'cf_tunnel',
          },
        },
        {
          path: 'frp',
          name: 'frp',
          component: () => import('../views/TunnelView.vue'),
          meta: {
            title: 'frp',
            subtitle: '通过自建 frps 服务端建立反向隧道',
            tunnelType: 'frp',
          },
        },
        {
          path: 'dns-accounts',
          name: 'dns-accounts',
          component: () => import('../views/DnsAccountView.vue'),
          meta: { title: 'DNS账户', subtitle: 'DDNS 与 ACME 共用的 DNS 服务商凭据' },
        },
        {
          path: 'ddns',
          name: 'ddns',
          component: () => import('../views/DdnsView.vue'),
          meta: { title: 'DDNS', subtitle: '出口 IP 变化时自动同步 DNS 记录' },
        },
        {
          path: 'certificates',
          name: 'certificates',
          component: () => import('../views/CertKeyView.vue'),
          meta: { title: 'SSL/TLS 证书', subtitle: 'ACME 自动签发与续期，凭据加密存储' },
        },
        {
          path: 'settings',
          name: 'settings',
          component: () => import('../views/SettingsView.vue'),
          meta: { title: '设置', subtitle: '账户设置、访问设置与数据备份' },
        },
        { path: 'gateway', redirect: '/proxy' },
        { path: 'tunnels', redirect: '/frp' },
        { path: 'ddns-tasks', redirect: '/ddns' },
      ],
    },
    {
      path: '/:pathMatch(.*)*',
      redirect: '/overview',
    },
  ],
  scrollBehavior: () => ({ top: 0 }),
})

router.beforeEach(async (to) => {
  const auth = useAuthStore()
  await auth.ensureStatus()

  if (auth.initialized === false) {
    return to.name === 'setup' ? true : { name: 'setup' }
  }

  if (to.name === 'setup') {
    return auth.hasSession ? { name: 'overview' } : { name: 'login' }
  }

  if (to.meta.public) {
    return auth.hasSession ? { name: 'overview' } : true
  }

  if (!auth.hasSession) {
    if (auth.isAuthenticated) auth.logout()
    return { name: 'login', query: { redirect: to.fullPath } }
  }

  await auth.ensureProfile()
  if (!auth.hasSession) {
    return { name: 'login', query: { redirect: to.fullPath } }
  }
  return true
})

router.afterEach((to) => {
  const title = typeof to.meta.title === 'string' ? to.meta.title : ''
  document.title = title && !to.meta.public ? `${title} · StarM-Edge` : 'StarM-Edge 控制台'
})

export default router
