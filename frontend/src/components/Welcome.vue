<script setup lang="ts">
// 启动时的欢迎小窗：浮在笔记上面，不挡操作，由用户手动关闭。
// 勾选“不再显示”后以后不再出现，可以在设置里重新打开。
import { onMounted, onUnmounted, ref, watch } from 'vue'
import { NotebookPen, X } from '@lucide/vue'
import { setWelcome, welcomeOn } from '../ui'

const emit = defineEmits<{ done: [] }>()
const now = new Date(), h = now.getHours()
const greeting = h < 5 ? '夜深了' : h < 11 ? '早上好' : h < 13 ? '中午好' : h < 18 ? '下午好' : '晚上好'
const date = now.toLocaleDateString('zh-CN', { month: 'long', day: 'numeric', weekday: 'long' }).replace('日星', '日 星')
const never = ref(!welcomeOn())
watch(never, (v) => setWelcome(!v))
const key = (e: KeyboardEvent) => { if (e.key === 'Escape' && !document.querySelector('.scrim')) emit('done') }
onMounted(() => window.addEventListener('keydown', key))
onUnmounted(() => window.removeEventListener('keydown', key))
</script>

<template>
  <div class="welcome" role="dialog" aria-label="欢迎">
    <button class="icon shut" title="关闭" @click="emit('done')"><X /></button>
    <div class="badge"><NotebookPen /></div>
    <h1>{{ greeting }}，欢迎使用 YL 笔记</h1>
    <p>{{ date }}</p>
    <button class="btn primary big" @click="emit('done')">知道了</button>
    <label><input v-model="never" type="checkbox" />下次启动不再显示</label>
  </div>
</template>
