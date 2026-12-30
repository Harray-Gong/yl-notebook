<script setup lang="ts">
import { computed, onMounted, onUnmounted, reactive, ref } from 'vue'
import { ConnectCancel, ConnectFinish, ConnectStart, OneDriveDirs, OpenAliyun, OpenBaidu, OpenLink, PickSyncFolder } from '../../wailsjs/go/main/App'
import type { main } from '../../wailsjs/go/models'
import { ChevronRight, Cloud, Copy, ExternalLink, LoaderCircle } from '@lucide/vue'
import { attempt, message, toast } from '../ui'

const props = defineProps<{ kind: string; shared?: string }>()
const emit = defineEmits<{ connected: [] }>()
const form = reactive({ provider: '', path: '', clientId: '', client: '' })
const auth = ref<main.AuthView>()
const busy = ref(false)
const error = ref('')
const local = ref<string[]>([])
/** 这台电脑已经登录 OneDrive 时，先选用本机的还是其他账号。 */
const choose = computed(() => props.kind === 'onedrive' && local.value.length > 0)
onMounted(async () => {
  if (props.kind === 'onedrive') local.value = (await attempt(OneDriveDirs())) ?? []
  if (props.kind === 'baidu') pick('folder', '', 'baidu')
  else if (props.kind === 'aliyun') pick('folder', props.shared, 'aliyun')
  else if (!choose.value) pick(props.kind)
})
// 与后端一致：总是放进单独的“YL笔记”文件夹，不会散落在所选目录里
const target = computed(() => {
  const p = form.path.trim().replace(/[\\/]+$/, '')
  const sep = p.includes('\\') ? '\\' : '/'
  return !p || p.split(/[\\/]/).pop() === 'YL笔记' ? p : p + sep + 'YL笔记'
})

function pick(id: string, path = '', client = '') {
  Object.assign(form, { provider: id, path, client, clientId: '' })
  error.value = ''
}
async function pickFolder() {
  const p = await attempt(PickSyncFolder(form.client))
  if (p) form.path = p
}
async function start() {
  busy.value = true
  error.value = ''
  try {
    const a = await ConnectStart(form)
    if (a.needed) {
      auth.value = a
      if (a.url) OpenLink(a.url)
    }
    await ConnectFinish()
    emit('connected')
  } catch (e) {
    if (!/canceled/.test(message(e))) error.value = message(e)
  } finally {
    busy.value = false
    auth.value = undefined
  }
}
async function copy(text: string) {
  await navigator.clipboard.writeText(text)
  toast('已复制')
}
onUnmounted(() => { if (busy.value) ConnectCancel() })
</script>

<template>
  <div v-if="!form.provider && choose" class="group">
    <button v-for="d in local" :key="d" class="row" :title="d" @click="pick('folder', d, 'onedrive')">
      <Cloud /><span>这台电脑已登录的账号{{ local.length > 1 ? '（' + d.split('\\').pop() + '）' : '' }}</span><ChevronRight class="end" />
    </button>
    <button class="row" @click="pick('onedrive')"><Cloud /><span>其他账号（需注册应用）</span><ChevronRight class="end" /></button>
  </div>

  <div v-else-if="auth" class="auth">
    <p>在浏览器打开的页面里输入这个代码：</p>
    <button class="code" title="复制" @click="copy(auth.userCode)">{{ auth.userCode }}<Copy /></button>
    <button class="link" @click="OpenLink(auth.url)">重新打开授权页面<ExternalLink /></button>
    <p class="hint"><LoaderCircle class="spin" /> 正在等待授权…</p>
    <button class="btn" @click="ConnectCancel()">取消</button>
  </div>

  <form v-else-if="form.provider" class="fields" @submit.prevent="start">
    <template v-if="form.provider === 'folder'">
      <p v-if="form.client === 'onedrive'" class="hint">笔记会放进 OneDrive 里单独的文件夹，由电脑上的 OneDrive 客户端自动上传，不需要再次登录。</p>
      <template v-else>
        <p v-if="form.client === 'baidu'" class="hint">先在百度网盘客户端里开启“同步空间”，再在下面选择它的目录。<button type="button" class="link" @click="attempt(OpenBaidu())">打开百度网盘<ExternalLink /></button></p>
        <template v-else-if="form.client === 'aliyun'">
          <p class="hint">选一个目录给阿里云盘{{ shared ? '，默认和 OneDrive 用同一个' : '' }}。不要选正在编辑的笔记文件夹，否则一改动就会上传。</p>
        </template>
        <p v-else class="hint">可以选择网盘客户端的同步目录，由客户端负责上传。笔记会放进其中单独的“YL笔记”文件夹。</p>
        <div class="inline"><input v-model="form.path" :placeholder="form.client === 'baidu' ? '百度网盘的同步目录' : form.client === 'aliyun' ? '给阿里云盘的目录' : '文件夹路径'" /><button type="button" class="btn" @click="pickFolder">选择…</button></div>
      </template>
      <p v-if="target" class="hint target">存放位置：<b>{{ target }}</b></p>
      <p v-if="form.client === 'aliyun'" class="hint">在阿里云盘客户端里点“自动同步文件夹”，也设成这个存放位置。<button type="button" class="link" @click="attempt(OpenAliyun())">打开阿里云盘<ExternalLink /></button> <button v-if="target" type="button" class="link" @click="copy(target)">复制位置<Copy /></button></p>
    </template>
    <template v-else>
      <p class="hint">在 Microsoft Entra 注册应用：账户类型选同时包含组织和个人账户的一项（Any Entra ID Tenant + Personal Microsoft accounts），在“身份验证”里开启“允许公共客户端流”（Allow public client flows），再填入应用程序(客户端) ID。 <button type="button" class="link" @click="OpenLink('https://entra.microsoft.com/')">打开平台<ExternalLink /></button></p>
      <input v-model="form.clientId" placeholder="应用程序(客户端) ID" autocomplete="off" />
    </template>
    <p v-if="error" class="error">{{ error }}</p>
    <div class="actions">
      <button v-if="choose" type="button" class="btn" :disabled="busy" @click="form.provider = ''">返回</button>
      <button class="btn primary" :disabled="busy">{{ busy ? '正在连接…' : '连接' }}</button>
    </div>
  </form>
</template>
