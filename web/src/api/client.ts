import type { ApiEnvelope } from './types'

const TOKEN_KEY = 'starm-edge.token'
const EXPIRY_KEY = 'starm-edge.expires-at'
const BASE = '/api/v1'

export class ApiError extends Error {
  readonly status: number

  constructor(status: number, message: string) {
    super(message)
    this.name = 'ApiError'
    this.status = status
  }
}

/** 令牌失效时广播，由外壳统一跳回登录页。 */
export const UNAUTHORIZED_EVENT = 'starm-edge:unauthorized'

export function readToken(): string | null {
  try {
    return window.localStorage.getItem(TOKEN_KEY)
  } catch {
    return null
  }
}

export function writeToken(token: string | null): void {
  try {
    if (token) {
      window.localStorage.setItem(TOKEN_KEY, token)
    } else {
      window.localStorage.removeItem(TOKEN_KEY)
      window.localStorage.removeItem(EXPIRY_KEY)
    }
  } catch {
    /* 隐私模式下忽略 */
  }
}

export function writeExpiresAt(expiresAt: string | null): void {
  try {
    if (expiresAt) {
      window.localStorage.setItem(EXPIRY_KEY, expiresAt)
    } else {
      window.localStorage.removeItem(EXPIRY_KEY)
    }
  } catch {
    /* 隐私模式下忽略 */
  }
}

/** 本地预判令牌是否到期；服务端仍会做最终校验。 */
export function tokenExpiredLocally(): boolean {
  try {
    const raw = window.localStorage.getItem(EXPIRY_KEY)
    if (!raw) return false
    const expires = Date.parse(raw)
    return Number.isFinite(expires) && expires <= Date.now()
  } catch {
    return false
  }
}

async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  const headers: Record<string, string> = {}
  if (body !== undefined) {
    headers['Content-Type'] = 'application/json'
  }
  const token = readToken()
  if (token) {
    headers.Authorization = `Bearer ${token}`
  }

  let response: Response
  try {
    response = await fetch(`${BASE}${path}`, {
      method,
      headers,
      body: body === undefined ? undefined : JSON.stringify(body),
    })
  } catch {
    throw new ApiError(0, '无法连接到网关服务，请检查网络或服务状态')
  }

  let envelope: ApiEnvelope<T> | null = null
  const text = await response.text()
  if (text) {
    try {
      envelope = JSON.parse(text) as ApiEnvelope<T>
    } catch {
      envelope = null
    }
  }

  if (!response.ok) {
    const message = envelope?.message || `请求失败（HTTP ${response.status}）`
    if (response.status === 401) {
      writeToken(null)
      window.dispatchEvent(new CustomEvent(UNAUTHORIZED_EVENT))
    }
    throw new ApiError(response.status, message)
  }

  return envelope ? envelope.data : (undefined as T)
}

export interface DownloadResult {
  blob: Blob
  filename: string
}

function filenameFromDisposition(header: string | null): string {
  if (!header) return 'starm-edge-backup.json'
  const match = /filename\s*=\s*"([^"]+)"|filename\s*=\s*([^;]+)/i.exec(header)
  return (match?.[1] ?? match?.[2] ?? '').trim() || 'starm-edge-backup.json'
}

/** 下载需要携带 Bearer 令牌的文件；错误响应仍按统一 JSON 信封解析。 */
async function requestDownload(path: string): Promise<DownloadResult> {
  const headers: Record<string, string> = {}
  const token = readToken()
  if (token) {
    headers.Authorization = `Bearer ${token}`
  }

  let response: Response
  try {
    response = await fetch(`${BASE}${path}`, { headers })
  } catch {
    throw new ApiError(0, '无法连接到网关服务，请检查网络或服务状态')
  }

  if (!response.ok) {
    let message = `请求失败（HTTP ${response.status}）`
    try {
      const text = await response.text()
      if (text) {
        const envelope = JSON.parse(text) as ApiEnvelope<unknown>
        if (envelope?.message) message = envelope.message
      }
    } catch {
      /* 非 JSON 错误响应使用默认提示 */
    }
    if (response.status === 401) {
      writeToken(null)
      window.dispatchEvent(new CustomEvent(UNAUTHORIZED_EVENT))
    }
    throw new ApiError(response.status, message)
  }

  return {
    blob: await response.blob(),
    filename: filenameFromDisposition(response.headers.get('Content-Disposition')),
  }
}

export const api = {
  get: <T>(path: string) => request<T>('GET', path),
  post: <T>(path: string, body?: unknown) => request<T>('POST', path, body),
  put: <T>(path: string, body?: unknown) => request<T>('PUT', path, body),
  patch: <T>(path: string, body?: unknown) => request<T>('PATCH', path, body),
  delete: <T>(path: string) => request<T>('DELETE', path),
  download: (path: string) => requestDownload(path),
}
