<script setup lang="ts">
import { computed, ref } from 'vue'
import type { main } from '../../wailsjs/go/models'
import { FilePlus2, FileText } from '@lucide/vue'
import Sheet from './Sheet.vue'
const props = defineProps<{ notes: main.Summary[] }>()
const emit = defineEmits<{ close: []; pick: [note: main.Summary]; create: [title: string] }>()
const query = ref(''), cur = ref(0)
const found = computed(() => {
  const words = query.value.toLowerCase().split(/\s+/).filter(Boolean)
  return props.notes.filter((n) => words.every((w) => `${n.notebook}/${n.title}`.toLowerCase().includes(w))).slice(0, 60)
})
const fresh = computed(() => (query.value.trim() && !found.value.some((n) => n.title === query.value.trim()) ? query.value.trim() : ''))
const total = computed(() => found.value.length + (fresh.value ? 1 : 0))
function choose(i = cur.value) {
  if (i < found.value.length) emit('pick', found.value[i])
  else if (fresh.value) emit('create', fresh.value)
}
const move = (d: number) => { if (total.value) cur.value = (cur.value + d + total.value) % total.value }
</script>
<template>
  <Sheet @close="emit('close')">
    <h3>移动到哪篇笔记？</h3>
    <p class="hint">所选内容会追加到那篇笔记的末尾，原位置留下一个链接。</p>
    <div class="fields"><input v-model="query" autofocus placeholder="搜索笔记，或输入新笔记的标题" @vue:mounted="({ el }: any) => el.focus()" @input="cur = 0" @keydown.down.prevent="move(1)" @keydown.up.prevent="move(-1)" @keydown.enter.prevent="!$event.isComposing && choose()" /></div>
    <div class="picker">
      <button v-for="(n, i) in found" :key="n.id" :class="{ on: i === cur }" @mouseenter="cur = i" @click="choose(i)"><FileText /><span>{{ n.title }}</span><em>{{ n.notebook }}</em></button>
      <button v-if="fresh" :class="{ on: cur === found.length }" @mouseenter="cur = found.length" @click="choose(found.length)"><FilePlus2 /><span>新建“{{ fresh }}”</span></button>
      <p v-if="!total" class="empty">没有其他笔记</p>
    </div>
  </Sheet>
</template>
