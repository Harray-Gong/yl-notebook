<script setup lang="ts">
// 全部标签：星海看关系，标签云看多少。两种都能搜索，点一下就看对应的笔记
import { computed, nextTick, onMounted, onUnmounted, ref } from 'vue'
import { Maximize, Search, X } from '@lucide/vue'
import Sheet from './Sheet.vue'
import { getPref, setPref } from '../prefs'
import { bounds, layout, named, type Star } from '../sky'

const props = defineProps<{ tags: [string, number][]; notes: string[][]; active: string }>()
const emit = defineEmits<{ close: []; pick: [name: string] }>()

const mode = ref(getPref('tagView') === 'cloud' ? 'cloud' : 'sky')
function show(m: string) { mode.value = m; setPref('tagView', m); hover.value = -1; if (m === 'sky') nextTick(fit) }

const query = ref(''), input = ref<HTMLInputElement>()
const word = computed(() => query.value.trim().replace(/^#/, '').toLowerCase())
const fits = (name: string) => name.toLowerCase().includes(word.value)
const sky = computed(() => layout(props.tags, props.notes))
const found = computed(() => sky.value.stars.filter((s) => fits(s.name)))
const enter = () => { if (word.value && found.value.length) emit('pick', found.value[0].name) }

// ---- 缩放和拖动 ----
const svg = ref<SVGSVGElement>(), x = ref(0), y = ref(0), k = ref(1), moving = ref(false)
function fit() {
  const el = svg.value
  if (!el || !sky.value.stars.length) return
  const b = bounds(sky.value.stars), w = el.clientWidth, h = el.clientHeight
  k.value = Math.min(1.5, (w - 48) / b.w, (h - 48) / b.h)
  x.value = w / 2 - b.x * k.value
  y.value = h / 2 - b.y * k.value
}
function wheel(e: WheelEvent) {
  const r = svg.value!.getBoundingClientRect(), px = e.clientX - r.left, py = e.clientY - r.top
  const next = Math.min(4, Math.max(0.1, k.value * Math.exp(-e.deltaY * 0.0015)))
  x.value = px - ((px - x.value) * next) / k.value
  y.value = py - ((py - y.value) * next) / k.value
  k.value = next
}
let from: { px: number; py: number; x: number; y: number } | undefined
function down(e: PointerEvent) { moving.value = false; if (e.button === 0) from = { px: e.clientX, py: e.clientY, x: x.value, y: y.value } }
function move(e: PointerEvent) {
  if (!from) return
  const dx = e.clientX - from.px, dy = e.clientY - from.py
  if (!moving.value) {
    if (Math.hypot(dx, dy) < 5) return
    moving.value = true // 动了才算拖动，否则是点击
    svg.value!.setPointerCapture(e.pointerId)
  }
  x.value = from.x + dx
  y.value = from.y + dy
}
const up = () => { from = undefined }
const pick = (s: Star) => { if (!moving.value) emit('pick', s.name) }

// ---- 明暗 ----
const hover = ref(-1)
const dimmed = (i: number, s: Star) => (word.value ? !fits(s.name) : hover.value >= 0 && i !== hover.value && !sky.value.near[hover.value].has(i))
const small = computed(() => (sky.value.stars.some((s) => s.font * k.value < 9) ? named(sky.value.stars, 12 / k.value) : undefined))
/** 缩得太小时只留常用标签的名字；指着的、搜到的总是能看清。 */
const label = (i: number, s: Star) => {
  const strong = i === hover.value || (word.value !== '' && fits(s.name) && found.value.length <= 40)
  return strong ? Math.max(s.font, 13 / k.value) : !small.value ? s.font : small.value.has(i) && hover.value < 0 && !word.value ? Math.max(s.font, 12 / k.value) : 0
}
const lit = (a: number, b: number) => hover.value === a || hover.value === b

const dust = Array.from({ length: 110 }, (_, i) => ({ x: (i * 61.803) % 100, y: (i * 37.55 + (i % 7) * 9) % 100, r: 0.5 + (i % 4) * 0.25, o: 0.12 + (i % 5) * 0.07 }))
const watcher = new ResizeObserver(fit)
onMounted(async () => { await nextTick(); input.value?.focus(); fit(); watcher.observe(document.body) })
onUnmounted(() => watcher.disconnect())
</script>

<template>
  <Sheet class="tagsky" @close="emit('close')">
    <header>
      <div class="segment"><button :class="{ on: mode === 'sky' }" @click="show('sky')">星海</button><button :class="{ on: mode === 'cloud' }" @click="show('cloud')">标签云</button></div>
      <label class="search"><Search /><input ref="input" v-model="query" :placeholder="`搜索 ${tags.length} 个标签`" spellcheck="false" @keydown.enter="enter" /><button v-if="query" title="清除" @click="query = ''"><X /></button></label>
      <button v-if="mode === 'sky'" class="icon" title="显示全部" @click="fit"><Maximize /></button>
      <button class="icon" title="关闭" @click="emit('close')"><X /></button>
    </header>
    <div v-if="mode === 'sky'" class="sky">
      <svg ref="svg" :class="{ moving }" @wheel.prevent="wheel" @pointerdown="down" @pointermove="move" @pointerup="up" @pointercancel="up" @dblclick.self="fit">
        <defs>
          <radialGradient v-for="c in ['white', 'gold']" :id="`glow-${c}`" :key="c"><stop offset=".25" :class="c" stop-opacity=".55" /><stop offset=".55" :class="c" stop-opacity=".14" /><stop offset="1" :class="c" stop-opacity="0" /></radialGradient>
        </defs>
        <circle v-for="(d, i) in dust" :key="i" class="dust" :cx="d.x + '%'" :cy="d.y + '%'" :r="d.r" :opacity="d.o" />
        <g :transform="`translate(${x} ${y}) scale(${k})`">
          <line v-for="l in sky.lines" :key="`${l.a},${l.b}`" :class="{ lit: lit(l.a, l.b), off: word || (hover >= 0 && !lit(l.a, l.b)) }" :x1="sky.stars[l.a].x" :y1="sky.stars[l.a].y - sky.stars[l.a].font * .7" :x2="sky.stars[l.b].x" :y2="sky.stars[l.b].y - sky.stars[l.b].font * .7" />
          <g v-for="(s, i) in sky.stars" :key="s.name" class="star" :class="{ off: dimmed(i, s), on: s.name === active, big: s.r > 8.5 }" :transform="`translate(${s.x} ${s.y})`" @pointerenter="hover = i" @pointerleave="hover = -1" @click="pick(s)">
            <rect :x="-s.w / 2" :y="-s.h / 2" :width="s.w" :height="s.h" />
            <circle class="glow" :cy="-s.font * .7" :r="s.r * 3.2" /><circle class="core" :cy="-s.font * .7" :r="s.r" />
            <text v-if="label(i, s)" :y="s.r - s.font * .7 + label(i, s) * 1.15" :font-size="label(i, s)">{{ s.name }}<tspan v-if="i === hover" dx=".4em">{{ s.count }}</tspan></text>
          </g>
        </g>
      </svg>
      <p>{{ hover >= 0 ? `${sky.stars[hover].count} 篇笔记，点一下查看` : '滚轮缩放，拖动移动。越亮的标签用得越多，连线表示常一起出现' }}</p>
    </div>
    <div v-else class="cloud scroll">
      <button v-for="s in found" :key="s.name" :class="{ on: s.name === active }" :style="{ fontSize: s.font + 'px' }" @click="emit('pick', s.name)">{{ s.name }}<i>{{ s.count }}</i></button>
    </div>
    <p v-if="word && !found.length" class="none">没有找到“{{ query.trim() }}”</p>
  </Sheet>
</template>
