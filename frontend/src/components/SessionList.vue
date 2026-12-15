<script lang="ts" setup>
import {ref, watch} from 'vue'
import {SessionDetail} from '../../wailsjs/go/main/App'
import {store} from '../../wailsjs/go/models'
import {exact, measures} from '../usage'

// The drill-down: the sessions behind the charts, and the usage of one session.
const props = defineProps<{ sessions: store.SessionRow[] }>()

const open = ref<store.SessionRow | null>(null)
const detail = ref<store.SessionDetail | null>(null)
const error = ref('')

async function show(session: store.SessionRow) {
  open.value = session
  detail.value = null
  error.value = ''
  try {
    detail.value = await SessionDetail(session.id)
  } catch (e) {
    error.value = String(e)
  }
}

function close() {
  open.value = null
  detail.value = null
}

// A new filter gives a new list: the open session may not be in it.
watch(() => props.sessions, close)

const time = (seconds: number) => seconds ? new Date(seconds * 1000).toLocaleString('zh-TW', {hour12: false}) : '(unknown)'
const name = (s: store.SessionRow) => s.title || s.id.slice(s.source.length + 1)
const tokenMeasures = measures.filter(m => m.key !== 'sessions')
</script>

<template>
  <section class="card">
    <template v-if="open">
      <h2>
        <span>Session 用量明細</span>
        <button class="link" @click="close">← 回到 session 清單</button>
      </h2>
      <dl>
        <dt>Session</dt>
        <dd>{{ name(open) }}</dd>
        <dt>ID</dt>
        <dd>{{ open.id }}</dd>
        <dt>Project</dt>
        <dd>{{ open.project || '(unknown)' }}</dd>
        <dt>時間</dt>
        <dd>{{ time(open.first) }} 到 {{ time(open.last) }}</dd>
      </dl>
      <p v-if="error" class="secondary">錯誤: {{ error }}</p>
      <template v-if="detail">
        <table>
          <thead>
          <tr>
            <th>整個 session (不受上方篩選影響)</th>
            <th v-for="m in tokenMeasures" :key="m.key" class="num">{{ m.label }}</th>
          </tr>
          </thead>
          <tbody>
          <tr>
            <td>自身</td>
            <td v-for="m in tokenMeasures" :key="m.key" class="num">{{ exact(detail.self[m.key]) }}</td>
          </tr>
          <tr>
            <td>含 subagent</td>
            <td v-for="m in tokenMeasures" :key="m.key" class="num">{{ exact(detail.withSubagents[m.key]) }}</td>
          </tr>
          </tbody>
        </table>
        <table class="breakdown">
          <thead>
          <tr>
            <th>Agent</th>
            <th>Model</th>
            <th>Reasoning effort</th>
            <th>CLI version</th>
            <th v-for="m in tokenMeasures" :key="m.key" class="num">{{ m.label }}</th>
          </tr>
          </thead>
          <tbody>
          <tr v-for="(row, i) in detail.rows" :key="i">
            <td>{{ row.agent }} <span v-if="row.isSubagent" class="secondary">(subagent)</span></td>
            <td>{{ row.model }}</td>
            <td>{{ row.effort }}</td>
            <td>{{ row.cliVersion }}</td>
            <td v-for="m in tokenMeasures" :key="m.key" class="num">{{ exact(row[m.key]) }}</td>
          </tr>
          </tbody>
        </table>
      </template>
    </template>

    <template v-else>
      <h2>
        <span>Sessions <span class="secondary">({{ sessions.length }} 個符合篩選{{ sessions.length >= 500 ? ', 只顯示最近 500 個' : '' }}. 點選一列查看明細)</span></span>
      </h2>
      <p v-if="!sessions.length" class="secondary">沒有資料</p>
      <div v-else class="scroll">
        <table>
          <thead>
          <tr>
            <th>最後活動</th>
            <th>Source</th>
            <th>Session</th>
            <th>Project</th>
            <th v-for="m in tokenMeasures" :key="m.key" class="num">{{ m.label }}</th>
            <th class="num">Subagent requests</th>
          </tr>
          </thead>
          <tbody>
          <tr v-for="s in sessions" :key="s.id" class="row" tabindex="0" @click="show(s)" @keydown.enter="show(s)">
            <td class="nowrap">{{ time(s.last) }}</td>
            <td>{{ s.source }}</td>
            <td :title="name(s)" class="clip">{{ name(s) }}</td>
            <td :title="s.project" class="clip">{{ s.project }}</td>
            <td v-for="m in tokenMeasures" :key="m.key" class="num">{{ exact(s[m.key]) }}</td>
            <td class="num">{{ exact(s.subagentRequests) }}</td>
          </tr>
          </tbody>
        </table>
      </div>
    </template>
  </section>
</template>

<style scoped>
.scroll {
  max-height: 420px;
  overflow-y: auto;
}

.row {
  cursor: pointer;
}

.row:hover,
.row:focus-visible {
  background: var(--grid);
  outline: none;
}

.nowrap {
  white-space: nowrap;
}

.clip {
  max-width: 260px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

dl {
  display: grid;
  grid-template-columns: max-content 1fr;
  gap: 2px 14px;
  margin: 0 0 12px;
}

dt {
  color: var(--text-secondary);
}

dd {
  margin: 0;
  overflow-wrap: anywhere;
}

.breakdown {
  margin-top: 14px;
}
</style>
