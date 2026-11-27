import { defineStore } from 'pinia'
import { certApi } from '../api/endpoints'
import { useListState } from './resource'
import type { Certificate, CertificateInput } from '../api/types'

export const useCertStore = defineStore('certs', () => {
  const list = useListState<Certificate>(certApi.list)

  async function create(input: CertificateInput): Promise<Certificate> {
    const created = await certApi.create(input)
    list.upsert(created)
    return created
  }

  async function renew(id: number): Promise<void> {
    list.upsert({ ...(list.items.value.find((row) => row.id === id) as Certificate), last_status: 'pending' })
    await certApi.renew(id)
  }

  async function remove(id: number): Promise<void> {
    await certApi.remove(id)
    list.drop(id)
  }

  /** 通配符匹配：alist.example.com → *.example.com */
  function matchWildcard(domain: string): Certificate | null {
    const target = domain.trim().toLowerCase()
    if (!target) return null
    const labels = target.split('.')
    if (labels.length < 2) return null
    const wildcard = `*.${labels.slice(1).join('.')}`
    return (
      list.items.value.find((cert) =>
        cert.domains
          .split(',')
          .map((item) => item.trim().toLowerCase())
          .includes(wildcard),
      ) ?? null
    )
  }

  function matchExact(domain: string): Certificate | null {
    const target = domain.trim().toLowerCase()
    if (!target) return null
    return (
      list.items.value.find((cert) =>
        cert.domains
          .split(',')
          .map((item) => item.trim().toLowerCase())
          .includes(target),
      ) ?? null
    )
  }

  return { ...list, create, renew, remove, matchWildcard, matchExact }
})
