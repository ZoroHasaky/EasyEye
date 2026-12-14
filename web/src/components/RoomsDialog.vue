<script setup lang="ts">
import { NButton, NInput, NModal, NPopconfirm, useMessage } from 'naive-ui'
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, toApiError } from '@/api/client'
import { errorMessage } from '@/api/errors'
import RoundIconButton from '@/components/ui/RoundIconButton.vue'
import type { Room } from '@/stores/cameras'

// 管理房间：新建、重命名、排序、删除（docs/03 §3.1）。每次修改后通知父页面重新拉取。
const props = defineProps<{ show: boolean; rooms: Room[] }>()
const emit = defineEmits<{ 'update:show': [boolean]; changed: [] }>()
const { t, te } = useI18n()
const message = useMessage()

const newName = ref('')
const editingId = ref<number>()
const editName = ref('')
const busy = ref(false)

async function run(fn: () => Promise<unknown>) {
  busy.value = true
  try {
    await fn()
    emit('changed')
    return true
  } catch (e) {
    message.error(errorMessage(toApiError(e), t, te))
    return false
  } finally {
    busy.value = false
  }
}

async function add() {
  const name = newName.value.trim()
  if (!name) return
  const ok = await run(async () => {
    const { error } = await api.POST('/rooms', { body: { name } })
    if (error) throw toApiError(error)
  })
  if (ok) newName.value = ''
}

function startEdit(r: Room) {
  editingId.value = r.id
  editName.value = r.name
}

async function rename(r: Room) {
  const name = editName.value.trim()
  if (!name || name === r.name) {
    editingId.value = undefined
    return
  }
  const ok = await run(async () => {
    const { error } = await api.PATCH('/rooms/{id}', { params: { path: { id: r.id } }, body: { name } })
    if (error) throw toApiError(error)
  })
  if (ok) {
    editingId.value = undefined
    message.success(t('rooms.renamed'))
  }
}

async function remove(r: Room) {
  await run(async () => {
    const { error, response } = await api.DELETE('/rooms/{id}', { params: { path: { id: r.id } } })
    if (error || !response.ok) throw toApiError(error)
  })
}

async function move(i: number, d: -1 | 1) {
  const ids = props.rooms.map((r) => r.id)
  const j = i + d
  if (j < 0 || j >= ids.length) return
  ;[ids[i], ids[j]] = [ids[j]!, ids[i]!]
  await run(async () => {
    const { error, response } = await api.PUT('/rooms/order', { body: { ids } })
    if (error || !response.ok) throw toApiError(error)
  })
}
</script>

<template>
  <NModal
    :show="show"
    preset="card"
    :title="t('rooms.title')"
    class="rooms-dialog"
    data-test="rooms-dialog"
    @update:show="emit('update:show', $event)"
  >
    <div class="add">
      <NInput
        v-model:value="newName"
        :maxlength="16"
        :placeholder="t('rooms.namePlaceholder')"
        data-test="room-name"
        @keyup.enter="add"
      />
      <NButton type="primary" :disabled="!newName.trim() || busy" data-test="room-add" @click="add">
        {{ t('common.add') }}
      </NButton>
    </div>
    <div v-if="rooms.length === 0" class="empty">{{ t('rooms.empty') }}</div>
    <div v-else class="room-box">
      <div v-for="(r, i) in rooms" :key="r.id" class="room" :data-test="`room-row-${r.id}`">
        <NInput
          v-if="editingId === r.id"
          v-model:value="editName"
          size="small"
          :maxlength="16"
          autofocus
          @keyup.enter="rename(r)"
          @blur="rename(r)"
        />
        <span v-else class="name">{{ r.name }}</span>
        <span class="ops">
          <RoundIconButton
            icon="arrow_upward"
            :label="t('common.moveUp')"
            variant="plain"
            :size="30"
            :icon-size="16"
            :disabled="i === 0 || busy"
            @click="move(i, -1)"
          />
          <RoundIconButton
            icon="arrow_downward"
            :label="t('common.moveDown')"
            variant="plain"
            :size="30"
            :icon-size="16"
            :disabled="i === rooms.length - 1 || busy"
            @click="move(i, 1)"
          />
          <RoundIconButton
            icon="edit"
            :label="t('common.edit')"
            variant="plain"
            :size="30"
            :icon-size="16"
            @click="startEdit(r)"
          />
          <NPopconfirm @positive-click="remove(r)">
            <template #trigger>
              <RoundIconButton
                icon="delete"
                :label="t('common.delete')"
                variant="plain"
                :size="30"
                :icon-size="16"
                class="danger"
              />
            </template>
            {{ t('rooms.deleteConfirm', { name: r.name }) }}
          </NPopconfirm>
        </span>
      </div>
    </div>
  </NModal>
</template>

<style scoped>
.add {
  display: flex;
  gap: 8px;
  margin-bottom: 14px;
}
.empty {
  padding: 20px 0;
  text-align: center;
  color: var(--ee-muted);
}
.room-box {
  border: 1px solid var(--ee-line);
  border-radius: var(--ee-r-md);
  overflow: hidden;
}
.room {
  display: flex;
  align-items: center;
  gap: 8px;
  min-height: 46px;
  padding: 6px 12px;
  border-bottom: 1px solid var(--ee-line);
}
.room:last-child {
  border-bottom: 0;
}
.name {
  flex: 1;
  font-weight: 500;
}
.ops {
  margin-left: auto;
  display: flex;
  gap: 5px;
}
.danger {
  color: var(--ee-danger);
}
</style>

<style>
.rooms-dialog {
  width: min(480px, calc(100vw - 32px));
}
</style>
