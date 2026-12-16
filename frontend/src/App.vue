<script lang="ts" setup>
import {computed, onBeforeUnmount, onMounted, reactive, ref, watch} from 'vue'
import {Breakdown, ExportData, ImportData, Refresh, Sessions, SkippedCount, Skills, Tools, Totals} from '../bindings/session-detective/app'
import type * as store from '../bindings/session-detective/internal/store'
import Facet, {type FacetItem} from './components/Facet.vue'
import SessionDrawer from './components/SessionDrawer.vue'
import SessionLedger from './components/SessionLedger.vue'
import Timeline from './components/Timeline.vue'
import {
  addDays, daysIn, dimensions, emptyFilter, errorText, exact, type Filter, type ListField, localDay, type MeasureKey, measureLabel,
  type Measures, measures, type Row, short, sourceLabel, sources, toggle, tooltip, without, withoutDates,
} from './usage'
import {nextTheme, theme, themeLabel} from './theme'

// The one filter state that everything on the screen shares.
const filter = reactive<Filter>(emptyFilter())
const measure = ref<MeasureKey>('output')

const totals = ref<Measures | null>(null)
const byDay = ref<Row[]>([])
const dayDomain = ref({first: '', last: ''}) // the first and the last day of all the data
const byDimension = reactive<Record<string, Row[]>>({})
const tools = ref<store.CallRow[]>([])
const skills = ref<store.CallRow[]>([])
const sessions = ref<store.SessionRow[]>([])
const skipped = ref(0)
const open = ref<store.SessionRow | null>(null)

const loading = ref(true)
const importing = ref(true)
const status = ref('')
const error = ref('')

const lengths = [1, 7, 30, 90]

// The most recent days, today included: 1 is today alone, 7 is today and the six days before it.
function setLength(days: number) {
  const today = localDay(new Date())
  setRange(addDays(today, -(days - 1)), today)
}

const today = () => localDay(new Date())

// No range is every day. The date inputs then show the first day that has data and today.
function setAllDays() {
  setRange('', '')
}

const shownFrom = computed({
  get: () => filter.from || dayDomain.value.first,
  set: (day: string) => filter.from = day,
})
const shownTo = computed({
  get: () => filter.to || (dayDomain.value.first ? today() : ''),
  set: (day: string) => filter.to = day,
})

// The length of the range that is set now, to mark the button that matches it.
const rangeDays = computed(() => filter.from && filter.to ? daysIn(filter.from, filter.to) : 0)
const hasNoRange = computed(() => filter.from === '' && filter.to === '')
const isAllDays = computed(() => hasNoRange.value || (filter.from !== '' && filter.from === dayDomain.value.first && filter.to === localDay(new Date())))

function setRange(from: string, to: string) {
  filter.from = from
  filter.to = to
}

// Show one source alone. key '' shows all of them.
function showSource(key: string) {
  filter.sources = key ? [key] : []
}

const isSource = (key: string) => key ? filter.sources.length === 1 && filter.sources[0] === key : filter.sources.length === 0

function clearAll() {
  Object.assign(filter, emptyFilter())
}

// Every active filter as a chip that removes it.
const chips = computed(() => {
  const out: { label: string, remove: () => void }[] = []
  if (filter.from || filter.to) {
    const label = filter.from && filter.to
        ? (filter.from === filter.to ? filter.from : `${filter.from} 到 ${filter.to}`)
        : filter.from ? `${filter.from} 之後` : `${filter.to} 之前`
    out.push({label, remove: () => setRange('', '')})
  }
  for (const d of dimensions) {
    for (const key of filter[d.field]) {
      out.push({
        label: `${d.label}: ${d.name === 'source' ? sourceLabel(key) : key}`,
        remove: () => toggle(filter, d.field, key),
      })
    }
  }
  for (const key of filter.tools) {
    out.push({label: `Tool: ${key}`, remove: () => toggle(filter, 'tools', key)})
  }
  for (const key of filter.skills) {
    out.push({label: `Skill: ${key}`, remove: () => toggle(filter, 'skills', key)})
  }
  return out
})

// A dimension's list shows the chosen measure. The tool and skill lists show how often each one was used.
const dimensionItems = (name: string): FacetItem[] =>
    (byDimension[name] ?? []).map(row => ({key: row.key, value: row[measure.value], detail: row}))
