<script lang="ts" setup>
import {computed, ref} from 'vue'
import type * as store from '../../bindings/session-detective/internal/store'
import {exact, sourceLabel} from '../usage'

// The sessions behind the charts. A click on a column heading sorts by it; a click on a row opens the session.
const props = defineProps<{
  sessions: store.SessionRow[]
  openId: string
}>()
const emit = defineEmits<{ open: [session: store.SessionRow] }>()

type SortKey = 'last' | 'requests' | 'input' | 'output' | 'cacheWrite' | 'cacheRead' | 'subagentRequests'

const columns: { key: SortKey, label: string }[] = [
  {key: 'requests', label: 'Requests'},
  {key: 'input', label: 'Input'},
  {key: 'output', label: 'Output'},
  {key: 'cacheWrite', label: 'Cache write'},
  {key: 'cacheRead', label: 'Cache read'},
  {key: 'subagentRequests', label: 'Subagent requests'},
]

const sortKey = ref<SortKey>('last')
const descending = ref(true)

function sortBy(key: SortKey) {
  if (sortKey.value === key) descending.value = !descending.value
  else {
    sortKey.value = key
    descending.value = true
  }
}

const sorted = computed(() => {
  const sign = descending.value ? -1 : 1
  return [...props.sessions].sort((a, b) => sign * (a[sortKey.value] - b[sortKey.value]))
})

const ariaSort = (key: SortKey) => sortKey.value !== key ? 'none' : descending.value ? 'descending' : 'ascending'
const arrow = (key: SortKey) => sortKey.value !== key ? '' : descending.value ? '▾' : '▴'

const two = (n: number) => String(n).padStart(2, '0')

function when(seconds: number): string {
  if (!seconds) return '時間不明'
  const d = new Date(seconds * 1000)
  return `${d.getFullYear()}-${two(d.getMonth() + 1)}-${two(d.getDate())} ${two(d.getHours())}:${two(d.getMinutes())}`
}

// A session with no title shows its ID, without the source prefix.
const name = (s: store.SessionRow) => s.title || s.id.slice(s.source.length + 1)
// The last folder of the project path is what a person recognizes.
const folder = (path: string) => path.split(/[\\/]/).filter(Boolean).pop() ?? ''
</script>

<template>
  <div class="ledger">
    <table>
      <thead>
      <tr>
        <th :aria-sort="ariaSort('last')" class="when">
          <button @click="sortBy('last')">最後活動 <span aria-hidden="true">{{ arrow('last') }}</span></button>
        </th>
        <th>Session</th>
        <th v-for="c in columns" :key="c.key" :aria-sort="ariaSort(c.key)" class="num">
          <button @click="sortBy(c.key)"><span aria-hidden="true">{{ arrow(c.key) }}</span> {{ c.label }}</button>
        </th>
      </tr>
      </thead>
      <tbody>
      <tr v-for="s in sorted" :key="s.id" :class="{open: s.id === openId}" tabindex="0"
          @click="emit('open', s)" @keydown.enter="emit('open', s)" @keydown.space.prevent="emit('open', s)">
        <td class="when soft num">{{ when(s.last) }}</td>
        <td class="session">
          <span :title="name(s)" class="name">{{ name(s) }}</span>
          <span :title="s.project" class="where soft">{{ sourceLabel(s.source) }}<template v-if="s.project">, {{ folder(s.project) }}</template></span>
        </td>
        <td v-for="c in columns" :key="c.key" :class="{sorted: sortKey === c.key}" class="num">{{ exact(s[c.key]) }}</td>
      </tr>
      </tbody>
    </table>
  </div>
</template>

<style scoped>
table {
  width: 100%;
  border-collapse: collapse;
}

/* The headings stay under the row with the session count and the filter chips. */
thead th {
  position: sticky;
  top: calc(var(--head-height, 0px) - 1px); /* 1px under the row above: no gap shows the rows through */
  z-index: 1;
  background: var(--ground);
  padding: 0 10px 7px;
  border-bottom: 1px solid var(--line);
  font-weight: 500;
  text-align: left;
  white-space: nowrap;
}

thead th.num {
  text-align: right;
}

thead button {
  border: 0;
  background: none;
  padding: 0;
  color: var(--ink-soft);
}

thead button:hover,
th[aria-sort="ascending"] button,
th[aria-sort="descending"] button {
  color: var(--ink);
}

thead button span {
  color: var(--lamp);
}

td {
  padding: 8px 10px;
  border-bottom: 1px solid var(--line-soft);
  vertical-align: top;
}

tbody tr {
  cursor: pointer;
}

tbody tr:hover,
tbody tr:focus-visible {
  background: var(--raised);
  outline: none;
}

/* The open session keeps a lamp-colored edge while its drawer is open. */
tbody tr.open {
  background: var(--raised);
  box-shadow: inset 3px 0 0 var(--lamp);
}

.when {
  width: 1%;
  text-align: left;
}

.session {
  max-width: 0;
  width: 40%;
}

.name,
.where {
  display: block;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.where {
  font-size: var(--size-small);
}

td.sorted {
  color: var(--lamp-strong);
}
</style>
