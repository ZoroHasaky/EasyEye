import { defineStore } from 'pinia'
import { computed, ref } from 'vue'
import { api, notifyUnauthorized, toApiError } from '@/api/client'
import { EventStream, eventsUrl, type ServerEvent } from '@/api/events'
import type { components } from '@/api/schema'

export type Camera = components['schemas']['Camera']
export type Room = components['schemas']['Room']
export type StorageAlert = components['schemas']['StorageAlert']

// 摄像头、房间和实时推送。登录后的页面外壳负责 connect() / disconnect()。
// 摄像头状态由 WebSocket 推送更新（docs/03 §9.3），列表本身在增删改后调用 load() 重新拉取。
export const useCamerasStore = defineStore('cameras', () => {
  const cameras = ref<Camera[]>([])
  const rooms = ref<Room[]>([])
  const loaded = ref(false)
  const alert = ref<StorageAlert>()
  /** 实时推送是否连着。断开后自动重连，这期间摄像头状态不会更新 */
  const connected = ref(false)

  const onlineCount = computed(() => cameras.value.filter((c) => c.enabled && c.status?.online).length)

  async function load() {
    const [c, r] = await Promise.all([api.GET('/cameras'), api.GET('/rooms')])
    if (c.error || !c.data) throw toApiError(c.error)
    if (r.error || !r.data) throw toApiError(r.error)
    cameras.value = c.data
    rooms.value = r.data
    loaded.value = true
  }

  function byId(id: number): Camera | undefined {
    return cameras.value.find((c) => c.id === id)
  }

  function roomName(id: number): string | undefined {
    return rooms.value.find((r) => r.id === id)?.name
  }

  function handle(e: ServerEvent) {
    switch (e.type) {
      case 'camera.status': {
        const c = byId(e.data.id)
        if (c) c.status = e.data.status
        break
      }
      case 'system.alert':
        alert.value = e.data.level ? (e.data as StorageAlert) : undefined
        break
      case 'session.revoked':
        notifyUnauthorized()
        break
    }
  }

  let stream: EventStream | undefined
  let opened = false
  function connect() {
    if (stream) return
    opened = false
    stream = new EventStream(eventsUrl(), {
      onEvent: handle,
      onOpen: () => {
        connected.value = true
        // 第一次连上时页面已经拉取过列表；重连后重新拉取，期间的增删改才不会漏掉
        if (opened) void load().catch(() => undefined)
        opened = true
      },
      onClose: () => (connected.value = false),
    })
  }

  function disconnect() {
    stream?.close()
    stream = undefined
    connected.value = false
    alert.value = undefined
  }

  return {
    cameras,
    rooms,
    loaded,
    alert,
    connected,
    onlineCount,
    load,
    byId,
    roomName,
    handle,
    connect,
    disconnect,
  }
})