const toolItems = computed<FacetItem[]>(() => tools.value.map(t => ({
  key: t.key,
  value: t.calls,
  hint: `${t.key}: 呼叫 ${exact(t.calls)} 次, 在 ${exact(t.sessions)} 個 session 中`,
})))
const skillItems = computed<FacetItem[]>(() => skills.value.map(s => ({
  key: s.key,
  value: s.calls,
  hint: `${s.key}: 使用 ${exact(s.calls)} 次, 在 ${exact(s.sessions)} 個 session 中`,
})))

// Source sits beside the timeline. The other dimensions are in the rail beside the sessions.
const sourceDimension = dimensions[0]
const railDimensions = dimensions.slice(1)

const onlyCodex = computed(() => filter.sources.length === 1 && filter.sources[0] === 'codex')

let latest = 0

async function load() {
  const mine = ++latest
  loading.value = true
  try {
    const snapshot: Filter = JSON.parse(JSON.stringify(filter))
    const [total, days, allDays, skippedCount, sessionRows, toolRows, skillRows, ...perDimension] = await Promise.all([
      Totals(snapshot),
      Breakdown(withoutDates(snapshot), 'day'),
      Breakdown(emptyFilter(), 'day'),
      SkippedCount(),
      Sessions(snapshot),
      Tools(without(snapshot, 'tools')),
      Skills(without(snapshot, 'skills')),
      ...dimensions.map(d => Breakdown(without(snapshot, d.field), d.name)),
    ])
    if (mine !== latest) return // a newer filter is already loading
    totals.value = total
    byDay.value = days ?? []
    const known = (allDays ?? []).map(r => r.key).filter(key => /^\d{4}-/.test(key))
    dayDomain.value = {first: known[0] ?? '', last: known[known.length - 1] ?? ''}
    skipped.value = skippedCount
    sessions.value = sessionRows ?? []
    tools.value = toolRows ?? []
    skills.value = skillRows ?? []
    dimensions.forEach((d, i) => byDimension[d.name] = perDimension[i] ?? [])
    // The open session may not be in the new list.
    if (open.value && !sessions.value.some(s => s.id === open.value!.id)) open.value = null
    error.value = ''
  } catch (e) {
    error.value = errorText(e)
  } finally {
    if (mine === latest) loading.value = false
  }
}

async function refresh() {
  importing.value = true
  try {
    const summary = await Refresh()
    const unread = summary.errors?.length ?? 0
    status.value = (summary.requestsAdded ? `已匯入 ${exact(summary.requestsAdded)} 個新 request` : '已匯入, 沒有新資料')
        + (unread ? `. ${unread} 個檔案無法讀取, 下次匯入會再試` : '')
  } catch (e) {
    error.value = errorText(e)
    status.value = ''
  }
  importing.value = false
  await load()
}

// The result of an export or an import shows in a toast over the top right corner: the top bar itself stays as it is.
const toast = ref<{ text: string, failed: boolean } | null>(null)
const transferring = ref(false)
let toastTimer = 0

function showToast(text: string, failed = false) {
  toast.value = {text, failed}
  clearTimeout(toastTimer)
  toastTimer = window.setTimeout(() => toast.value = null, failed ? 8000 : 4000)
}

// Writes the session data of the store to a file that the user chooses. No file chosen changes nothing.
async function exportData() {
  transferring.value = true
  try {
    const path = await ExportData()
    if (path) showToast(`已匯出到 ${path}`)
  } catch (e) {
    showToast(`匯出失敗: ${errorText(e)}`, true)
  } finally {
    transferring.value = false
  }
}

// Adds the session data of an export file that the user chooses to the store.
async function importData() {
  transferring.value = true
  try {
    const result = await ImportData()
    if (!result.path) return
    showToast(result.requestsAdded ? `已從檔案匯入 ${exact(result.requestsAdded)} 個新 request` : '已從檔案匯入, 沒有新資料')
    await load()
  } catch (e) {
    showToast(`匯入失敗: ${errorText(e)}`, true)
  } finally {
    transferring.value = false
  }
}

// The session count and the filter chips stay at the top of the scrolling block. The chips can wrap
// onto more lines, so the column headings under them need the row's real height to stay below it.
const mainHead = ref<HTMLElement | null>(null)
const headHeight = ref(0)
const headObserver = new ResizeObserver(([entry]) => headHeight.value = Math.round(entry.borderBoxSize[0].blockSize))

watch(filter, load, {deep: true})
onMounted(() => {
  if (mainHead.value) headObserver.observe(mainHead.value)
  refresh()
})
onBeforeUnmount(() => {
  headObserver.disconnect()
  clearTimeout(toastTimer)
})

const onToggle = (field: ListField, key: string) => toggle(filter, field, key)
const onClear = (field: ListField) => filter[field] = []
</script>

