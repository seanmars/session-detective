<script lang="ts" setup>
import {computed, ref} from 'vue'
import {hideTooltip, type MeasureKey, type Row, short, showTooltip} from '../usage'

// One dimension as a list of its values, each with a thin bar. A click adds or removes the value in the filter.
const props = defineProps<{
  title: string
  rows: Row[]
  measure: MeasureKey
  selected: string[]
  ranked: boolean // largest first; false keeps the order of the keys
}>()
const emit = defineEmits<{ toggle: [key: string], clear: [] }>()

const LIMIT = 6
const showAll = ref(false)

const sorted = computed(() =>
    props.ranked ? [...props.rows].sort((a, b) => b[props.measure] - a[props.measure]) : props.rows)
// A selected value stays visible, also when it is past the limit.
const visible = computed(() => showAll.value
    ? sorted.value
    : sorted.value.filter((r, i) => i < LIMIT || props.selected.includes(r.key)))
const hidden = computed(() => sorted.value.length - visible.value.length)
const largest = computed(() => Math.max(1, ...props.rows.map(r => r[props.measure])))
const isQuiet = (key: string) => props.selected.length > 0 && !props.selected.includes(key)
</script>

<template>
  <section class="facet">
    <h2>
      <span>{{ title }}</span>
      <button v-if="selected.length" class="quiet" @click="emit('clear')">清除</button>
    </h2>

    <p v-if="!rows.length" class="soft none">沒有資料</p>

    <button v-for="row in visible" :key="row.key" :aria-pressed="selected.includes(row.key)"
            :class="{dim: isQuiet(row.key), on: selected.includes(row.key)}" class="value"
            @blur="hideTooltip" @click="emit('toggle', row.key)" @focus="showTooltip($event, row.key, row)"
            @pointerleave="hideTooltip" @pointermove="showTooltip($event, row.key, row)">
      <span class="line">
        <span :title="row.key" class="name">{{ row.key }}</span>
        <span class="num">{{ short(row[measure]) }}</span>
      </span>
      <span class="track"><span :style="{width: (row[measure] / largest * 100) + '%'}" class="bar"></span></span>
    </button>

    <button v-if="hidden > 0" class="quiet more" @click="showAll = true">顯示其餘 {{ hidden }} 個</button>
    <button v-else-if="showAll && sorted.length > LIMIT" class="quiet more" @click="showAll = false">只顯示前 {{ LIMIT }} 個</button>
  </section>
</template>

<style scoped>
.facet {
  padding: 14px 0 12px;
  border-top: 1px solid var(--line);
}

h2 {
  margin: 0 0 6px;
  font-size: var(--size-text);
  font-weight: 600;
  display: flex;
  justify-content: space-between;
  align-items: baseline;
}

h2 .quiet {
  font-weight: 400;
}

.none {
  margin: 0;
}

/* The whole row is the hit target. */
.value {
  display: block;
  width: calc(100% + 16px);
  padding: 5px 8px 6px;
  margin: 0 -8px;
  border: 0;
  border-radius: 5px;
  background: none;
  text-align: left;
}

.value:hover {
  background: var(--raised);
}

.line {
  display: flex;
  justify-content: space-between;
  gap: 10px;
}

.name {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.track {
  display: block;
  height: 3px;
  margin-top: 4px;
  background: rgba(35, 80, 90, 0.6);
  border-radius: 2px;
}

.bar {
  display: block;
  height: 100%;
  min-width: 2px;
  background: var(--lamp);
  border-radius: 2px;
  transition: width 0.25s ease-out, background-color 0.18s;
}

/* With a selection in this dimension, the values outside it step back. */
.value.dim {
  color: var(--ink-soft);
}

.value.dim .bar {
  background: var(--mark-quiet);
}

.value.on .name {
  font-weight: 600;
}

.value.on .name::before {
  content: "";
  display: inline-block;
  width: 7px;
  height: 7px;
  margin-right: 7px;
  border-radius: 50%;
  background: var(--lamp);
}

.more {
  margin-top: 6px;
  font-size: var(--size-small);
}
</style>
