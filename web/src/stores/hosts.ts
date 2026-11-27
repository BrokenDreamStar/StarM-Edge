import { defineStore } from 'pinia'
import { hostApi } from '../api/endpoints'
import { useListState } from './resource'
import type { GatewayHost, GatewayHostInput } from '../api/types'

export const useHostStore = defineStore('hosts', () => {
  const list = useListState<GatewayHost>(hostApi.list)

  async function create(input: GatewayHostInput): Promise<GatewayHost> {
    const created = await hostApi.create(input)
    list.upsert(created)
    return created
  }

  async function update(id: number, input: GatewayHostInput): Promise<GatewayHost> {
    const updated = await hostApi.update(id, input)
    list.upsert(updated)
    return updated
  }

  async function toggle(id: number): Promise<void> {
    list.upsert(await hostApi.toggle(id))
  }

  async function remove(id: number): Promise<void> {
    await hostApi.remove(id)
    list.drop(id)
  }

  return { ...list, create, update, toggle, remove }
})
