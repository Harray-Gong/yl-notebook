<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import * as api from '../../wailsjs/go/main/App'
import type { main } from '../../wailsjs/go/models'
import { ChevronLeft, Cloud, Folder, HardDrive, Settings2, X } from '@lucide/vue'
import CloudConnect from './CloudConnect.vue'
import Sheet from './Sheet.vue'
import { theme, themes } from '../theme'
import { attempt, confirm, providerName, providers, setWelcome, toast, welcomeOn, when } from '../ui'

const props = defineProps<{ sync?: main.SyncStatus }>()
const emit = defineEmits<{ close: []; moved: []; guide: []; welcome: [] }>()
const tab = ref('')
const menu = [{ id: 'general', name: '通用', icon: Settings2 }, { id: 'files', name: '笔记文件夹', icon: Folder }]
const remotes = ref<main.RemoteView[]>([]), reconnect = ref(false)
const linked = (id: string) => remotes.value.find((r) => r.id === id)
const remote = computed(() => linked(tab.value))
/** 其他文件夹不再单独提供；已经在用的仍要能看到和断开。 */
const clouds = computed(() => providers.filter((p) => p.id !== 'folder' || linked('folder')).map((p) => ({ ...p, icon: p.id === 'folder' ? HardDrive : Cloud })))
const title = computed(() => [...menu, ...clouds.value].find((m) => m.id === tab.value)?.name)
/** 笔记已放进 OneDrive 目录时，阿里云盘直接用同一个目录。 */
const shared = computed(() => { const r = linked('onedrive'); return r?.client ? r.path : '' })
const ways: Record<string, string> = { onedrive: '本机 OneDrive 客户端', baidu: '百度网盘同步空间', aliyun: '阿里云盘自动同步文件夹' }
const welcome = ref(welcomeOn())
watch(welcome, setWelcome)
const settings = reactive({ sync_minutes: 10 })
const status = ref<main.Status>(), ready = ref(false)

