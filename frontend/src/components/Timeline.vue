<script lang="ts" setup>
import {computed, ref} from 'vue'
import {daysBetween, hideTooltip, type MeasureKey, type Row, short, showTooltip, zero} from '../usage'

// The usage of every day, on a continuous date axis. Dragging across it selects a date range.
// rows is sparse (only days with data) and is not filtered by date: the selected range is shown by light.
const props = defineProps<{
  rows: Row[]
  measure: MeasureKey
  from: string
  to: string
  first: string // the first and the last day of all the data: the axis does not move when a filter changes
  last: string
}>()
const emit = defineEmits<{ select: [from: string, to: string] }>()

const byDay = computed(() => new Map(props.rows.filter(r => /^\d{4}-/.test(r.key)).map(r => [r.key, r])))
const allDays = computed(() => props.first && props.last ? daysBetween(props.first, props.last) : [])

// One old day would stretch the axis over months of nothing. So the axis shows the most recent days,
// until the person asks for all of them or the selected range starts earlier.
const RECENT = 60
const showAll = ref(false)
const isCut = computed(() => allDays.value.length > RECENT)
const days = computed(() => {
  const recent = allDays.value.slice(-RECENT)
  const selectionIsEarlier = props.from !== '' && recent.length > 0 && props.from < recent[0]
  return showAll.value || selectionIsEarlier ? allDays.value : recent
})
const showsAll = computed(() => days.value.length === allDays.value.length)

function toggleSpan() {
  if (showsAll.value) {
    // Going back to the recent days drops a selection that starts before them.
    showAll.value = false
    const recent = allDays.value.slice(-RECENT)
    if (props.from !== '' && props.from < recent[0]) emit('select', '', '')
  } else {
    showAll.value = true
  }
}
const value = (day: string) => byDay.value.get(day)?.[props.measure] ?? 0
const largest = computed(() => Math.max(1, ...days.value.map(value)))

// The month labels under the axis, at the first day of each month.
const months = computed(() => {
  const n = days.value.length
  return days.value
      .map((day, i) => ({day, i}))
      .filter(({day, i}) => day.endsWith('-01') || i === 0)
      .map(({day, i}) => ({left: (i / n) * 100, label: `${Number(day.slice(5, 7))} 月 ${Number(day.slice(8))} 日`, first: i === 0}))
      // The first day's label gives way when a month starts right after it.
      .filter((m, at, all) => !(m.first && all[at + 1] && all[at + 1].left - m.left < 7))
})

// The drag in progress: two indexes into days.
const plot = ref<HTMLElement | null>(null)
const drag = ref<{ a: number, b: number } | null>(null)

function indexAt(event: PointerEvent): number {
  const box = plot.value!.getBoundingClientRect()
  const i = Math.floor(((event.clientX - box.left) / box.width) * days.value.length)
  return Math.max(0, Math.min(days.value.length - 1, i))
}

function start(event: PointerEvent) {
  if (event.button !== 0 || !days.value.length) return
  plot.value!.setPointerCapture(event.pointerId)
  const i = indexAt(event)
  drag.value = {a: i, b: i}
}

function move(event: PointerEvent) {
  if (!days.value.length) return
  const i = indexAt(event)
  if (drag.value) drag.value.b = i
  const day = days.value[i]
  showTooltip(event, day, byDay.value.get(day) ?? zero())
}

function end() {
  if (!drag.value) return
  const lo = Math.min(drag.value.a, drag.value.b), hi = Math.max(drag.value.a, drag.value.b)
  drag.value = null
  emit('select', days.value[lo], days.value[hi])
}

function isLit(day: string, i: number): boolean {
  if (drag.value) return i >= Math.min(drag.value.a, drag.value.b) && i <= Math.max(drag.value.a, drag.value.b)
  return (!props.from || day >= props.from) && (!props.to || day <= props.to)
}
</script>

<template>
  <div class="timeline">
    <p v-if="!days.length" class="soft empty">還沒有任何一天有資料.</p>
    <template v-else>
      <span class="top soft num">{{ short(largest) }}</span>
      <div ref="plot" :class="{dragging: drag}" class="plot" @pointercancel="end" @pointerdown="start"
           @pointerleave="hideTooltip" @pointermove="move" @pointerup="end">
        <span v-for="(day, i) in days" :key="day" :class="{lit: isLit(day, i)}" class="slot">
          <span :style="{height: (value(day) / largest * 100) + '%'}" class="bar"></span>
        </span>
      </div>
      <div class="months soft">
        <span v-for="m in months" :key="m.left" :style="{left: m.left + '%'}">{{ m.label }}</span>
      </div>
      <p v-if="isCut" class="span soft">
        <template v-if="showsAll">顯示自 {{ allDays[0] }} 起的全部日期.</template>
        <template v-else>顯示最近 {{ RECENT }} 天. 最早的資料在 {{ allDays[0] }}.</template>
        <button class="quiet" @click="toggleSpan">{{ showsAll ? '只顯示最近 ' + RECENT + ' 天' : '顯示全部日期' }}</button>
      </p>
    </template>
  </div>
</template>

<style scoped>
.timeline {
  position: relative;
  padding-top: 4px;
}

.empty {
  margin: 0;
  height: 168px;
  display: flex;
  align-items: center;
}

/* The scale: the largest day's value, at the level of the tallest bar. */
.top {
  position: absolute;
  top: 0;
  right: 0;
  font-size: var(--size-small);
  border-bottom: 1px dashed var(--line);
  width: 100%;
  padding-bottom: 1px;
  pointer-events: none;
}

.plot {
  display: flex;
  align-items: stretch;
  height: 150px;
  margin-top: 18px;
  border-bottom: 1px solid var(--line);
  cursor: crosshair;
  touch-action: none;
  user-select: none;
}

.slot {
  flex: 1 1 0;
  min-width: 0;
  display: flex;
  align-items: flex-end;
  padding: 0 1px;
}

.plot:hover .slot:hover,
.dragging .slot.lit {
  background: rgba(245, 184, 61, 0.09);
}

/* Square at the baseline, rounded at the data end. A day outside the selected range is quiet. */
.bar {
  width: 100%;
  max-width: 26px;
  margin: 0 auto;
  min-height: 0;
  background: var(--mark-quiet);
  border-radius: 2px 2px 0 0;
  transition: background-color 0.18s;
}

.lit .bar {
  background: var(--lamp);
}

.slot:hover .bar {
  background: var(--lamp-strong);
}

.months {
  position: relative;
  height: 20px;
  font-size: var(--size-small);
}

.span {
  margin: 4px 0 0;
  font-size: var(--size-small);
}

.span .quiet {
  margin-left: 8px;
}

.months span {
  position: absolute;
  top: 4px;
  padding-left: 5px;
  border-left: 1px solid var(--line);
  white-space: nowrap;
}
</style>
