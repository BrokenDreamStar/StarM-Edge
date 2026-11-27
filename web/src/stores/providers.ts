import { defineStore } from 'pinia'
import { providerApi } from '../api/endpoints'
import { useListState } from './resource'
import type { Provider, ProviderInput } from '../api/types'

export const useProviderStore = defineStore('providers', () => {
  const list = useListState<Provider>(providerApi.list)

  async function create(input: ProviderInput): Promise<Provider> {
    const created = await providerApi.create(input)
    list.upsert(created)
    return created
  }

  async function update(id: number, input: ProviderInput): Promise<Provider> {
    const updated = await providerApi.update(id, input)
    list.upsert(updated)
    return updated
  }

  async function remove(id: number): Promise<void> {
    await providerApi.remove(id)
    list.drop(id)
  }

  function byId(id: number): Provider | undefined {
    return list.items.value.find((row) => row.id === id)
  }

  function nameOf(id: number): string {
    return byId(id)?.name ?? `服务商 #${id}`
  }

  return { ...list, create, update, remove, byId, nameOf }
})
