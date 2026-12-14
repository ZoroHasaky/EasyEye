<script setup lang="ts">
import { NAlert, NButton } from 'naive-ui'
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { errorMessage } from '@/api/errors'
import type { components } from '@/api/schema'

type ProbeResult = components['schemas']['ProbeResult']
type StreamInfo = components['schemas']['StreamInfo']

// 连接测试的结果（docs/03 §3.2）
const props = defineProps<{ result: ProbeResult; busy?: boolean }>()
defineEmits<{ rerun: [] }>()
const { t, te } = useI18n()

function describe(s?: StreamInfo): string {
  const v = s?.video
  if (!v) return '-'
  const parts = [v.codec === 'H264' ? 'H.264' : 'H.265', `${v.width}×${v.height}`]
  if (v.fps) parts.push(`${Math.round(v.fps * 10) / 10} fps`)
  if (v.keyframeInterval) {
    const s = Math.round(v.keyframeInterval * 10) / 10
    parts.push(
      v.keyframeIntervalIsMin ? t('cameras.probe.keyframeMin', { s }) : t('cameras.probe.keyframe', { s }),
    )
  }
  return parts.join(' · ')
}

const rows = computed(() => {
  const r = props.result
  const out: { label: string; value: string; ok: boolean; test: string }[] = [
    {
      label: t('cameras.probe.main'),
      value: r.main.ok
        ? describe(r.main.info)
        : errorMessage(r.main.error ?? { code: 'unknown', message: '' }, t, te),
      ok: r.main.ok,
      test: 'probe-main',
    },
  ]
  if (r.sub) {
    out.push({
      label: t('cameras.probe.sub'),
      value: r.sub.ok
        ? describe(r.sub.info)
        : errorMessage(r.sub.error ?? { code: 'unknown', message: '' }, t, te),
      ok: r.sub.ok,
      test: 'probe-sub',
    })
  }
  if (r.main.ok) {
    const a = r.main.info?.audio
    out.push({
      label: t('cameras.probe.audio'),
      value: a ? `${a.codec} · ${a.sampleRate} Hz` : t('cameras.probe.noAudio'),
      ok: true,
      test: 'probe-audio',
    })
    const b = !!r.main.info?.video?.bFrames || !!r.sub?.info?.video?.bFrames
    out.push({
      label: t('cameras.probe.bFrames'),
      value: b ? t('cameras.probe.bFramesYes') : t('cameras.probe.bFramesNo'),
      ok: !b,
      test: 'probe-bframes',
    })
  }
  return out
})
</script>

<template>
  <div class="probe">
    <NAlert
      v-if="result.hints.length"
      type="warning"
      :title="t('cameras.probe.hintsTitle')"
      data-test="hints"
    >
      <p v-for="h in result.hints" :key="h" class="hint">{{ t(`cameras.probe.hints.${h}`) }}</p>
      <NButton text type="primary" :loading="busy" @click="$emit('rerun')">{{
        t('cameras.probe.rerun')
      }}</NButton>
    </NAlert>
    <div class="box">
      <div class="title">
        <span>{{ t('cameras.probe.result') }}</span>
        <span class="ee-spill" :class="result.main.ok ? 'ok' : 'bad'" data-test="probe-status">
          {{ result.main.ok ? t('cameras.probe.ok') : t('cameras.probe.failed') }}
        </span>
      </div>
      <div class="rows">
        <div v-for="r in rows" :key="r.label" class="row" :data-test="r.test">
          <span class="label">{{ r.label }}</span>
          <span class="value" :class="{ bad: !r.ok }">{{ r.value }}</span>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.probe {
  display: flex;
  flex-direction: column;
  gap: 12px;
}
.hint {
  margin: 0 0 6px;
}
.box {
  padding: 14px 16px;
  background: var(--ee-surface-subtle);
  border: 1px solid var(--ee-line);
  border-radius: var(--ee-r-md);
}
.title {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  margin-bottom: 10px;
  font-weight: 600;
}
.rows {
  display: flex;
  flex-direction: column;
  gap: 6px;
}
.row {
  display: flex;
  gap: 14px;
  padding: 6px 10px;
  font-size: 13px;
  background: var(--ee-surface);
  border: 1px solid var(--ee-line);
  border-radius: var(--ee-r-sm);
}
.label {
  flex: none;
  width: 60px;
  color: var(--ee-muted);
}
.value {
  font-weight: 500;
}
.bad {
  color: var(--ee-danger);
}
</style>
