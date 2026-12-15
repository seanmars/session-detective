import {reactive} from 'vue'
import {store} from '../wailsjs/go/models'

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

// The dimensions that a filter can hold a list of values for, with the Filter field of each.
export const dimensions = [
  {name: 'source', field: 'sources', label: 'Source'},
  {name: 'agent', field: 'agents', label: 'Agent'},
  {name: 'model', field: 'models', label: 'Model'},
  {name: 'effort', field: 'efforts', label: 'Reasoning effort'},
  {name: 'cliVersion', field: 'cliVersions', label: 'CLI version'},
] as const

export type Dimension = typeof dimensions[number]
export type ListField = Dimension['field']

export interface Filter {
  from: string
  to: string
  sources: string[]
  models: string[]
  efforts: string[]
  cliVersions: string[]
  agents: string[]
}

export const emptyFilter = (): Filter => ({from: '', to: '', sources: [], models: [], efforts: [], cliVersions: [], agents: []})

// A chart of a dimension shows every value of that dimension, so it leaves its own filter out:
// the other charts' selections still apply. This is what makes the charts filter each other.
export function without(filter: Filter, field: ListField): Filter {
  return {...filter, [field]: []}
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
export const exact = (n: number) => full.format(n)

// The local date as YYYY-MM-DD: the store groups by the local date too.
export function localDay(date: Date): string {
  const two = (n: number) => String(n).padStart(2, '0')
  return `${date.getFullYear()}-${two(date.getMonth() + 1)}-${two(date.getDate())}`
}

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
    x = event.clientX + 14
    y = event.clientY + 14
  } else {
    const box = (event.target as HTMLElement).getBoundingClientRect()
    x = box.left + 20
    y = box.bottom + 6
  }
  // Keep the tooltip inside the window.
  tooltip.x = Math.min(x, window.innerWidth - 230)
  tooltip.y = Math.min(y, window.innerHeight - 160)
  tooltip.title = title
  tooltip.row = row
  tooltip.visible = true
}

export function hideTooltip() {
  tooltip.visible = false
}