const loadRemotes = async () => { remotes.value = (await attempt(api.GetRemotes())) ?? [] }
watch(() => props.sync, loadRemotes)
onMounted(async () => {
  Object.assign(settings, await attempt(api.GetSettings()))
  status.value = await attempt(api.Status())
  await loadRemotes()
  tab.value ||= (remotes.value.find((r) => r.error) ?? remotes.value[0])?.id ?? 'onedrive'
  ready.value = true
})
watch(tab, () => { reconnect.value = false })
watch(clouds, (list) => { if (tab.value === 'folder' && !list.some((c) => c.id === 'folder')) tab.value = 'onedrive' })
const save = () => attempt(api.SaveSettings({ ...settings }))
async function connected() {
  reconnect.value = false
  toast('云盘已连接，开始同步')
  await loadRemotes()
}
async function disconnect() {
  if (await confirm(`断开${providerName(tab.value)}？`, '本机和云盘里的笔记都会保留，只是不再同步。其他云盘不受影响。', '断开')) {
    await attempt(api.Disconnect(tab.value))
    await loadRemotes()
  }
}
async function copy(text: string) {
  await navigator.clipboard.writeText(text)
  toast('已复制')
}
async function move() {
  if (await attempt(api.ChooseDir())) emit('moved')
}
</script>
<template>
  <Sheet split @close="emit('close')">
    <nav class="side-menu">
      <button v-for="m in menu" :key="m.id" class="item" :class="{ on: tab === m.id }" @click="tab = m.id"><component :is="m.icon" /><span>{{ m.name }}</span></button>
      <h4>云盘同步</h4>
      <button v-for="m in clouds" :key="m.id" class="item" :class="{ on: tab === m.id }" @click="tab = m.id">
        <component :is="m.icon" /><span>{{ m.name }}</span><i v-if="linked(m.id)" class="live" :class="{ bad: linked(m.id)?.error }" :title="linked(m.id)?.error ? '同步出错' : '已连接'"></i>
      </button>
    </nav>

    <section class="setting">
      <header>
        <button v-if="reconnect" class="icon back" title="返回" @click="reconnect = false"><ChevronLeft /></button>
        <h3>{{ reconnect ? '重新连接 ' : '' }}{{ title }}</h3><button class="icon" title="关闭" @click="emit('close')"><X /></button>
      </header>

      <div v-if="tab === 'general'" class="body">
        <div class="group">
          <div class="row"><span>外观</span><div class="segment end" role="radiogroup" aria-label="外观"><button v-for="t in themes" :key="t.id" role="radio" :aria-checked="theme === t.id" :class="{ on: theme === t.id }" @click="theme = t.id">{{ t.name }}</button></div></div>
          <label class="row"><span>启动时显示欢迎窗口</span><input v-model="welcome" type="checkbox" role="switch" class="switch end" /></label>
          <div class="row"><span>新手引导</span><button class="btn end" @click="emit('guide')">再看一遍</button></div>
          <div class="row"><span>欢迎文档和开源协议</span><button class="btn end" @click="emit('welcome')">打开</button></div>
        </div>
        <b>同步</b>
        <div class="group">
          <label class="row"><span>自动同步</span>
            <select v-model.number="settings.sync_minutes" class="end" @change="save"><option :value="0">关闭，只手动同步</option><option :value="5">每 5 分钟</option><option :value="10">每 10 分钟</option><option :value="30">每 30 分钟</option><option :value="60">每小时</option><option :value="120">每 2 小时</option><option :value="360">每 6 小时</option><option :value="1440">每天</option></select>
          </label>
        </div>
        <p class="hint">到时间后，把有改动的文件同步到所有已连接的云盘。也可以点左下角的同步按钮，随时同步到云盘，或从云盘恢复、放弃还没同步的修改。</p>
      </div>

      <div v-else-if="tab === 'files'" class="body">
        <div class="group">
          <div class="row"><span>位置</span><em class="end" :title="status?.dir">{{ status?.dir }}</em></div>
        </div>
        <p class="hint">里面是普通的 Markdown 文件和附件，可以用 Obsidian 打开同一个文件夹。更改位置只是切换到另一个文件夹，不会移动现有文件。</p>
        <template v-if="status?.problems.length">
          <b>需要留意</b>
          <p class="error lines">{{ status.problems.join('\n') }}</p>
        </template>
        <div class="actions"><button class="btn" @click="move">更改位置…</button><button class="btn primary" @click="attempt(api.OpenDir())">打开文件夹</button></div>
      </div>

      <div v-else-if="remote && !reconnect" class="body">
        <div class="group">
          <div class="row"><span>连接方式</span><em class="end">{{ remote.client ? ways[remote.client] : remote.provider === 'folder' ? '文件夹' : '账号授权' }}</em></div>
          <div v-if="remote.provider !== 'onedrive'" class="row"><span>位置</span><em class="end" :title="remote.path">{{ remote.path }}</em></div>
          <div class="row"><span>上次成功同步</span><em class="end">{{ remote.lastSync ? when(remote.lastSync) : '尚未完成' }}</em></div>
        </div>
        <p v-if="remote.error" class="error lines">{{ remote.error }}</p>
        <p v-if="remote.id === 'aliyun'" class="hint">阿里云盘客户端里的“自动同步文件夹”要设成上面这个位置，笔记才会上传。<button class="link" @click="copy(remote.path)">复制位置</button></p>
        <p class="hint">可以同时连接多个云盘，内容会保持一致。什么时候同步在“通用”里设置。</p>
        <div class="actions spread">
          <button class="btn danger" @click="disconnect">断开</button><span class="grow"></span>
          <button class="btn" @click="reconnect = true">重新连接</button>
          <button class="btn primary" :disabled="sync?.running" @click="api.SyncNow()">{{ sync?.running ? '正在同步…' : '立即同步' }}</button>
        </div>
      </div>

      <div v-else-if="ready" class="body">
        <CloudConnect :key="tab" :kind="tab" :shared="shared" @connected="connected" />
        <p class="hint">笔记和附件原样存到云盘，目录与本机相同，可以直接打开。同步不加密，云盘服务商和能登录你账号的人都能看到内容。</p>
      </div>
    </section>
  </Sheet>
</template>