<template>
  <div class="app">
    <div class="upper">
    <header class="top">
      <h1>Session Detective</h1>
      <div aria-label="Source" class="segmented" role="group">
        <button :aria-pressed="isSource('')" @click="showSource('')">全部</button>
        <button v-for="s in sources" :key="s.key" :aria-pressed="isSource(s.key)" @click="showSource(s.key)">{{ s.label }}</button>
      </div>
      <p class="status soft">
        <span v-if="importing">匯入中</span>
        <span v-else>{{ status }}</span>
        <span v-if="skipped" class="skipped" title="這些來源紀錄的格式無法解析. 其他資料已照常匯入.">有 {{ exact(skipped) }} 筆紀錄無法解析, 已跳過</span>
      </p>
      <button :disabled="importing || transferring" class="refresh" title="把所有 session 資料寫成一個檔案" @click="exportData">匯出資料</button>
      <button :disabled="importing || transferring" class="refresh" title="把匯出的檔案併入目前的資料" @click="importData">匯入資料</button>
      <button class="refresh" title="切換外觀: 跟隨系統, 淺色, 深色" @click="nextTheme">外觀: {{ themeLabel(theme) }}</button>
      <button :disabled="importing || transferring" class="refresh" @click="refresh">重新匯入</button>
    </header>

    <p v-if="error" class="error">發生錯誤: {{ error }}</p>

    <section :class="{stale: loading}" class="overview">
      <!-- The six measures. The chosen one is what every chart draws. -->
      <div aria-label="Measure" class="measures" role="group">
        <button v-for="m in measures" :key="m.key" :aria-pressed="measure === m.key" @click="measure = m.key">
          <strong :title="totals ? exact(totals[m.key]) : ''">{{ totals ? short(totals[m.key]) : '0' }}</strong>
          <span>{{ m.label }}</span>
        </button>
      </div>

      <div class="chart-row">
        <div class="source-block">
          <Facet :items="dimensionItems(sourceDimension.name)" :selected="filter[sourceDimension.field]"
                 :title="sourceDimension.label" order="largest"
                 @clear="onClear(sourceDimension.field)" @toggle="onToggle(sourceDimension.field, $event)"/>
        </div>
        <div class="chart">
      <div class="timeline-head">
        <h2>每天的 {{ measureLabel(measure) }}</h2>
        <span class="soft hint">在圖上拖曳可以選取日期範圍</span>
        <span class="dates">
          <button :aria-pressed="isAllDays" class="preset" @click="setAllDays">全部</button>
          <button v-for="n in lengths" :key="n" :aria-pressed="!isAllDays && rangeDays === n && filter.to === today()" class="preset" @click="setLength(n)">{{ n }} 天</button>
          <label><span class="soft">從</span> <input v-model="shownFrom" type="date"></label>
          <label><span class="soft">到</span> <input v-model="shownTo" type="date"></label>
        </span>
      </div>
      <Timeline :first="dayDomain.first" :from="filter.from" :last="dayDomain.last" :measure="measure" :rows="byDay"
                :to="filter.to" @select="setRange"/>
        </div>
      </div>
    </section>
    </div>

    <div :class="{stale: loading}" class="body">
      <nav aria-label="篩選" class="rail">
        <Facet v-for="d in railDimensions" :key="d.name" :items="dimensionItems(d.name)"
               :order="d.name === 'cliVersion' ? 'newest' : d.name === 'effort' ? 'keys' : 'largest'"
               :selected="filter[d.field]" :title="d.label"
               @clear="onClear(d.field)" @toggle="onToggle(d.field, $event)"/>
        <Facet :items="skillItems" :selected="filter.skills" order="largest" title="Skill 使用次數"
               @clear="onClear('skills')" @toggle="onToggle('skills', $event)"/>
        <Facet :items="toolItems" :selected="filter.tools" order="largest" title="Tool 呼叫次數"
               @clear="onClear('tools')" @toggle="onToggle('tools', $event)"/>
      </nav>

      <main :style="{'--head-height': headHeight + 'px'}">
        <div ref="mainHead" class="main-head">
          <h2>{{ exact(sessions.length) }} 個 session<span v-if="sessions.length >= 500" class="soft">, 只列出最近的 500 個</span></h2>
          <div v-if="chips.length" class="chips">
            <button v-for="c in chips" :key="c.label" :aria-label="'移除篩選 ' + c.label" class="chip" @click="c.remove">
              {{ c.label }}<span aria-hidden="true">×</span>
            </button>
            <button class="quiet" @click="clearAll">清除全部篩選</button>
          </div>
        </div>

        <SessionLedger v-if="sessions.length" :open-id="open?.id ?? ''" :sessions="sessions" @open="open = $event"/>

        <div v-else-if="!loading" class="empty">
          <template v-if="onlyCodex && chips.length === 1">
            <h3>這台電腦沒有 Codex 的本機 session 資料</h3>
            <p class="soft">Codex CLI 會把 session 寫在 <code>~/.codex/sessions</code>. 那個資料夾有檔案之後, 按「重新匯入」.</p>
          </template>
          <template v-else-if="chips.length">
            <h3>沒有 session 符合這些篩選</h3>
            <p><button class="preset" @click="clearAll">清除全部篩選</button></p>
          </template>
          <template v-else>
            <h3>還沒有任何資料</h3>
            <p class="soft">按「重新匯入」讀取 Claude Code, Codex 和 Antigravity 在這台電腦上的 session.</p>
          </template>
        </div>
      </main>
    </div>

    <SessionDrawer v-if="open" :session="open" @close="open = null"/>

    <div v-if="toast" :class="{failed: toast.failed}" :role="toast.failed ? 'alert' : 'status'" class="toast">{{ toast.text }}</div>

    <div v-if="tooltip.visible && tooltip.row" :style="{left: tooltip.x + 'px', top: tooltip.y + 'px'}" class="tooltip">
      <h3>{{ tooltip.title }}</h3>
      <div v-for="m in measures" :key="m.key">
        <span class="soft">{{ m.label }}</span>
        <b>{{ exact(tooltip.row[m.key]) }}</b>
      </div>
    </div>
  </div>
