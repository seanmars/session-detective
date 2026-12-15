<script lang="ts" setup>
import {onMounted, reactive, ref, watch} from 'vue'
import {Breakdown, Refresh, Sessions, SkippedCount, Totals} from '../wailsjs/go/main/App'
import {store} from '../wailsjs/go/models'
import BarPanel from './components/BarPanel.vue'
import DayChart from './components/DayChart.vue'
import SessionList from './components/SessionList.vue'
import {
  dimensions, emptyFilter, exact, type Filter, localDay, type ListField, type MeasureKey, type Measures, measures,
  type Row, short, toggle, tooltip, without,
} from './usage'

// The one filter state that every chart shares.
const filter = reactive<Filter>(emptyFilter())
const measure = ref<MeasureKey>('output')

const totals = ref<Measures | null>(null)
const byDay = ref<Row[]>([])
const byDimension = reactive<Record<string, Row[]>>({})
const sessions = ref<store.SessionRow[]>([])
const skipped = ref(0)

const loading = ref(true)
const status = ref('匯入來源資料中...')
const error = ref('')

const presets = [
  {label: '全部', days: 0},
  {label: '今天', days: 1},
  {label: '最近 7 天', days: 7},
  {label: '最近 30 天', days: 30},
  {label: '最近 90 天', days: 90},
]

function setPreset(days: number) {
  filter.to = ''
  if (days === 0) {
    filter.from = ''
    return
  }
  const from = new Date()
  from.setDate(from.getDate() - (days - 1))
  filter.from = localDay(from)
}

// The three sources are always offered, also one that has no data yet.
const sources = [
  {key: 'claude-code', label: 'Claude Code'},
  {key: 'codex', label: 'Codex'},
  {key: 'antigravity', label: 'Antigravity'},
]

// Show one source alone. key '' shows all of them.
function showSource(key: string) {
  filter.sources = key ? [key] : []
}

const isSource = (key: string) => key ? filter.sources.length === 1 && filter.sources[0] === key : filter.sources.length === 0

function pickDay(day: string) {
  filter.from = day
  filter.to = day
}

function clearAll() {
  Object.assign(filter, emptyFilter())
}

const isFiltered = () => filter.from !== '' || filter.to !== '' || dimensions.some(d => filter[d.field].length > 0)

let latest = 0

async function load() {
  const mine = ++latest
  loading.value = true
  try {
    const snapshot: Filter = JSON.parse(JSON.stringify(filter))
    const [total, days, skippedCount, sessionRows, ...perDimension] = await Promise.all([
      Totals(snapshot),
      Breakdown(snapshot, 'day'),
      SkippedCount(),
      Sessions(snapshot),
      ...dimensions.map(d => Breakdown(without(snapshot, d.field), d.name)),
    ])
    if (mine !== latest) return // a newer filter is already loading
    totals.value = total
    byDay.value = days
    skipped.value = skippedCount
    sessions.value = sessionRows
    dimensions.forEach((d, i) => byDimension[d.name] = perDimension[i])
    error.value = ''
  } catch (e) {
    error.value = String(e)
  } finally {
    if (mine === latest) loading.value = false
  }
}

async function refresh() {
  loading.value = true
  status.value = '匯入來源資料中...'
  try {
    const summary = await Refresh()
    const problems = summary.errors?.length ?? 0
    status.value = `已匯入: 讀取 ${summary.filesRead} 個檔案, 新增 ${exact(summary.requestsAdded)} 個 request`
        + (problems ? `, ${problems} 個檔案無法讀取` : '')
  } catch (e) {
    error.value = String(e)
    status.value = '匯入失敗'
  }
  await load()
}

watch(filter, load, {deep: true})
onMounted(refresh)

const onToggle = (field: ListField, key: string) => toggle(filter, field, key)
const onClear = (field: ListField) => filter[field] = []
</script>

