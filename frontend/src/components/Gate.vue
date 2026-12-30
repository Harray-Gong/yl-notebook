<script setup lang="ts">
import { ref } from 'vue'
import { ChooseDir, RetryDir, UseDefaultDir } from '../../wailsjs/go/main/App'
import type { main } from '../../wailsjs/go/models'
import { NotebookPen } from '@lucide/vue'
import { message } from '../ui'

const props = defineProps<{ status: main.Status }>()
const emit = defineEmits<{ changed: [] }>()
const error = ref(props.status.error), busy = ref(false)

async function run(f: () => Promise<unknown>) {
  busy.value = true
  error.value = ''
  try {
    if ((await f()) !== false) emit('changed')
  } catch (e) {
    error.value = message(e)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <main class="gate">
    <div class="card">
      <div class="badge"><NotebookPen /></div>
      <h1>{{ status.dir ? '打不开笔记文件夹' : '欢迎使用 YL 笔记' }}</h1>
      <p v-if="status.dir" class="hint">{{ status.dir }}</p>
      <p v-else class="hint">笔记就是文件夹里的普通 Markdown 文件，与 Obsidian 格式相同，可以两边一起用。</p>
      <p v-if="error" class="error">{{ error }}</p>
      <button v-if="status.dir" class="btn primary big" :disabled="busy" @click="run(RetryDir)">重试</button>
      <button v-else class="btn primary big" :disabled="busy" @click="run(UseDefaultDir)">开始使用</button>
      <button class="link" :disabled="busy" @click="run(ChooseDir)">{{ status.dir ? '选择其他文件夹…' : '选择文件夹或已有的 Obsidian 仓库…' }}</button>
      <p v-if="!status.dir" class="hint">默认保存在 {{ status.default }}</p>
    </div>
  </main>
</template>
