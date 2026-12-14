<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import RoundIconButton from '@/components/ui/RoundIconButton.vue'
import { addMonths, dateKey } from '@/utils/tz'

// 月历（docs/05 §2.4）：标出有录像的日期，没有录像的日期不能选。周一开头。
const props = defineProps<{
  /** 'YYYY-MM' */
  month: string
  /** 选中的日期 'YYYY-MM-DD' */
  selected: string
  /** 有录像的日期 */
  days: string[]
  /** 今天（家庭时区），之后的日期灰显 */
  today: string
  loading?: boolean
  /** 桌面左侧常驻栏里的紧凑模式 */
  compact?: boolean
}>()
const emit = defineEmits<{ 'update:month': [string]; select: [string] }>()
const { t } = useI18n()

const weekdays = computed(() => t('playback.weekdays').split(','))

const cells = computed(() => {
  const [y, m] = props.month.split('-').map(Number) as [number, number]
  const first = new Date(Date.UTC(y, m - 1, 1))
  const lead = (first.getUTCDay() + 6) % 7 // 周一为 0
  const has = new Set(props.days)
  const out: { key: string; day: number; inMonth: boolean; has: boolean; future: boolean }[] = []
  for (let i = 0; i < 42; i++) {
    const d = new Date(Date.UTC(y, m - 1, 1 - lead + i))
    const key = dateKey(d.getUTCFullYear(), d.getUTCMonth() + 1, d.getUTCDate())
    out.push({
      key,
      day: d.getUTCDate(),
      inMonth: d.getUTCMonth() === m - 1,
      has: has.has(key),
      future: key > props.today,
    })
  }
  // 最后一行整行都是下个月时去掉
  return out.slice(0, out[35]!.inMonth ? 42 : 35)
})

const title = computed(() => {
  const [y, m] = props.month.split('-').map(Number)
  return t('playback.monthTitle', { year: y, month: m })
})
const canNext = computed(() => props.month < props.today.slice(0, 7))
</script>

<template>
  <div class="cal" :class="{ compact }" data-test="calendar">
    <div class="head">
      <RoundIconButton
        icon="chevron_left"
        :label="t('playback.prevMonth')"
        variant="plain"
        :size="28"
        :icon-size="16"
        data-test="prev-month"
        @click="emit('update:month', addMonths(month, -1))"
      />
      <span class="title ee-tabular">{{ title }}</span>
      <RoundIconButton
        icon="chevron_right"
        :label="t('playback.nextMonth')"
        variant="plain"
        :size="28"
        :icon-size="16"
        :disabled="!canNext"
        data-test="next-month"
        @click="emit('update:month', addMonths(month, 1))"
      />
    </div>
    <div class="grid" :class="{ loading }">
      <span v-for="w in weekdays" :key="w" class="wd">{{ w }}</span>
      <button
        v-for="c in cells"
        :key="c.key"
        type="button"
        class="day ee-tabular"
        :class="{ out: !c.inMonth, has: c.has, sel: c.key === selected, future: c.future }"
        :disabled="!c.has && c.key !== selected"
        :data-test="`day-${c.key}`"
        @click="emit('select', c.key)"
      >
        {{ c.day }}
      </button>
    </div>
  </div>
</template>

<style scoped>
.head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 6px;
}
.title {
  font-size: 13px;
  font-weight: 600;
}
.grid {
  display: grid;
  grid-template-columns: repeat(7, 1fr);
  gap: 2px;
  text-align: center;
}
.grid.loading {
  opacity: 0.6;
}
.wd {
  padding: 3px 0;
  font-size: 11px;
  color: var(--ee-muted);
}
/* 没有录像的日期是灰的，不能点；有录像的日期下面有一个点 */
.day {
  position: relative;
  width: 34px;
  height: 34px;
  margin: 0 auto;
  padding: 0;
  font: inherit;
  font-size: 13px;
  font-weight: 500;
  color: var(--ee-muted);
  background: none;
  border: none;
  border-radius: 9px;
  transition: background-color 0.12s ease;
}
.compact .day {
  width: 30px;
  height: 30px;
  font-size: 12px;
}
.day:not(.has) {
  opacity: 0.5;
}
.day.has {
  color: var(--ee-text);
  cursor: pointer;
}
.day.has::after {
  content: '';
  position: absolute;
  left: 50%;
  bottom: 2px;
  width: 4px;
  height: 4px;
  margin-left: -2px;
  background: var(--ee-primary);
  border-radius: 50%;
}
.day.has:hover {
  background: var(--ee-hover);
}
.day.out {
  opacity: 0.35;
}
.day.sel {
  color: var(--ee-on-primary);
  background: var(--ee-primary);
  opacity: 1;
}
.day.sel::after {
  background: var(--ee-on-primary);
}
</style>
