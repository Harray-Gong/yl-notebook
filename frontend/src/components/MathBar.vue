<script setup lang="ts">
// 光标在数学块里时出现的公式面板
import katex from 'katex'
import { computed, ref } from 'vue'
import { ChevronDown, Sigma } from '@lucide/vue'
import { formulas, plain, roomy, type Formula } from '../math'
import { getPref, setPref } from '../prefs'

const props = defineProps<{ tex: string; preview: boolean }>()
const emit = defineEmits<{ pick: [f: Formula]; resized: [] }>()

const folded = ref(getPref('mathbar') === 'off')
const tab = ref(Math.min(Number(getPref('mathtab')) || 0, formulas.length - 1))
const group = computed(() => formulas[tab.value])
const draw = (tex: string, displayMode = false) => katex.renderToString(roomy(tex), { displayMode, throwOnError: true, strict: 'ignore' })
const shown = computed(() => group.value.items.map((f) => ({ f, html: draw('\\displaystyle ' + (f.show ?? plain(f.tex))) })))
const result = computed(() => {
  if (!props.tex.trim()) return { hint: '点下面的公式插入，或直接输入' }
  try { return { html: draw(props.tex, true) } } catch { return { hint: '公式还没写完整' } }
})
function fold(on: boolean) {
  folded.value = on
  setPref('mathbar', on ? 'off' : 'on')
  emit('resized')
}
function turn(i: number) {
  tab.value = i
  setPref('mathtab', String(i))
  emit('resized')
}
</script>

<template>
  <button v-if="folded" class="mathpill" title="展开常用公式" @mousedown.prevent @click="fold(false)"><Sigma />常用公式</button>
  <div v-else class="mathpanel" @mousedown.prevent>
    <div v-if="preview" class="result"><div v-if="result.html" v-html="result.html"></div><span v-else>{{ result.hint }}</span></div>
    <div class="kinds">
      <div class="segment"><button v-for="(g, i) in formulas" :key="g.name" :class="{ on: i === tab }" @click="turn(i)">{{ g.name }}</button></div>
      <button class="icon" title="收起公式面板" @click="fold(true)"><ChevronDown /></button>
    </div>
    <div class="grid" :class="{ wide: group.wide }">
      <button v-for="s in shown" :key="s.f.tex" :title="group.wide ? '' : s.f.name" @click="emit('pick', s.f)"><small v-if="group.wide">{{ s.f.name }}</small><span v-html="s.html"></span></button>
    </div>
    <p>按 Tab 跳到下一个要填的位置</p>
  </div>
</template>
