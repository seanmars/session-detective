<script lang="ts" setup>
import {computed, ref} from 'vue'
import {exact, hideTooltip, type MeasureKey, measures, type Row, short, showTooltip} from '../usage'

// Columns over time: one per local day. A click on a column sets the date range to that day.
const props = defineProps<{
  rows: Row[]
  measure: MeasureKey
}>()
const emit = defineEmits<{ pick: [day: string] }>()

const asTable = ref(false)
const largest = computed(() => Math.max(1, ...props.rows.map(r => r[props.measure])))
// Label about eight days, and always the first and the last.
const labelEvery = computed(() => Math.max(1, Math.ceil(props.rows.length / 8)))
const hasLabel = (i: number) => i === props.rows.length - 1 || (i % labelEvery.value === 0 && props.rows.length - 1 - i >= labelEvery.value / 2)
</script>

<template>
  <section class="card">
    <h2>
      <span>日期 <span class="secondary">(本地時區, 最大值 {{ short(largest) }})</span></span>
      <button class="link" @click="asTable = !asTable">{{ asTable ? '圖表' : '表格' }}</button>
    </h2>

    <p v-if="!rows.length" class="secondary">沒有資料</p>

    <div v-else-if="asTable" class="scroll">
      <table>
        <thead>
        <tr>
          <th>日期</th>
          <th v-for="m in measures" :key="m.key" class="num">{{ m.label }}</th>
        </tr>
        </thead>
        <tbody>
        <tr v-for="row in rows" :key="row.key">
          <td>{{ row.key }}</td>
          <td v-for="m in measures" :key="m.key" class="num">{{ exact(row[m.key]) }}</td>
        </tr>
        </tbody>
      </table>
    </div>

    <div v-else class="plot">
      <button v-for="(row, i) in rows" :key="row.key" :aria-label="row.key" class="slot"
              @blur="hideTooltip" @click="emit('pick', row.key)" @focus="showTooltip($event, row.key, row)"
              @pointerleave="hideTooltip" @pointermove="showTooltip($event, row.key, row)">
        <span class="column-area">
          <span :style="{height: (row[measure] / largest * 100) + '%'}" class="column"></span>
        </span>
        <span class="tick secondary">{{ hasLabel(i) ? row.key.slice(5) : '' }}</span>
      </button>
    </div>
  </section>
</template>

<style scoped>
.scroll {
  max-height: 220px;
  overflow-y: auto;
}

.plot {
  display: flex;
  align-items: stretch;
  height: 190px;
  gap: 2px;
}

/* The slot is the hit target: the full height of the plot, wider than the column. */
.slot {
  flex: 1 1 0;
  min-width: 0;
  display: flex;
  flex-direction: column;
  align-items: center;
  padding: 0;
  border: 0;
  background: none;
  cursor: pointer;
}

.slot:hover,
.slot:focus-visible {
  background: var(--grid);
  outline: none;
}

.column-area {
  flex: 1;
  width: 100%;
  display: flex;
  align-items: flex-end;
  justify-content: center;
  border-bottom: 1px solid var(--baseline);
}

/* At most 24px wide, square at the baseline, 4px rounded at the data end. */
.column {
  width: 100%;
  max-width: 24px;
  min-height: 1px;
  background: var(--series);
  border-radius: 4px 4px 0 0;
}

.slot:hover .column {
  background: var(--series-hover);
}

.tick {
  height: 18px;
  line-height: 18px;
  font-size: 11px;
  white-space: nowrap;
  font-variant-numeric: tabular-nums;
}
</style>
