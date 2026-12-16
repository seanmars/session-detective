<script lang="ts" setup>
import {computed, onBeforeUnmount, onMounted, ref, watch} from 'vue'
import {SessionDetail} from '../../bindings/session-detective/app'
import type * as store from '../../bindings/session-detective/internal/store'
import {errorText, exact, measures, sourceLabel} from '../usage'

// The usage of one session, in a panel beside the list: the list stays where it was.
const props = defineProps<{ session: store.SessionRow }>()
const emit = defineEmits<{ close: [] }>()

const detail = ref<store.SessionDetail | null>(null)
const error = ref('')
const panel = ref<HTMLElement | null>(null)

async function load() {
  detail.value = null
  error.value = ''
  try {
    detail.value = await SessionDetail(props.session.id)
  } catch (e) {
    error.value = errorText(e)
  }
}

watch(() => props.session.id, load, {immediate: true})

const onKey = (event: KeyboardEvent) => event.key === 'Escape' && emit('close')
onMounted(() => {
  window.addEventListener('keydown', onKey)
  panel.value?.focus()
})
onBeforeUnmount(() => window.removeEventListener('keydown', onKey))

const two = (n: number) => String(n).padStart(2, '0')

function when(seconds: number): string {
  if (!seconds) return '時間不明'
  const d = new Date(seconds * 1000)
  return `${d.getFullYear()}-${two(d.getMonth() + 1)}-${two(d.getDate())} ${two(d.getHours())}:${two(d.getMinutes())}`
}

function duration(first: number, last: number): string {
  if (!first || !last) return ''
  const minutes = Math.round((last - first) / 60)
  if (minutes < 1) return '不到 1 分鐘'
  if (minutes < 60) return `${minutes} 分鐘`
  return `${Math.floor(minutes / 60)} 小時 ${minutes % 60} 分鐘`
}

const name = (s: store.SessionRow) => s.title || s.id.slice(s.source.length + 1)
const columns = measures.filter(m => m.key !== 'sessions')
const hasSubagents = (d: store.SessionDetail) => d.withSubagents.requests > d.self.requests
// The lists of counts under the tables. A list with no row is left out.
const counts = computed(() => [
  {title: 'Skill 使用次數', rows: detail.value?.skills ?? []},
  {title: 'Tool 呼叫次數', rows: detail.value?.tools ?? []},
].filter(list => list.rows.length))
</script>

<template>
  <aside ref="panel" aria-label="Session 用量" class="drawer" tabindex="-1">
    <header>
      <h2>{{ name(session) }}</h2>
      <button aria-label="關閉" class="close" @click="emit('close')">關閉</button>
    </header>

    <dl>
      <dt>Source</dt>
      <dd>{{ sourceLabel(session.source) }}</dd>
      <dt>Project</dt>
      <dd>{{ session.project || '不明' }}</dd>
      <dt>時間</dt>
      <dd>{{ when(session.first) }} 到 {{ when(session.last) }}<span v-if="duration(session.first, session.last)" class="soft">, 共 {{ duration(session.first, session.last) }}</span></dd>
      <dt>ID</dt>
      <dd class="soft">{{ session.id.slice(session.source.length + 1) }}</dd>
    </dl>

    <p v-if="error" class="error">無法讀取這個 session: {{ error }}</p>
    <p v-else-if="!detail" class="soft">讀取中</p>

    <template v-else>
      <p class="note soft">以下是整個 session 的用量. 它不受左側篩選影響.</p>

      <table>
        <thead>
        <tr>
          <th></th>
          <th v-for="m in columns" :key="m.key" class="num">{{ m.label.replace(' tokens', '') }}</th>
        </tr>
        </thead>
        <tbody>
        <tr>
          <td>Session 本身</td>
          <td v-for="m in columns" :key="m.key" class="num">{{ exact(detail.self[m.key]) }}</td>
        </tr>
        <tr v-if="hasSubagents(detail)" class="total">
          <td>加上 subagent</td>
          <td v-for="m in columns" :key="m.key" class="num">{{ exact(detail.withSubagents[m.key]) }}</td>
        </tr>
        </tbody>
      </table>

      <h3>依 agent 和 model 分開</h3>
      <table>
        <thead>
        <tr>
          <th>Agent</th>
          <th v-for="m in columns" :key="m.key" class="num">{{ m.label.replace(' tokens', '') }}</th>
        </tr>
        </thead>
        <tbody>
        <tr v-for="(row, i) in detail.rows" :key="i">
          <td>
            <span class="agent">{{ row.agent }}</span>
            <span class="how soft">{{ row.model }}, {{ row.effort }}, CLI {{ row.cliVersion }}</span>
          </td>
          <td v-for="m in columns" :key="m.key" class="num">{{ exact(row[m.key]) }}</td>
        </tr>
        </tbody>
      </table>

      <template v-for="list in counts" :key="list.title">
        <h3>{{ list.title }}</h3>
        <table class="tools">
          <tbody>
          <tr v-for="row in list.rows" :key="row.key">
            <td>{{ row.key }}</td>
            <td class="num">{{ exact(row.calls) }}</td>
            <td class="share"><span :style="{width: (row.calls / list.rows[0].calls * 100) + '%'}"></span></td>
          </tr>
          </tbody>
        </table>
      </template>
    </template>
  </aside>
