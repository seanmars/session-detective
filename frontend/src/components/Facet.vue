<script lang="ts" setup>
import {computed} from 'vue'
import {hideTooltip, type Measures, newestFirst, short, showTooltip} from '../usage'

// One list of values, each with a number and a thin bar. A click adds or removes the value in the filter.
export interface FacetItem {
  key: string
  value: number
  detail?: Measures // shown in the tooltip, when the value is one of the six measures
  hint?: string // shown as a plain title, when it is not
}

const props = defineProps<{
  title: string
  items: FacetItem[]
  selected: string[]
  order: 'largest' | 'keys' | 'newest' // by the value; as the keys come; or as version numbers, newest first
}>()
const emit = defineEmits<{ toggle: [key: string], clear: [] }>()

const sorted = computed(() => {
  if (props.order === 'largest') return [...props.items].sort((a, b) => b.value - a.value)
  if (props.order === 'newest') return [...props.items].sort((a, b) => newestFirst(a.key, b.key))
  return props.items
})
const largest = computed(() => Math.max(1, ...props.items.map(i => i.value)))
const isQuiet = (key: string) => props.selected.length > 0 && !props.selected.includes(key)
const tip = (event: Event, item: FacetItem) => item.detail && showTooltip(event, item.key, item.detail)
</script>

<template>
  <section class="facet">
    <h2>
      <span>{{ title }}</span>
      <button v-if="selected.length" class="quiet" @click="emit('clear')">清除</button>
    </h2>

    <p v-if="!items.length" class="soft none">沒有資料</p>

    <button v-for="item in sorted" :key="item.key" :aria-pressed="selected.includes(item.key)"
            :class="{dim: isQuiet(item.key), on: selected.includes(item.key)}" :title="item.hint" class="value"
            @blur="hideTooltip" @click="emit('toggle', item.key)" @focus="tip($event, item)"
            @pointerleave="hideTooltip" @pointermove="tip($event, item)">
      <span class="line">
        <span :title="item.key" class="name">{{ item.key }}</span>
        <span class="num">{{ short(item.value) }}</span>
      </span>
      <span class="track"><span :style="{width: (item.value / largest * 100) + '%'}" class="bar"></span></span>
    </button>
  </section>
</template>

<style scoped>
.facet {
  padding: 14px 0 12px;
  border-top: 1px solid var(--line);
}

h2 {
  margin: 0 0 6px;
  font-size: var(--size-text);
  font-weight: 600;
  display: flex;
  justify-content: space-between;
  align-items: baseline;
}

h2 .quiet {
  font-weight: 400;
}

.none {
  margin: 0;
}

/* The whole row is the hit target. */
.value {
  display: block;
  width: calc(100% + 16px);
  padding: 5px 8px 6px;
  margin: 0 -8px;
  border: 0;
  border-radius: 5px;
  background: none;
  text-align: left;
}

.value:hover {
  background: var(--raised);
}

.line {
  display: flex;
  justify-content: space-between;
  align-items: baseline;
  gap: 10px;
}

/* A long name wraps onto more lines, so all of it can be read. Tool names have no spaces to break at. */
.name {
  min-width: 0;
  overflow-wrap: anywhere;
}

.track {
  display: block;
  height: 3px;
  margin-top: 4px;
  background: var(--line-soft);
  border-radius: 2px;
}

.bar {
  display: block;
  height: 100%;
  min-width: 2px;
  background: var(--lamp);
  border-radius: 2px;
  transition: width 0.25s ease-out, background-color 0.18s;
}

/* With a selection in this list, the values outside it step back. */
.value.dim {
  color: var(--ink-soft);
}

.value.dim .bar {
  background: var(--mark-quiet);
}

.value.on .name {
  font-weight: 600;
}

.value.on .name::before {
  content: "";
  display: inline-block;
  width: 7px;
  height: 7px;
  margin-right: 7px;
  border-radius: 50%;
  background: var(--lamp);
}
</style>
