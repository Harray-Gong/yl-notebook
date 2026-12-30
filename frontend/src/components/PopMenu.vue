<script lang="ts">
import type { Component } from 'vue'
export interface MenuItem {
  label?: string; icon?: Component; color?: string; key?: string
  checked?: boolean; disabled?: boolean; children?: MenuItem[]; run?: () => unknown; sep?: boolean
}
</script>
<script setup lang="ts">
import { onMounted, onUnmounted, ref } from 'vue'
import { Check, ChevronRight } from '@lucide/vue'

const props = defineProps<{ items: MenuItem[]; x?: number; y?: number; sub?: boolean }>()
const emit = defineEmits<{ close: []; back: [] }>()
const box = ref<HTMLElement>(), cur = ref(-1), opened = ref(-1)
const pos = ref<Record<string, string>>({ visibility: 'hidden' })

onMounted(() => {
  const el = box.value!, w = el.offsetWidth, h = el.offsetHeight
  if (props.sub) {
    const p = el.parentElement!.getBoundingClientRect()
    const left = p.right + w + 4 > innerWidth ? -w - 2 : p.width + 2
    pos.value = { left: left + 'px', top: Math.min(-5, innerHeight - 8 - h - p.top) + 'px' }
  } else {
    pos.value = { left: Math.max(8, Math.min(props.x ?? 0, innerWidth - w - 8)) + 'px', top: Math.max(8, Math.min(props.y ?? 0, innerHeight - h - 8)) + 'px' }
  }
  window.addEventListener('keydown', key, true)
})
onUnmounted(() => window.removeEventListener('keydown', key, true))

const usable = (i: number) => { const m = props.items[i]; return m && !m.sep && !m.disabled }
function hover(i: number) {
  cur.value = i
  opened.value = props.items[i].children && usable(i) ? i : -1
}
function pick(i: number) {
  const m = props.items[i]
  if (!usable(i)) return
  if (m.children) { opened.value = i; return }
  emit('close')
  m.run?.()
}
function key(e: KeyboardEvent) {
  if (opened.value >= 0) return // 由最里层的菜单处理
  const n = props.items.length
  const step = (d: number) => { let i = cur.value; do { i = (i + d + n) % n } while (!usable(i)); cur.value = i }
  if (e.key === 'ArrowDown') step(1)
  else if (e.key === 'ArrowUp') { if (cur.value < 0) cur.value = 0; step(-1) }
  else if (e.key === 'ArrowRight' && props.items[cur.value]?.children) opened.value = cur.value
  else if (e.key === 'ArrowLeft' && props.sub) emit('back')
  else if (e.key === 'Enter' && cur.value >= 0) pick(cur.value)
  else if (e.key === 'Escape') { if (props.sub) emit('back'); else emit('close') }
  e.preventDefault()
  e.stopImmediatePropagation()
}
</script>
<template>
  <div v-if="!sub" class="popback" @mousedown.prevent="emit('close')" @contextmenu.prevent="emit('close')"></div>
  <div ref="box" class="popmenu" :class="{ sub }" :style="pos" role="menu" @mousedown.prevent @contextmenu.prevent>
    <template v-for="(m, i) in items" :key="i">
      <hr v-if="m.sep" />
      <div v-else class="popitem" @mouseenter="hover(i)">
        <button role="menuitem" :class="{ on: cur === i || opened === i }" :disabled="m.disabled" @click="pick(i)">
          <i v-if="m.color" class="dot" :style="{ background: m.color }"></i><component :is="m.icon" v-else-if="m.icon" />
          <span>{{ m.label }}</span>
          <kbd v-if="m.key">{{ m.key }}</kbd><Check v-if="m.checked" class="end" /><ChevronRight v-if="m.children" class="end" />
        </button>
        <PopMenu v-if="opened === i && m.children" sub :items="m.children" @close="emit('close')" @back="opened = -1" />
      </div>
    </template>
  </div>
</template>
