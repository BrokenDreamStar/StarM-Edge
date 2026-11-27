import { defineStore } from 'pinia'
import { tunnelApi } from '../api/endpoints'
import { openAuthedSocket } from '../api/socket'
import { useListState } from './resource'
import type { Tunnel, TunnelInput } from '../api/types'

interface TunnelStatusPayload {
  type?: string
  tunnels?: Array<{ id: number; status: string }>
  id?: number
  status?: string
}

const STATUS_SOCKET_PATH = '/api/v1/ws/tunnels'

export const useTunnelStore = defineStore('tunnels', () => {
  const list = useListState<Tunnel>(tunnelApi.list)

  let statusSocket: WebSocket | null = null
  let statusTimer = 0
  let closedByUser = false
  let statusSeq = 0

  /** 只改状态字段，保留列表里其它字段与滚动位置。 */
  function applyStatus(id: number, status: string): void {
    const index = list.items.value.findIndex((row) => row.id === id)
    if (index < 0) return
    const current = list.items.value[index]
    if (!current || current.status === status) return
    const next = list.items.value.slice()
    next[index] = { ...current, status }
    list.items.value = next
  }

  function scheduleStatusReconnect(): void {
    if (closedByUser) return
    window.clearTimeout(statusTimer)
    statusTimer = window.setTimeout(() => {
      void connectStatus()
    }, 4000)
  }

  /** 订阅隧道状态推送：连接时收到整表快照，之后按变更增量更新。 */
  async function connectStatus(): Promise<void> {
    closedByUser = false
    if (statusSocket && (statusSocket.readyState === WebSocket.OPEN || statusSocket.readyState === WebSocket.CONNECTING)) {
      return
    }
    const seq = ++statusSeq
    let next: WebSocket
    try {
      next = await openAuthedSocket(STATUS_SOCKET_PATH)
    } catch {
      if (seq !== statusSeq || closedByUser) return
      scheduleStatusReconnect()
      return
    }
    if (seq !== statusSeq || closedByUser) {
      next.close()
      return
    }
    statusSocket = next

    next.onmessage = (event) => {
      let payload: TunnelStatusPayload
      try {
        payload = JSON.parse(String(event.data)) as TunnelStatusPayload
      } catch {
        return
      }
      if (payload.type === 'snapshot') {
        for (const item of payload.tunnels ?? []) {
          applyStatus(item.id, item.status)
        }
        return
      }
      if (payload.type === 'status' && typeof payload.id === 'number' && typeof payload.status === 'string') {
        applyStatus(payload.id, payload.status)
      }
    }

    next.onclose = () => {
      if (statusSocket !== next) return
      statusSocket = null
      scheduleStatusReconnect()
    }

    next.onerror = () => {
      if (statusSocket === next) statusSocket.close()
    }
  }

  function disconnectStatus(): void {
    closedByUser = true
    statusSeq++
    window.clearTimeout(statusTimer)
    if (statusSocket) {
      statusSocket.close()
      statusSocket = null
    }
  }

  async function create(input: TunnelInput): Promise<Tunnel> {
    const created = await tunnelApi.create(input)
    list.upsert(created)
    return created
  }

  async function update(id: number, input: TunnelInput): Promise<Tunnel> {
    const updated = await tunnelApi.update(id, input)
    list.upsert(updated)
    return updated
  }

  async function toggle(id: number): Promise<void> {
    list.upsert(await tunnelApi.toggle(id))
  }

  async function remove(id: number): Promise<void> {
    await tunnelApi.remove(id)
    list.drop(id)
  }

  return { ...list, create, update, toggle, remove, connectStatus, disconnectStatus }
})
