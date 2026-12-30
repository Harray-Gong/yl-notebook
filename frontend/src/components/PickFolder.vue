<script setup lang="ts">
import { computed, ref } from 'vue'
import * as api from '../../wailsjs/go/main/App'
import { Check, Folder, FolderPlus, Inbox } from '@lucide/vue'
import Sheet from './Sheet.vue'
import { attempt } from '../ui'
const props = defineProps<{ title: string; folders: string[]; current: string }>()
const emit = defineEmits<{ close: []; pick: [path: string] }>()
const query = ref(''), cur = ref(0)
const typed = computed(() => query.value.trim().replace(/\\/g, '/').replace(/^\/+|\/+$/g, ''))
const rows = computed(() => {
  const q = typed.value.toLowerCase()
  const found: { path: string; fresh?: boolean }[] = (q ? [] : ['']).concat(props.folders.filter((f) => f.toLowerCase().includes(q))).map((path) => ({ path }))
  if (q && !props.folders.some((f) => f.toLowerCase() === q)) found.push({ path: typed.value, fresh: true })
  return found
})
async function choose(i = cur.value) {
  const r = rows.value[i]
  if (!r) return
  const path = r.fresh ? await attempt(api.CreateFolder(r.path)) : r.path
  if (path !== undefined) emit('pick', path)
}
const move = (d: number) => { cur.value = (cur.value + d + rows.value.length) % rows.value.length }
</script>
<template>
  <Teleport to="body">
    <Sheet @close="emit('close')">
      <h3>{{ title }}</h3>
      <div class="fields"><input v-model="query" placeholder="搜索，或输入新文件夹的名称" @vue:mounted="({ el }: any) => el.focus()" @input="cur = 0" @keydown.down.prevent="move(1)" @keydown.up.prevent="move(-1)" @keydown.enter.prevent="!$event.isComposing && choose()" /></div>
      <div class="picker">
        <button v-for="(r, i) in rows" :key="r.path + r.fresh" :class="{ on: i === cur }" @mouseenter="cur = i" @click="choose(i)">
          <FolderPlus v-if="r.fresh" /><Folder v-else-if="r.path" /><Inbox v-else />
          <span>{{ r.fresh ? `新建文件夹“${r.path}”` : r.path || '最外层（不放进文件夹）' }}</span><Check v-if="!r.fresh && r.path === current" />
        </button>
      </div>
    </Sheet>
  </Teleport>
</template>