</template>

<style scoped>
.drawer {
  position: fixed;
  top: 0;
  right: 0;
  bottom: 0;
  z-index: 20;
  width: min(680px, 92vw);
  padding: 22px 26px 28px;
  overflow-y: auto;
  background: var(--raised);
  border-left: 1px solid var(--line);
  box-shadow: -18px 0 40px var(--shadow);
  animation: slide-in 0.2s ease-out;
}

.drawer:focus {
  outline: none;
}

@keyframes slide-in {
  from {
    transform: translateX(28px);
    opacity: 0;
  }
}

header {
  display: flex;
  justify-content: space-between;
  align-items: flex-start;
  gap: 18px;
}

h2 {
  margin: 0;
  font-family: var(--display);
  font-size: var(--size-figure);
  font-weight: 500;
  line-height: 1.2;
  overflow-wrap: anywhere;
}

.close {
  flex: none;
  border: 1px solid var(--line);
  border-radius: 6px;
  background: none;
  padding: 4px 12px;
}

.close:hover {
  border-color: var(--ink-soft);
}

dl {
  display: grid;
  grid-template-columns: max-content 1fr;
  gap: 3px 16px;
  margin: 16px 0 20px;
}

dt {
  color: var(--ink-soft);
}

dd {
  margin: 0;
  overflow-wrap: anywhere;
}

.note {
  margin: 0 0 10px;
}

.error {
  color: var(--alert);
}

h3 {
  margin: 26px 0 8px;
  font-size: var(--size-text);
  font-weight: 600;
}

table {
  width: 100%;
  border-collapse: collapse;
}

th {
  padding: 0 0 6px 12px;
  border-bottom: 1px solid var(--line);
  color: var(--ink-soft);
  font-weight: 500;
  text-align: left;
  white-space: nowrap;
}

th.num {
  text-align: right;
}

td {
  padding: 7px 0 7px 12px;
  border-bottom: 1px solid var(--line-soft);
  vertical-align: top;
}

th:first-child,
td:first-child {
  padding-left: 0;
}

.total td {
  font-weight: 600;
  color: var(--lamp-strong);
}

.agent,
.how {
  display: block;
}

/* A list of counts: the name, the count, and a bar against the largest count of the list. */
.tools td {
  padding: 5px 0 5px 12px;
}

.tools td:first-child {
  padding-left: 0;
  overflow-wrap: anywhere;
}

.tools .num {
  width: 1%;
}

.tools .share {
  width: 45%;
}

.share span {
  display: block;
  height: 4px;
  min-width: 2px;
  background: var(--lamp);
  border-radius: 2px;
}

.how {
  font-size: var(--size-small);
}
</style>