</template>

<style scoped>
/* The upper block stays in place. Under it, the filters and the sessions each scroll on their own. */
.app {
  height: 100vh;
  display: flex;
  flex-direction: column;
  overflow: hidden;
  padding: 20px 28px 0;
}

.upper {
  flex: none;
}

/* ---- top bar ---- */
.top {
  display: flex;
  align-items: center;
  gap: 22px;
}

.top .refresh + .refresh {
  margin-left: -12px;
}

h1 {
  margin: 0;
  font-family: var(--display);
  font-size: var(--size-title);
  font-weight: 500;
  letter-spacing: -0.01em;
  line-height: 1;
}

.segmented {
  display: flex;
  border: 1px solid var(--line);
  border-radius: 8px;
  padding: 2px;
}

.segmented button {
  border: 0;
  border-radius: 6px;
  background: none;
  padding: 5px 14px;
  color: var(--ink-soft);
}

.segmented button:hover {
  color: var(--ink);
}

.segmented button[aria-pressed="true"] {
  background: var(--lamp);
  color: var(--on-lamp);
  font-weight: 600;
}

.status {
  margin: 0 0 0 auto;
  display: flex;
  gap: 16px;
  text-align: right;
}

.skipped {
  cursor: help;
  text-decoration: underline dotted var(--alert);
  text-underline-offset: 3px;
}

.refresh,
.preset,
.dates input {
  background: none;
  border: 1px solid var(--line);
  border-radius: 6px;
  padding: 5px 12px;
}

.refresh:hover,
.preset:hover {
  border-color: var(--ink-soft);
}

.preset[aria-pressed="true"] {
  border-color: var(--lamp);
  color: var(--lamp-strong);
}

.refresh:disabled {
  opacity: 0.5;
  cursor: default;
}

.error {
  margin: 14px 0 0;
  color: var(--alert);
}

/* ---- overview: the measures and the timeline ---- */
.overview,
.body {
  transition: opacity 0.15s;
}

/* While data reloads, the previous render stays at reduced opacity. */
.stale {
  opacity: 0.6;
}

.measures {
  display: flex;
  flex-wrap: wrap;
  gap: 4px 34px;
  margin-top: 26px;
}

.measures button {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 1px;
  border: 0;
  border-bottom: 2px solid transparent;
  background: none;
  padding: 0 0 7px;
  color: var(--ink-soft);
  text-align: left;
}

.measures strong {
  font-family: var(--display);
  font-size: var(--size-figure);
  font-weight: 500;
  line-height: 1.15;
  color: var(--ink);
}

.measures button:hover {
  border-bottom-color: var(--line);
}

.measures button[aria-pressed="true"] {
  border-bottom-color: var(--lamp);
  color: var(--ink);
}

.measures button[aria-pressed="true"] strong {
  color: var(--lamp-strong);
}

