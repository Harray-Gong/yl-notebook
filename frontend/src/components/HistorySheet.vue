<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { History, RevertNote } from '../../wailsjs/go/main/App'
import type { main } from '../../wailsjs/go/models'
import Sheet from './Sheet.vue'
import { attempt } from '../ui'
const props = defineProps<{ id: string }>()
const emit = defineEmits<{ close: []; reverted: [n: main.Detail] }>()
const items = ref<main.HistoryItem[]>(), picked = ref<main.HistoryItem>()
onMounted(async () => {
  items.value = (await attempt(History(props.id))) ?? []
  picked.value = items.value[0]
})
async function revert() {
  const n = await attempt(RevertNote(props.id, picked.value!.stamp))
  if (n) emit('reverted', n)
}
</script>
<template>
  <Sheet wide @close="emit('close')">
    <h3>历史版本</h3>
    <p v-if="items && !items.length" class="hint">还没有历史版本。编辑时会自动留存旧内容，最多每 10 分钟一份，只保存在这台电脑上。</p>
    <div v-else class="versions">
      <div class="scroll"><button v-for="h in items" :key="h.stamp" :class="{ on: h === picked }" @click="picked = h">{{ new Date(h.stamp).toLocaleString('zh-CN') }}</button></div>
      <div class="content"><b>{{ picked?.title || '未命名' }}</b><pre>{{ picked?.body }}</pre></div>
    </div>
    <div class="actions">
      <button class="btn" @click="emit('close')">关闭</button>
      <button v-if="picked" class="btn primary" @click="revert">恢复到这个版本</button>
    </div>
  </Sheet>
</template>
