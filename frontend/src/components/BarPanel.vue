<script lang="ts" setup>
import {computed, ref} from 'vue'
import {exact, hideTooltip, type MeasureKey, measures, type Row, short, showTooltip} from '../usage'

// Ranked horizontal bars for one dimension. A click on a bar adds or removes its value in the filter.
const props = defineProps<{
  title: string
  rows: Row[]
  measure: MeasureKey
  selected: string[]
  ranked: boolean // largest first; false keeps the order of the keys
}>()
const emit = defineEmits<{ toggle: [key: string], clear: [] }>()

const asTable = ref(false)

const sorted = computed(() =>
    props.ranked ? [...props.rows].sort((a, b) => b[props.measure] - a[props.measure]) : props.rows)
const largest = computed(() => Math.max(1, ...props.rows.map(r => r[props.measure])))
const isMuted = (key: string) => props.selected.length > 0 && !props.selected.includes(key)
</script>

<template>
  <section class="card">
    <h2>
      <span>{{ title }}</span>
      <span>
        <button v-if="selected.length" class="link" @click="emit('clear')">清除篩選</button>
        <button class="link toggle" @click="asTable = !asTable">{{ asTable ? '圖表' : '表格' }}</button>
      </span>
    </h2>

    <p v-if="!rows.length" class="secondary">沒有資料</p>

    <table v-else-if="asTable">
      <thead>
      <tr>
        <th>{{ title }}</th>
        <th v-for="m in measures" :key="m.key" class="num">{{ m.label }}</th>
      </tr>
      </thead>
      <tbody>
      <tr v-for="row in sorted" :key="row.key">
        <td>{{ row.key }}</td>
        <td v-for="m in measures" :key="m.key" class="num">{{ exact(row[m.key]) }}</td>
      </tr>
      </tbody>
    </table>

    <div v-else class="bars">
      <button v-for="row in sorted" :key="row.key" :aria-pressed="selected.includes(row.key)"
              :class="{muted: isMuted(row.key)}" class="bar-row"
              @blur="hideTooltip" @click="emit('toggle', row.key)" @focus="showTooltip($event, row.key, row)"
              @pointerleave="hideTooltip" @pointermove="showTooltip($event, row.key, row)">
        <span :title="row.key" class="label">{{ row.key }}</span>
        <span class="track">
          <span :style="{width: (row[measure] / largest * 100) + '%'}" class="bar"></span>
          <span class="value num">{{ short(row[measure]) }}</span>
        </span>
      </button>
    </div>
  </section>
</template>

<style scoped>
.toggle {
  margin-left: 10px;
}

.bars {
  display: flex;
  flex-direction: column;
  max-height: 300px;
  overflow-y: auto;
}

/* The whole row is the hit target, not only the painted bar. */
.bar-row {
  display: grid;
  grid-template-columns: minmax(90px, 38%) 1fr;
  align-items: center;
  gap: 8px;
  padding: 3px 4px;
  border: 0;
  border-radius: 4px;
  background: none;
  cursor: pointer;
  text-align: left;
}

.bar-row:hover,
.bar-row:focus-visible {
  background: var(--grid);
  outline: none;
}

.label {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.track {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
}

/* 16px thick, square at the baseline, 4px rounded at the data end. */
.bar {
  height: 16px;
  min-width: 2px;
  flex: 0 1 auto;
  background: var(--series);
  border-radius: 0 4px 4px 0;
}

.bar-row:hover .bar {
  background: var(--series-hover);
}

.muted .bar {
  background: var(--muted-mark);
}

.muted .label,
.muted .value {
  color: var(--text-secondary);
}

.value {
  flex: none;
}
</style>
