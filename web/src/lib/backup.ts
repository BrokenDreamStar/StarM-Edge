import type { BackupCounts, BackupDocument } from '../api/types'

export const BACKUP_FORMAT = 'starm-edge-backup'
export const BACKUP_VERSION = 1
export const MAX_BACKUP_BYTES = 16 * 1024 * 1024

const LIST_KEYS = [
  'providers',
  'hosts',
  'streams',
  'certificates',
  'ddns',
  'tunnels',
] as const

/** 只做导入前预览所需的结构检查；字段级校验由后端完成。 */
export function parseBackupDocument(text: string): BackupDocument {
  let value: unknown
  try {
    value = JSON.parse(text)
  } catch {
    throw new Error('备份文件不是有效的 JSON')
  }
  if (!value || typeof value !== 'object' || Array.isArray(value)) {
    throw new Error('备份文件内容无效')
  }
  const data = value as Record<string, unknown>
  if (data.format !== BACKUP_FORMAT) {
    throw new Error('不是 StarM-Edge 备份文件')
  }
  if (data.version !== BACKUP_VERSION) {
    throw new Error(`不支持的备份格式版本：${String(data.version ?? '未知')}`)
  }
  for (const key of LIST_KEYS) {
    if (!Array.isArray(data[key])) {
      throw new Error(`备份文件缺少 ${key} 列表`)
    }
  }
  if (typeof data.created_at !== 'string' || typeof data.app_version !== 'string') {
    throw new Error('备份文件的元信息无效')
  }
  return data as unknown as BackupDocument
}

export function countBackup(document: BackupDocument): BackupCounts {
  return {
    providers: document.providers.length,
    hosts: document.hosts.length,
    streams: document.streams.length,
    certificates: document.certificates.length,
    ddns: document.ddns.length,
    tunnels: document.tunnels.length,
  }
}
