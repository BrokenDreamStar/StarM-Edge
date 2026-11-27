import { authApi } from './endpoints'

/** 先换取一次性票据，再建立 WebSocket，避免长期令牌出现在 URL 中。 */
export async function openAuthedSocket(path: string): Promise<WebSocket> {
  const { ticket } = await authApi.wsTicket()
  const scheme = window.location.protocol === 'https:' ? 'wss' : 'ws'
  return new WebSocket(
    `${scheme}://${window.location.host}${path}?ticket=${encodeURIComponent(ticket)}`,
  )
}