<template>
  <main>
    <header>
      <h1>Session Detective</h1>
      <span class="secondary">{{ status }}</span>
      <span v-if="skipped" class="warning" title="無法解析而被跳過的來源紀錄">⚠ 跳過 {{ exact(skipped) }} 筆無法解析的紀錄</span>
      <button :disabled="loading" @click="refresh">重新匯入</button>
    </header>

    <p v-if="error" class="error">錯誤: {{ error }}</p>

    <!-- Filters: one row above everything they scope, the date range first. -->
    <nav class="filters">
      <span aria-label="Source" class="group" role="group">
        <button :aria-pressed="isSource('')" :class="{active: isSource('')}" class="preset" @click="showSource('')">全部 source</button>
        <button v-for="s in sources" :key="s.key" :aria-pressed="isSource(s.key)" :class="{active: isSource(s.key)}"
                class="preset" @click="showSource(s.key)">{{ s.label }}</button>
      </span>
      <span class="group">
        <button v-for="p in presets" :key="p.label" class="preset" @click="setPreset(p.days)">{{ p.label }}</button>
      </span>
      <label>從 <input v-model="filter.from" type="date"></label>
      <label>到 <input v-model="filter.to" type="date"></label>
      <label>Measure
        <select v-model="measure">
          <option v-for="m in measures" :key="m.key" :value="m.key">{{ m.label }}</option>
        </select>
      </label>
      <button v-if="isFiltered()" class="link" @click="clearAll">清除全部篩選</button>
    </nav>

    <!-- While data reloads, the previous render stays at reduced opacity. -->
    <div :class="{stale: loading}" class="content">
      <section v-if="totals" class="tiles">
        <button v-for="m in measures" :key="m.key" :class="{active: measure === m.key}" class="card tile"
                @click="measure = m.key">
          <span class="secondary">{{ m.label }}</span>
          <strong :title="exact(totals[m.key])">{{ short(totals[m.key]) }}</strong>
        </button>
      </section>

      <DayChart :measure="measure" :rows="byDay" @pick="pickDay"/>

      <div class="grid">
        <BarPanel v-for="d in dimensions" :key="d.name" :measure="measure" :ranked="d.name !== 'effort' && d.name !== 'cliVersion'"
                  :rows="byDimension[d.name] ?? []" :selected="filter[d.field]" :title="d.label"
                  @clear="onClear(d.field)" @toggle="onToggle(d.field, $event)"/>
      </div>

      <SessionList :sessions="sessions"/>
    </div>

    <div v-if="tooltip.visible && tooltip.row" :style="{left: tooltip.x + 'px', top: tooltip.y + 'px'}" class="tooltip">
      <h3>{{ tooltip.title }}</h3>
      <div v-for="m in measures" :key="m.key">
        <span class="secondary">{{ m.label }}</span>
        <b>{{ exact(tooltip.row[m.key]) }}</b>
      </div>
    </div>
  </main>
</template>

<style scoped>
main {
  padding: 14px 18px 28px;
  display: flex;
  flex-direction: column;
  gap: 12px;
}

header {
  display: flex;
  align-items: baseline;
  gap: 14px;
}

h1 {
  margin: 0;
  font-size: 18px;
}

header button {
  margin-left: auto;
}

.warning::first-letter {
  color: var(--warning);
}

.error {
  margin: 0;
  color: #dc3c3d;
}

.filters {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 14px;
}

.group {
  display: flex;
  gap: 4px;
}

.preset,
header button,
.filters input,
.filters select {
  background: var(--surface);
  border: 1px solid var(--baseline);
  border-radius: 6px;
  padding: 4px 10px;
  cursor: pointer;
}

/* The selected source: an outline in the series color, and the label stays in the text color. */
.preset.active {
  border-color: var(--series);
  box-shadow: inset 0 0 0 1px var(--series);
  font-weight: 600;
}

.content {
  display: flex;
  flex-direction: column;
  gap: 12px;
  transition: opacity 0.15s;
}

.stale {
  opacity: 0.55;
}

.tiles {
  display: grid;
  grid-template-columns: repeat(6, 1fr);
  gap: 12px;
}

.tile {
  display: flex;
  flex-direction: column;
  gap: 4px;
  text-align: left;
  cursor: pointer;
}

.tile strong {
  font-size: 22px;
  font-weight: 600;
}

.tile.active {
  border-color: var(--series);
  box-shadow: inset 0 0 0 1px var(--series);
}

.grid {
  display: grid;
  grid-template-columns: repeat(6, minmax(0, 1fr));
  gap: 12px;
}

/* Five panels: three in the first row, two in the second. */
.grid > * {
  grid-column: span 2;
}

.grid > :nth-child(n + 4) {
  grid-column: span 3;
}
</style>