/* Source on the left, the timeline on the right. The columns line up with the rail and the sessions below. */
.chart-row {
  display: grid;
  grid-template-columns: 250px minmax(0, 1fr);
  gap: 0 40px;
  margin-top: 22px;
}

.chart {
  min-width: 0;
}

.source-block :deep(.facet) {
  border-top: 0;
  padding-top: 0;
}

.timeline-head {
  display: flex;
  align-items: baseline;
  flex-wrap: wrap;
  gap: 6px 14px;
  margin: 0 0 2px;
}

h2 {
  margin: 0;
  font-size: var(--size-lead);
  font-weight: 600;
}

h2 .soft {
  font-weight: 400;
  font-size: var(--size-text);
}

.dates {
  margin-left: auto;
  display: flex;
  align-items: center;
  gap: 6px;
}

.dates label {
  margin-left: 8px;
}

.dates input {
  padding: 4px 8px;
}

/* ---- body: the facets beside the sessions ---- */
.body {
  flex: 1;
  min-height: 0;
  display: grid;
  grid-template-columns: 250px minmax(0, 1fr);
  grid-template-rows: minmax(0, 1fr);
  gap: 0 40px;
  margin-top: 16px;
}

/* Each column is its own scrolling block. The side padding holds the hover background of a value,
   which is wider than its text, and keeps the scrollbar clear of the numbers. */
.rail {
  min-height: 0;
  overflow: hidden auto;
  margin-left: -8px;
  padding: 0 12px 40px 8px;
}

/* The sessions' scrollbar sits at the window's edge, not inside the page's side padding. */
main {
  min-width: 0;
  min-height: 0;
  overflow-y: auto;
  margin-right: -28px;
  padding: 0 28px 40px 0;
}

/* Stays at the top of the scrolling block: the active filters are always in sight. */
.main-head {
  position: sticky;
  top: 0;
  z-index: 2;
  display: flex;
  align-items: baseline;
  flex-wrap: wrap;
  gap: 8px 18px;
  padding: 14px 0;
  border-top: 1px solid var(--line);
  background: var(--ground);
}

.chips {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px 8px;
}

.chip {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  border: 1px solid var(--lamp);
  border-radius: 999px;
  background: var(--lamp-wash);
  padding: 2px 8px 2px 12px;
}

.chip span {
  font-size: 15px;
  line-height: 1;
  color: var(--lamp);
}

.chip:hover {
  background: var(--lamp-wash-strong);
}

.chips .quiet {
  margin-left: 6px;
}

/* In the top right corner, above the session panel. A filled block in the lamp color: it is the one
   thing on the screen that just changed. */
.toast {
  position: fixed;
  top: 20px;
  right: 28px;
  z-index: 30;
  display: flex;
  align-items: flex-start;
  gap: 12px;
  min-width: 300px;
  max-width: min(520px, 90vw);
  padding: 16px 22px 16px 18px;
  border-radius: 10px;
  background: var(--lamp);
  color: var(--on-lamp);
  font-size: var(--size-lead);
  font-weight: 600;
  line-height: 1.4;
  box-shadow: 0 12px 36px var(--shadow), 0 2px 6px var(--shadow);
  overflow-wrap: anywhere;
  animation: toast-in 0.22s ease-out;
}

.toast::before {
  content: "\2713";
  flex: none;
  width: 24px;
  height: 24px;
  border-radius: 50%;
  background: var(--on-lamp);
  color: var(--lamp);
  font-size: 15px;
  line-height: 24px;
  text-align: center;
}

/* --ground is dark where --alert is light, and light where it is dark: the text keeps its contrast. */
.toast.failed {
  background: var(--alert);
  color: var(--ground);
}

.toast.failed::before {
  content: "!";
  background: var(--ground);
  color: var(--alert);
}

@keyframes toast-in {
  from {
    transform: translateX(24px);
    opacity: 0;
  }
}

.empty {
  padding: 46px 0;
  max-width: 56ch;
}

.empty h3 {
  margin: 0 0 8px;
  font-family: var(--display);
  font-size: var(--size-figure);
  font-weight: 500;
}

.empty p {
  margin: 0;
}

code {
  font-family: inherit;
  background: var(--raised);
  border-radius: 4px;
  padding: 1px 6px;
}

@media (max-width: 900px) {
  .body,
  .chart-row {
    grid-template-columns: minmax(0, 1fr);
  }

  /* One column: the filters take a third of the height, above the sessions. */
  .body {
    grid-template-rows: minmax(0, 1fr) minmax(0, 2fr);
  }

  .hint {
    display: none;
  }
}
</style>
