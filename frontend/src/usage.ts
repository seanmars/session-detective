import {reactive} from 'vue'
import type * as store from '../bindings/session-detective/internal/store'

export type Row = store.Row
export type Measures = store.Measures
export type MeasureKey = 'requests' | 'sessions' | 'input' | 'output' | 'cacheWrite' | 'cacheRead'

export const measures: { key: MeasureKey, label: string }[] = [
  {key: 'requests', label: 'Requests'},
  {key: 'sessions', label: 'Sessions'},
  {key: 'input', label: 'Input tokens'},
  {key: 'output', label: 'Output tokens'},
  {key: 'cacheWrite', label: 'Cache write tokens'},
  {key: 'cacheRead', label: 'Cache read tokens'},
]

export const measureLabel = (key: MeasureKey) => measures.find(m => m.key === key)!.label

// The three sources are always offered, also one that has no data yet.
export const sources = [
  {key: 'claude-code', label: 'Claude Code'},
  {key: 'codex', label: 'Codex'},
  {key: 'antigravity', label: 'Antigravity'},
]

export const sourceLabel = (key: string) => sources.find(s => s.key === key)?.label ?? key

// The dimensions that a filter can hold a list of values for, with the Filter field of each.
export const dimensions = [
  {name: 'source', field: 'sources', label: 'Source'},
  {name: 'agent', field: 'agents', label: 'Agent'},
  {name: 'model', field: 'models', label: 'Model'},
  {name: 'effort', field: 'efforts', label: 'Reasoning effort'},
  {name: 'cliVersion', field: 'cliVersions', label: 'CLI version'},
] as const

export type Dimension = typeof dimensions[number]
// Tool and skill are filters too, but no dimensions of a request: a request uses none, one or several of them.
export type ListField = Dimension['field'] | 'tools' | 'skills'

export interface Filter {
  from: string
  to: string
  sources: string[]
  models: string[]
  efforts: string[]
  cliVersions: string[]
  agents: string[]
  tools: string[]
  skills: string[]
}

export const emptyFilter = (): Filter => ({from: '', to: '', sources: [], models: [], efforts: [], cliVersions: [], agents: [], tools: [], skills: []})

// A chart of a dimension shows every value of that dimension, so it leaves its own filter out:
// the other selections still apply. This is what makes the charts filter each other.
export function without(filter: Filter, field: ListField): Filter {
  return {...filter, [field]: []}
}

// The timeline shows every day for the same reason: it leaves the date range out.
export function withoutDates(filter: Filter): Filter {
  return {...filter, from: '', to: ''}
}

export function toggle(filter: Filter, field: ListField, key: string) {
  const list = filter[field]
  const at = list.indexOf(key)
  if (at >= 0) list.splice(at, 1)
  else list.push(key)
}

const compact = new Intl.NumberFormat('en', {notation: 'compact', maximumFractionDigits: 1})
const full = new Intl.NumberFormat('en')

export const short = (n: number) => compact.format(n)
export const errorText = (e: unknown) => e instanceof Error ? e.message : String(e)

export const exact = (n: number) => full.format(n)

// The local date as YYYY-MM-DD: the store groups by the local date too.
export function localDay(date: Date): string {
  const two = (n: number) => String(n).padStart(2, '0')
  return `${date.getFullYear()}-${two(date.getMonth() + 1)}-${two(date.getDate())}`
}

function parseDay(day: string): Date {
  const [y, m, d] = day.split('-').map(Number)
  return new Date(y, m - 1, d)
}

// The day that is n days after day. Both are YYYY-MM-DD.
export function addDays(day: string, n: number): string {
  const date = parseDay(day)
  date.setDate(date.getDate() + n)
  return localDay(date)
}

// How many days a range holds, both ends included.
export function daysIn(from: string, to: string): number {
  return Math.round((parseDay(to).getTime() - parseDay(from).getTime()) / 86400000) + 1
}

// Orders version numbers with the newest first: 2.1.10 is newer than 2.1.9. A key that is no version goes last.
export function newestFirst(a: string, b: string): number {
  const parts = (v: string) => /^\d+(\.\d+)*$/.test(v) ? v.split('.').map(Number) : null
  const pa = parts(a), pb = parts(b)
  if (!pa || !pb) return pa ? -1 : pb ? 1 : a.localeCompare(b)
  for (let i = 0; i < Math.max(pa.length, pb.length); i++) {
    const diff = (pb[i] ?? 0) - (pa[i] ?? 0)
    if (diff) return diff
  }
  return 0
}

// Every day from first to last, inclusive. Both are YYYY-MM-DD.
export function daysBetween(first: string, last: string): string[] {
  const [y, m, d] = first.split('-').map(Number)
  const out: string[] = []
  for (const day = new Date(y, m - 1, d); out.length < 3660; day.setDate(day.getDate() + 1)) {
    const key = localDay(day)
    if (key > last) break
    out.push(key)
  }
  return out
}

export const zero = (): Measures => ({requests: 0, sessions: 0, input: 0, output: 0, cacheWrite: 0, cacheRead: 0})

// One tooltip for the whole app. A chart shows it on hover and on keyboard focus.
export const tooltip = reactive({
  visible: false,
  x: 0,
  y: 0,
  title: '',
  row: null as Measures | null,
})

export function showTooltip(event: Event, title: string, row: Measures) {
  let x: number, y: number
  if (event instanceof MouseEvent) {
    x = event.clientX + 16
    y = event.clientY + 16
  } else {
    const box = (event.target as HTMLElement).getBoundingClientRect()
    x = box.right + 8
    y = box.top
  }
  // Keep the tooltip inside the window.
  tooltip.x = Math.max(8, Math.min(x, window.innerWidth - 250))
  tooltip.y = Math.max(8, Math.min(y, window.innerHeight - 180))
  tooltip.title = title
  tooltip.row = row
  tooltip.visible = true
}

export function hideTooltip() {
  tooltip.visible = false
}
