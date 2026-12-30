<script setup lang="ts">
// 从云盘恢复：列出和云盘不一致的文件，选中的变回云盘里的版本。打开期间后台暂停同步。
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import * as api from '../../wailsjs/go/main/App'
import type { main, sync } from '../../wailsjs/go/models'
import { CloudDownload, FileClock, LoaderCircle, Trash2 } from '@lucide/vue'
import Sheet from './Sheet.vue'
import { message, providerName, toast } from '../ui'

const props = defineProps<{ remotes: main.RemoteView[] }>()
const emit = defineEmits<{ close: [] }>()
const from = ref(props.remotes[0].id)
const list = ref<sync.Diff[]>(), picked = ref<string[]>([])
const error = ref(''), busy = ref(false)
const kinds: Record<string, { text: string; icon: typeof Trash2 }> = {
  changed: { text: '换回云盘的版本', icon: FileClock },
  missing: { text: '本机没有，取回', icon: CloudDownload },
  extra: { text: '云盘没有，移到回收站', icon: Trash2 },
}
/** 通过网盘客户端同步的，恢复时读的是电脑上的同步目录。 */
const source = computed(() => { const r = props.remotes.find((x) => x.id === from.value); return r?.provider === 'folder' ? r.path : '' })
const all = computed({
  get: () => !!list.value?.length && picked.value.length === list.value.length,
  set: (on) => { picked.value = on ? list.value!.map((d) => d.path) : [] },
})
let turn = 0
async function load() {
  const mine = ++turn
  list.value = undefined
  picked.value = []
  error.value = ''
  try {
    const l = (await api.RestorePreview(from.value)) ?? []
    if (mine !== turn) return
    list.value = l
    all.value = true
  } catch (e) {
    if (mine === turn) error.value = message(e)
  }
}
watch(from, load)
onMounted(load)
onUnmounted(() => { turn++; api.RestoreCancel() })

async function apply() {
  busy.value = true
  try {
    const n = await api.RestoreApply(from.value, picked.value)
    toast(`已恢复 ${n} 个文件`)
    emit('close')
  } catch (e) {
    await load()
    error.value = message(e)
  } finally {
    busy.value = false
  }
}
const close = () => { if (!busy.value) emit('close') }
</script>
<template>
  <Sheet class="restore" @close="close">
    <h3>从云盘恢复</h3>
    <label v-if="remotes.length > 1" class="inline from">恢复自<select v-model="from" :disabled="busy"><option v-for="r in remotes" :key="r.id" :value="r.id">{{ providerName(r.id) }}</option></select></label>
    <p v-if="source" class="hint">读取电脑上的同步目录：{{ source }}</p>
    <p v-if="error" class="error lines">{{ error }}</p>
    <p v-if="!list && !error" class="hint"><LoaderCircle class="spin" /> 正在比较…</p>
    <p v-else-if="list && !list.length" class="hint">本机和 {{ providerName(from) }} 完全一致，没有需要恢复的。</p>
    <template v-else-if="list">
      <p class="hint">放弃还没同步的修改。只列出和 {{ providerName(from) }} 不一致的文件，其他文件不会动。</p>
      <div class="group diffs">
        <label class="row all"><input v-model="all" type="checkbox" :disabled="busy" /><span>全选</span><em class="end">{{ picked.length }} / {{ list.length }}</em></label>
        <div class="scroll">
          <label v-for="d in list" :key="d.path" class="row" :title="d.path"><input v-model="picked" type="checkbox" :value="d.path" :disabled="busy" /><span class="name">{{ d.path.replace(/\.md$/i, '') }}</span><em class="end"><component :is="kinds[d.kind].icon" />{{ kinds[d.kind].text }}</em></label>
        </div>
      </div>
      <p class="hint">换掉的笔记可以在“历史版本”里找回，附件和多出的文件会进回收站。</p>
    </template>
    <div class="actions">
      <button class="btn" :disabled="busy" @click="close">{{ list && !list.length ? '关闭' : '取消' }}</button>
      <button v-if="list?.length" class="btn primary" :disabled="busy || !picked.length" @click="apply">{{ busy ? '正在恢复…' : `恢复 ${picked.length} 个文件` }}</button>
    </div>
  </Sheet>
</template>
