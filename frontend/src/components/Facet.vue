<script lang="ts" setup>
import {computed} from 'vue'
import {hideTooltip, type MeasureKey, newestFirst, type Row, short, showTooltip} from '../usage'

// One dimension as a list of all its values, each with a thin bar. A click adds or removes the value in the filter.
const props = defineProps<{
  title: string
  rows: Row[]
  measure: MeasureKey
  selected: string[]
  order: 'largest' | 'keys' | 'newest' // by the measure; as the keys come; or as version numbers, newest first
}>()
const emit = defineEmits<{ toggle: [key: string], clear: [] }>()

const sorted = computed(() => {
  if (props.order === 'largest') return [...props.rows].sort((a, b) => b[props.measure] - a[props.measure])
  if (props.order === 'newest') return [...props.rows].sort((a, b) => newestFirst(a.key, b.key))
  return props.rows
})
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

    <button v-for="row in sorted" :key="row.key" :aria-pressed="selected.includes(row.key)"
            :class="{dim: isQuiet(row.key), on: selected.includes(row.key)}" class="value"
            @blur="hideTooltip" @click="emit('toggle', row.key)" @focus="showTooltip($event, row.key, row)"
            @pointerleave="hideTooltip" @pointermove="showTooltip($event, row.key, row)">
      <span class="line">
        <span :title="row.key" class="name">{{ row.key }}</span>
        <span class="num">{{ short(row[measure]) }}</span>
      </span>
      <span class="track"><span :style="{width: (row[measure] / largest * 100) + '%'}" class="bar"></span></span>
    </button>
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
  background: var(--line-soft);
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
</style>
