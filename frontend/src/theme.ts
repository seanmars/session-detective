import {ref} from 'vue'

// The look of the app: follow the system, or the one the person picked. The pick is kept for the next start.
export type Theme = 'system' | 'light' | 'dark'

const KEY = 'session-detective.theme'
const order: Theme[] = ['system', 'light', 'dark']
const labels: Record<Theme, string> = {system: '跟隨系統', light: '淺色', dark: '深色'}

function stored(): Theme {
  const value = localStorage.getItem(KEY)
  return order.includes(value as Theme) ? value as Theme : 'system'
}

export const theme = ref<Theme>(stored())
export const themeLabel = (t: Theme) => labels[t]

// style.css reads data-theme on <html>. With no attribute, the system's preference decides.
function apply() {
  if (theme.value === 'system') document.documentElement.removeAttribute('data-theme')
  else document.documentElement.dataset.theme = theme.value
}

export function nextTheme() {
  theme.value = order[(order.indexOf(theme.value) + 1) % order.length]
  localStorage.setItem(KEY, theme.value)
  apply()
}

// Applied when this module loads, before the app draws: no flash of the other theme.
apply()
