import { defineStore } from 'pinia'
import { streamApi } from '../api/endpoints'
import { useListState } from './resource'
import type { StreamForward, StreamForwardInput } from '../api/types'

export const useStreamStore = defineStore('streams', () => {
  const list = useListState<StreamForward>(streamApi.list)

  async function create(input: StreamForwardInput): Promise<StreamForward> {
    const created = await streamApi.create(input)
    list.upsert(created)
    return created
  }

  async function update(id: number, input: StreamForwardInput): Promise<StreamForward> {
    const updated = await streamApi.update(id, input)
    list.upsert(updated)
    return updated
  }

  async function toggle(id: number): Promise<void> {
    list.upsert(await streamApi.toggle(id))
  }

  async function remove(id: number): Promise<void> {
    await streamApi.remove(id)
    list.drop(id)
  }

  return { ...list, create, update, toggle, remove }
})
