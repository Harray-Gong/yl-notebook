<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { Status } from '../wailsjs/go/main/App'
import type { main } from '../wailsjs/go/models'
import Gate from './components/Gate.vue'
import Workspace from './components/Workspace.vue'
import Welcome from './components/Welcome.vue'
import WindowButtons from './components/WindowButtons.vue'
import Sheet from './components/Sheet.vue'
import { ask, attempt, toasts, welcomeOn } from './ui'

const status = ref<main.Status>()
const welcome = ref(welcomeOn()) // 还没选笔记文件夹时，开始页本身就是欢迎页

async function refresh() {
  status.value = await attempt(Status())
  if (!status.value?.ready) welcome.value = false
  document.documentElement.dataset.platform = status.value?.platform
}
onMounted(refresh)
</script>

<template>
  <WindowButtons v-if="status?.platform === 'windows'" />
  <template v-if="status">
    <Workspace v-if="status.ready" :key="status.dir" :greeting="welcome" @moved="refresh" />
    <Gate v-else :status="status" @changed="refresh" />
  </template>

  <Transition name="welcome" type="transition"><Welcome v-if="welcome && status?.ready" @done="welcome = false" /></Transition>

  <Sheet v-if="ask.open" small @close="ask.done(false)">
    <h3>{{ ask.title }}</h3>
    <p class="hint">{{ ask.text }}</p>
    <div class="actions">
      <button class="btn" @click="ask.done(false)">{{ ask.cancel }}</button>
      <button class="btn danger" @click="ask.done(true)">{{ ask.ok }}</button>
    </div>
  </Sheet>
  <div class="toasts" aria-live="polite">
    <div v-for="t in toasts" :key="t.id" class="toast" :class="{ error: t.error }">{{ t.text }}</div>
  </div>
</template>
