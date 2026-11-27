import { defineStore } from 'pinia'
import { openAuthedSocket } from '../api/socket'
import { useCertStore } from './certs'
import { useDdnsStore } from './ddns'
import { useHostStore } from './hosts'
import { useProviderStore } from './providers'
import { useStreamStore } from './streams'
import { useTunnelStore } from './tunnels'

interface ResourceMessage {
  type?: string
  resource?: string
}

const EVENTS_SOCKET_PATH = '/api/v1/ws/events'

interface Refreshable {
  loading: boolean
  refresh: () => Promise<void>
}

/**
 * 订阅后端的数据变更事件（CRUD、DDNS 同步、证书状态），收到后静默刷新对应列表。
 * 页面因此不需要轮询，也不会出现「数据变了但界面不动」的情况。
 */
export const useEventsStore = defineStore('events', () => {
  let socket: WebSocket | null = null
  let timer = 0
  let closedByUser = false
  let connectSeq = 0
  const pending = new Map<string, number>()

  function target(resource: string): Refreshable | null {
    switch (resource) {
      case 'hosts':
        return useHostStore()
      case 'providers':
        return useProviderStore()
      case 'streams':
        return useStreamStore()
      case 'certs':
        return useCertStore()
      case 'ddns':
        return useDdnsStore()
      case 'tunnels':
        return useTunnelStore()
      default:
        return null
    }
  }

  /** 正在加载时下一次刷新会被忽略，稍后再试一次，避免丢掉事件。 */
  function refreshWithRetry(store: Refreshable, attempt = 0): void {
    if (store.loading && attempt < 2) {
      window.setTimeout(() => refreshWithRetry(store, attempt + 1), 400)
      return
    }
    void store.refresh()
  }

  function schedule(resource: string): void {
    const store = target(resource)
    if (!store) return
    window.clearTimeout(pending.get(resource))
    pending.set(
      resource,
      window.setTimeout(() => {
        pending.delete(resource)
        refreshWithRetry(store)
      }, 150),
    )
  }

  function scheduleReconnect(): void {
    if (closedByUser) return
    window.clearTimeout(timer)
    timer = window.setTimeout(() => {
      void connect()
    }, 4000)
  }

  async function connect(): Promise<void> {
    closedByUser = false
    if (socket && (socket.readyState === WebSocket.OPEN || socket.readyState === WebSocket.CONNECTING)) {
      return
    }
    const seq = ++connectSeq
    let next: WebSocket
    try {
      next = await openAuthedSocket(EVENTS_SOCKET_PATH)
    } catch {
      if (seq !== connectSeq || closedByUser) return
      scheduleReconnect()
      return
    }
    if (seq !== connectSeq || closedByUser) {
      next.close()
      return
    }
    socket = next

    next.onmessage = (event) => {
      let payload: ResourceMessage
      try {
        payload = JSON.parse(String(event.data)) as ResourceMessage
      } catch {
        return
      }
      if (payload.type === 'invalidate' && payload.resource) {
        schedule(payload.resource)
      }
    }

    next.onclose = () => {
      if (socket !== next) return
      socket = null
      scheduleReconnect()
    }

    next.onerror = () => {
      if (socket === next) socket.close()
    }
  }

  function disconnect(): void {
    closedByUser = true
    connectSeq++
    window.clearTimeout(timer)
    for (const handle of pending.values()) {
      window.clearTimeout(handle)
    }
    pending.clear()
    if (socket) {
      socket.close()
      socket = null
    }
  }

  return { connect, disconnect }
})
