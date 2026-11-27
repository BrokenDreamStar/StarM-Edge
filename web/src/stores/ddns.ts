import { defineStore } from 'pinia'
import { ddnsApi } from '../api/endpoints'
import { useListState } from './resource'
import type { DdnsTask, DdnsTaskInput } from '../api/types'

export const useDdnsStore = defineStore('ddns', () => {
  const list = useListState<DdnsTask>(ddnsApi.list)

  async function create(input: DdnsTaskInput): Promise<DdnsTask> {
    const created = await ddnsApi.create(input)
    list.upsert(created)
    return created
  }

  async function update(id: number, input: DdnsTaskInput): Promise<DdnsTask> {
    const updated = await ddnsApi.update(id, input)
    list.upsert(updated)
    return updated
  }

  async function sync(id: number): Promise<void> {
    await ddnsApi.sync(id)
  }

  async function remove(id: number): Promise<void> {
    await ddnsApi.remove(id)
    list.drop(id)
  }

  return { ...list, create, update, sync, remove }
})
