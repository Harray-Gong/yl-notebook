<script setup lang="ts">
// 新手引导：黑色蒙层上只亮出当前要介绍的位置，旁边用气泡说明
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { locate, place, type Box, type Step } from '../guide'

const props = defineProps<{ steps: Step[] }>()
const emit = defineEmits<{ done: [] }>()
const i = ref(0), step = computed(() => props.steps[i.value]), last = computed(() => i.value === props.steps.length - 1)
const target = ref<Box>(), bubble = ref<HTMLElement>(), spot = ref({ side: 'bottom', x: 0, y: 0, arrow: 0 })

/** 目标可能还在滑动，或窗口改了大小，所以持续跟着它。 */
function follow() {
  const r = locate(step.value.at), b = bubble.value
  if (!r || !b) return
  const pad = 6, x = Math.max(3, r.x - pad), y = Math.max(3, r.y - pad)
  target.value = { x, y, w: Math.min(innerWidth - 3, r.x + r.w + pad) - x, h: Math.min(innerHeight - 3, r.y + r.h + pad) - y }
  spot.value = place(target.value, b.offsetWidth, b.offsetHeight, innerWidth, innerHeight)
}
const next = () => { if (last.value) emit('done'); else i.value++ }
const back = () => { if (i.value) i.value-- }
function key(e: KeyboardEvent) {
  e.preventDefault() // 引导期间不让按键落到笔记里
  e.stopPropagation()
  if (e.repeat) return
  if (e.key === 'Escape') emit('done')
  else if (e.key === 'Enter' || e.key === 'ArrowRight' || e.key === ' ') next()
  else if (e.key === 'ArrowLeft') back()
}
watch(i, () => nextTick(follow))
let timer = 0
onMounted(() => {
  bubble.value?.focus()
  follow()
  timer = window.setInterval(follow, 120)
  window.addEventListener('resize', follow)
  window.addEventListener('keydown', key, true)
})
onUnmounted(() => {
  clearInterval(timer)
  window.removeEventListener('resize', follow)
  window.removeEventListener('keydown', key, true)
})
</script>

<template>
  <div class="guide">
    <div v-if="target" class="spot" :style="{ transform: `translate(${target.x}px, ${target.y}px)`, width: target.w + 'px', height: target.h + 'px' }"></div>
    <div ref="bubble" class="bubble" :class="[spot.side, { ready: target }]" :style="{ transform: `translate(${spot.x}px, ${spot.y}px)`, '--arrow': spot.arrow + 'px' }" role="dialog" aria-modal="true" :aria-label="step.title" tabindex="-1">
      <div :key="i" class="words" aria-live="polite"><b>{{ step.title }}</b><p>{{ step.text }}</p></div>
      <footer>
        <span class="count">{{ i + 1 }} / {{ steps.length }}</span>
        <button v-if="!last" class="skip" @click="emit('done')">跳过</button>
        <button v-if="i" class="btn" @click="back">上一步</button>
        <button class="btn primary" @click="next">{{ last ? '开始使用' : '下一步' }}</button>
      </footer>
    </div>
  </div>
</template>
