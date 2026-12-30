<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import * as api from '../../wailsjs/go/main/App'
import { EventsOn } from '../../wailsjs/runtime/runtime'
import type { main } from '../../wailsjs/go/models'
import { ChevronDown, Cloud, CloudAlert, CloudDownload, CloudOff, CloudUpload, FilePlus2, FileText, Folder, FolderInput, FolderOpen, Hash, LayoutTemplate, LoaderCircle, NotebookText, PanelLeft, Paperclip, Pin, Search, Settings, Settings2, Sparkles, SquarePen, Trash2, TriangleAlert, X } from '@lucide/vue'
import FolderTree from './FolderTree.vue'
import Guide from './Guide.vue'
import NoteEditor from './NoteEditor.vue'
import PickFolder from './PickFolder.vue'
import PopMenu, { type MenuItem } from './PopMenu.vue'
import RestoreSheet from './RestoreSheet.vue'
import SettingsSheet from './SettingsSheet.vue'
import TagSky from './TagSky.vue'
import { locate, steps, type Step } from '../guide'
import { clearImages } from '../markdown'
import { attempt, confirm, providerName, stamp, toast, when } from '../ui'
import { getPref, prefsSaved, setPref } from '../prefs'

const props = defineProps<{ greeting: boolean }>()
const emit = defineEmits<{ moved: [] }>()
type View = { type: 'all' | 'trash' | 'template' | 'folder' | 'tag'; name: string }
const notes = ref<main.Summary[]>([])
const folders = ref<string[]>([])
const view = ref<View>({ type: 'all', name: '' })
const query = ref(''), hits = ref<string[] | null>(null)
const current = ref<string>()
const editor = ref<InstanceType<typeof NoteEditor>>()
const settings = ref(false), restoring = ref(false)
const sync = ref<main.SyncStatus>(), remotes = ref<main.RemoteView[]>([])
const searchBox = ref<HTMLInputElement>()
// 收起后只留正文，下次打开保持原样
const slim = ref(getPref('slim') === 'on')
watch(slim, (on) => setPref('slim', on ? 'on' : 'off'))
/** 搜索结果在列表里，收起时先展开。 */
async function focusSearch() {
  slim.value = false
  await nextTick()
  searchBox.value?.select()
}

const live = computed(() => notes.value.filter((n) => !n.trashed && !n.template))
const templates = computed(() => notes.value.filter((n) => !n.trashed && n.template))
const tally = (keys: (n: main.Summary) => string[]) => {
  const m = new Map<string, number>()
  for (const n of live.value) for (const k of keys(n)) if (k) m.set(k, (m.get(k) ?? 0) + 1)
  return [...m].sort((a, b) => a[0].localeCompare(b[0], 'zh-CN'))
}
/** 每个文件夹里的笔记数，包括下级文件夹。 */
const counts = computed(() => new Map(tally((n) => n.notebook.split('/').map((_, i, all) => all.slice(0, i + 1).join('/')))))
const tags = computed(() => tally((n) => n.tags))
/** 侧栏里的标签：不多时全列出，多了只留最常用的几个，正在看的那个始终在。 */
const sideTags = computed(() => {
  if (tags.value.length <= 8) return tags.value
  const top = [...tags.value].sort((a, b) => b[1] - a[1]).slice(0, 6)
  const now = view.value.type === 'tag' ? tags.value.find(([name]) => name === view.value.name) : undefined
  return now && !top.includes(now) ? [...top, now] : top
})
const sky = ref(false)
async function pickTag(name: string) {
  sky.value = false
  slim.value = false
  await go('tag', name)
}
const trashCount = computed(() => notes.value.filter((n) => n.trashed).length)
const title = computed(() => hits.value ? '搜索结果' : view.value.type === 'template' ? '模板' : view.value.type === 'folder' ? view.value.name.replace(/^.*\//, '') : view.value.name || (view.value.type === 'trash' ? '回收站' : '全部笔记'))

const shown = computed(() => {
  if (hits.value) {
    const byId = new Map(notes.value.map((n) => [n.id, n]))
    return hits.value.flatMap((id) => byId.get(id) ?? []).filter((n) => !n.template)
  }
  const { type, name } = view.value
  if (type === 'trash') return notes.value.filter((n) => n.trashed)
  if (type === 'template') return [...templates.value].sort((a, b) => a.title.localeCompare(b.title, 'zh-CN'))
  return live.value.filter((n) =>
    type === 'all' ? true : type === 'folder' ? n.notebook === name || n.notebook.startsWith(name + '/') : n.tags.includes(name)) // 置顶在前，其余新建的在前
    .sort((a, b) => Number(b.pinned) - Number(a.pinned) || Date.parse(b.createdAt) - Date.parse(a.createdAt))
})
const isActive = (type: View['type'], name = '') => !hits.value && view.value.type === type && view.value.name === name

async function reload() {
  const [list, dirs] = await Promise.all([attempt(api.ListNotes()), attempt(api.ListFolders())])
  if (list) notes.value = list
  if (dirs) folders.value = dirs
  if (view.value.type === 'folder' && !folders.value.includes(view.value.name)) view.value = { type: 'all', name: '' }
  if (query.value.trim()) hits.value = (await attempt(api.Search(query.value))) ?? []
  if (current.value && !notes.value.some((n) => n.id === current.value)) current.value = undefined
}
async function go(type: View['type'], name = '') {
  query.value = ''
  hits.value = null
  view.value = { type, name }
  await open(shown.value[0]?.id)
}
async function open(id?: string) {
  if (id === current.value) return
  if ((await editor.value?.flush()) === false) return
  current.value = id
}
/** 新建笔记；template 是模板 ID，空表示空白。在“模板”里新建的就是模板。 */
let creating = Promise.resolve()
function create(template = '', name = '') {
  return (creating = creating.then(() => createOne(template, name)).catch((e) => toast(String(e), true))) // 连点几下就依次建几篇
}
async function createOne(template: string, name: string) {
  if ((await editor.value?.flush()) === false) return
  const v = view.value
  if (v.type === 'trash' || (template && v.type === 'template')) view.value = { type: 'all', name: '' }
  query.value = ''
  hits.value = null
  const inTemplates = view.value.type === 'template'
  const edit = {
    title: inTemplates ? '新模板' : template ? `${name} ${new Date().toLocaleDateString('sv')}` : '', body: '', pinned: false,
    notebook: inTemplates ? view.value.name : v.type === 'folder' ? v.name : '', tags: v.type === 'tag' ? [v.name] : [],
  }
  const n = await attempt(template ? api.CreateFromTemplate(template, edit) : api.CreateNote(edit))
  if (!n) return
  await reload()
  current.value = n.id
  await nextTick()
  editor.value?.focusNew(n.id)
}

/** 标题被截断时，悬停显示全名。 */
function fullTitle(e: PointerEvent, title: string) {
  const el = e.currentTarget as HTMLElement
  if (!el.dataset.tip) el.title = el.scrollWidth > el.clientWidth ? title : ''
}

// ---- 模板 ----
async function openTemplates() {
  const dir = await attempt(api.OpenTemplates()) // 第一次会把内置模板写成文件，之后随便改
  if (!dir) return
  await reload()
  await go('template', dir)
}
async function saveAsTemplate() {
  if (!(await settle()) || !current.value) return
  const n = await attempt(api.GetNote(current.value)), dir = n && (await attempt(api.OpenTemplates()))
  if (!n || !dir) return
  if (await attempt(api.CreateNote({ title: n.title, body: n.body, tags: n.tags, notebook: dir, pinned: false }))) {
    toast(`已存为模板“${n.title}”，可以在左侧的“模板”里修改`)
    await reload()
  }
}
async function newMenu(e: MouseEvent) {
  const r = (e.currentTarget as HTMLElement).closest('.new')!.getBoundingClientRect()
  const list = (await attempt(api.ListTemplates())) ?? []
  const now = notes.value.find((n) => n.id === current.value)
  popup.value = {
    x: r.left, y: r.bottom + 6, items: [
      { label: '空白笔记', icon: SquarePen, key: 'Ctrl+N', run: () => { if (view.value.type === 'template') view.value = { type: 'all', name: '' }; create() } },
      { sep: true },
      ...list.slice(0, 15).map((t) => ({ label: t.name, icon: LayoutTemplate, run: () => create(t.id, t.name) })),
      ...(list.length ? [{ sep: true }] : []),
      { label: '把当前笔记存为模板', icon: FilePlus2, disabled: !now || now.trashed || now.template, run: saveAsTemplate },
      { label: '管理模板…', icon: Settings2, run: openTemplates },
    ],
  }
}

// ---- 文件夹 ----
const settle = async () => (await editor.value?.flush()) !== false
async function foldersChanged() {
  await reload()
  if (current.value) await editor.value?.refresh()
  else current.value = shown.value[0]?.id
}
async function renamed(from: string, to: string) {
  const { type, name } = view.value
  const list = await attempt(api.ListFolders())
  if (list) folders.value = list
  if (type === 'folder' && (name === from || name.startsWith(from + '/'))) view.value = { type, name: to + name.slice(from.length) }
  await foldersChanged()
}
async function selectFolder(path: string) {
  if (!folders.value.includes(path)) await reload() // 刚建好的
  await go('folder', path)
}
async function createIn(path: string) {
  view.value = { type: 'folder', name: path }
  await create()
}
async function moveNote(id: string, folder: string) {
  placing.value = undefined
  const n = notes.value.find((x) => x.id === id)
  if (!n || n.notebook === folder || !(await settle())) return
  if (await attempt(api.MoveNote(id, folder).then(() => true))) toast(folder ? `已移动到“${folder}”` : '已移到最外层')
  await foldersChanged()
}
const placing = ref<main.Summary>()
const popup = ref<{ items: MenuItem[]; x: number; y: number }>()
function noteMenu(e: MouseEvent, n: main.Summary) {
  if (n.trashed) return
  const inFolder = n.template ? [] : [{ label: '移动到文件夹…', icon: FolderInput, run: () => { placing.value = n } }]
  popup.value = {
    x: e.clientX, y: e.clientY, items: [
      ...inFolder,
      { label: '在文件管理器中显示', icon: FolderOpen, run: () => attempt(api.RevealNote(n.id)) },
      { sep: true },
      { label: '移到回收站', icon: Trash2, run: async () => { if (await settle()) { await attempt(api.TrashNote(n.id)); await foldersChanged() } } },
    ],
  }
}
const drag = (e: DragEvent, n: main.Summary) => { e.dataTransfer!.setData('text/x-note', n.id); e.dataTransfer!.effectAllowed = 'move' }

async function emptyTrash() {
  if (await confirm('清空回收站？', `${trashCount.value} 个文件会从这台电脑的回收站里永久删除，无法恢复。`, '清空')) {
    if ((await editor.value?.flush()) === false) return
    current.value = undefined
    await attempt(api.EmptyTrash())
    await reload()
  }
}
/** 其他程序或同步改动了文件之后刷新界面。 */
async function filesChanged() {
  clearImages()
  await reload()
  if (!current.value) current.value = shown.value[0]?.id
  else await editor.value?.refresh()
}
let asking = false
async function hold(where: string) {
  if (asking) return
  asking = true
  const remove = where === 'local'
    ? await confirm('要删除这些笔记吗？', '笔记文件夹里有大量文件突然消失。如果不是你删除的，请选择“恢复”。确认删除后，笔记会进回收站，云盘和其他设备上的也会删除。', '确认删除', '恢复')
    : await confirm('要删除本机的笔记吗？', `${providerName(where)}里有大量文件突然消失。如果不是你删除的，请选择“重新上传”。确认删除后，本机对应的笔记会移到回收站，其他云盘上的也会删除。`, '确认删除', '重新上传')
  await attempt(api.ResolveHold(where, remove))
  asking = false
}
async function follow(id: string) {
  if ((await editor.value?.flush()) !== false) current.value = id
}
async function moved() {
  settings.value = false
  emit('moved')
}
const focused = () => api.Rescan()

let timer = 0
watch(query, (q) => {
  clearTimeout(timer)
  timer = window.setTimeout(async () => { hits.value = q.trim() ? ((await attempt(api.Search(q))) ?? []) : null }, 120)
})

const loadRemotes = async () => { remotes.value = (await attempt(api.GetRemotes())) ?? [] }
async function closeSettings() {
  settings.value = false
  await loadRemotes()
}
const syncText = computed(() => {
  if (!remotes.value.length) return '未开启同步'
  if (sync.value?.running) return '正在同步…'
  if (sync.value?.error) return '同步出错'
  const t = sync.value?.time || remotes.value.map((r) => r.lastSync).sort().pop()
  return t ? `已同步 ${when(t)}` : '等待同步'
})
/** 左下角的同步菜单：把改动传上去，或放弃改动、换回云盘里的版本。 */
let manual = false
function syncMenu(e: MouseEvent) {
  if (!remotes.value.length) { settings.value = true; return }
  const r = (e.currentTarget as HTMLElement).getBoundingClientRect(), busy = sync.value?.running
  popup.value = {
    x: r.left, y: r.top - 128, items: [
      { label: '同步到云盘', icon: CloudUpload, disabled: busy, run: async () => { if (await settle()) { manual = true; api.SyncNow() } } },
      { label: '从云盘恢复…', icon: CloudDownload, disabled: busy, run: async () => { if (await settle()) restoring.value = true } },
      { sep: true },
      { label: sync.value?.error ? '查看同步错误…' : '同步设置…', icon: sync.value?.error ? CloudAlert : Settings2, run: () => { settings.value = true } },
    ],
  }
}

async function openWelcome() {
  await closeSettings()
  if (!(await settle())) return
  const id = await attempt(api.OpenWelcome())
  if (!id) return
  await reload()
  await go('all')
  await open(id)
}

// ---- 新手引导 ----
// 分两部分：主界面，和打开笔记后才有的编辑区。各自看过一次就不再自动出现。
const guide = ref<Step[]>(), loaded = ref(false)
let wasSlim = false
const seen = () => (getPref('guide') ?? '').split(',')
async function startGuide(all: boolean) {
  if (guide.value || (!all && (!loaded.value || props.greeting || document.querySelector('.scrim')))) return
  const want = steps.filter((s) => all || !seen().includes(s.part))
  if (!want.length || (!current.value && want.every((s) => s.part === 'edit'))) return
  const was = slim.value
  if (want.some((s) => s.part === 'main')) slim.value = false // 要介绍的按钮在侧栏里
  await new Promise((r) => setTimeout(r, 400)) // 等侧栏和笔记显示出来
  const list = want.filter((s) => locate(s.at))
  if (guide.value || !list.length || document.querySelector('.scrim')) { slim.value = was; return }
  wasSlim = was
  guide.value = list
}
function endGuide() {
  setPref('guide', [...new Set([...seen(), ...guide.value!.map((s) => s.part)])].filter(Boolean).join(','))
  guide.value = undefined
  if (wasSlim) slim.value = true
}
watch([loaded, () => props.greeting, current], () => startGuide(false))

const offs: (() => void)[] = []
function keys(e: KeyboardEvent) {
  if (!(e.ctrlKey || e.metaKey) || e.shiftKey || e.altKey) return
  const f = { n: () => create(), f: focusSearch, s: () => editor.value?.flush(), '\\': () => { slim.value = !slim.value } }[e.key.toLowerCase()]
  if (f && !document.querySelector('.scrim, .guide')) { e.preventDefault(); f() }
}
onMounted(async () => {
  window.addEventListener('keydown', keys)
  window.addEventListener('focus', focused)
  offs.push(EventsOn('changed', filesChanged), EventsOn('hold', hold))
  offs.push(EventsOn('sync', async (s: main.SyncStatus) => {
    sync.value = s
    if (!s.running) {
      await loadRemotes() // 笔记有变化时后台另发 changed
      if (s.hold) hold(s.hold)
      if (manual && !s.error) toast(s.result.pushed || s.result.pulled ? '已同步有改动的文件' : '没有需要同步的改动')
      manual = false
      if (s.result.conflicts) toast(`有 ${s.result.conflicts} 个文件在两边都改过，本机的一份已保存为“冲突副本”`)
    }
  }))
  offs.push(EventsOn('before-close', async () => {
    await prefsSaved()
    if ((await editor.value?.flush()) !== false) api.Quit()
    else api.CancelQuit()
  }))
  await Promise.all([reload(), loadRemotes()])
  sync.value = await api.GetSyncStatus()
  current.value = shown.value[0]?.id
  loaded.value = true
})
onUnmounted(() => {
  window.removeEventListener('keydown', keys)
  window.removeEventListener('focus', focused)
  offs.forEach((f) => f())
})
</script>

<template>
  <div class="workspace" :class="{ folded: slim }">
    <div class="drag edge"></div>
    <button class="icon side" :title="slim ? '展开侧栏 (Ctrl+\\)' : '收起侧栏，只看正文 (Ctrl+\\)'" @click="slim = !slim"><PanelLeft /></button>
    <nav class="sidebar">
      <div class="drag top"></div>
      <div class="scroll">
        <button class="item" :class="{ on: isActive('all') }" @click="go('all')"><NotebookText /><span>全部笔记</span><i>{{ live.length }}</i></button>
        <FolderTree :folders="folders" :counts="counts" :active="!hits && view.type === 'folder' ? view.name : ''" :before="settle" @select="selectFolder" @renamed="renamed" @changed="foldersChanged" @create="createIn" @drop="moveNote" />
        <template v-if="tags.length">
          <h4 class="with-add">{{ sideTags.length < tags.length ? '常用标签' : '标签' }}<button class="icon" title="标签星海" @click="sky = true"><Sparkles /></button></h4>
          <button v-for="[name, count] in sideTags" :key="name" class="item" :class="{ on: isActive('tag', name) }" @click="go('tag', name)">
            <Hash /><span>{{ name }}</span><i>{{ count }}</i>
          </button>
          <button v-if="sideTags.length < tags.length" class="item" @click="sky = true"><Sparkles /><span>全部标签</span><i>{{ tags.length }}</i></button>
        </template>
        <h4>其他</h4>
        <button class="item" :class="{ on: view.type === 'template' && !hits }" title="新建笔记时可以选用的模板，可以自己添加和修改" @click="openTemplates"><LayoutTemplate /><span>模板</span><i v-if="templates.length">{{ templates.length }}</i></button>
        <button class="item" :class="{ on: isActive('trash') }" @click="go('trash')"><Trash2 /><span>回收站</span><i v-if="trashCount">{{ trashCount }}</i></button>
      </div>
      <div class="foot">
        <button class="item" :title="sync?.error || '同步到云盘，或从云盘恢复'" @click="syncMenu">
          <LoaderCircle v-if="sync?.running" class="spin" /><CloudAlert v-else-if="sync?.error" class="bad" /><Cloud v-else-if="remotes.length" /><CloudOff v-else />
          <span>{{ syncText }}</span>
        </button>
        <button class="icon" title="设置" @click="settings = true"><Settings /></button>
      </div>
    </nav>

    <section class="list">
      <header class="drag">
        <h2>{{ title }}</h2>
        <button v-if="view.type === 'trash' && !hits && trashCount" class="link" @click="emptyTrash">清空</button>
        <div v-if="view.type !== 'trash' || hits" class="new glass group">
          <button class="icon" :title="view.type === 'template' ? '新建模板 (Ctrl+N)' : '新建笔记 (Ctrl+N)'" @click="create()"><SquarePen /></button>
          <button class="icon slim" title="从模板新建" @click="newMenu"><ChevronDown /></button>
        </div>
      </header>
      <label class="search"><Search /><input ref="searchBox" v-model="query" placeholder="搜索" spellcheck="false" /><button v-if="query" title="清除" @click="query = ''"><X /></button></label>
      <div class="scroll">
        <button v-for="n in shown" :key="n.id" class="note" :class="{ on: n.id === current }" :draggable="!n.trashed && !n.template" @dragstart="drag($event, n)" @contextmenu.prevent="noteMenu($event, n)" @click="open(n.id)">
          <component :is="n.file ? Paperclip : n.template ? LayoutTemplate : FileText" class="kind" />
          <span class="lines">
            <b><span @pointerover="fullTitle($event, n.title)">{{ n.title || '未命名' }}</span><Pin v-if="n.pinned" /><i v-if="n.conflict" title="冲突副本：两台设备都改过这篇笔记"><TriangleAlert class="bad" /></i><Trash2 v-if="n.trashed && hits" /></b>
            <time>{{ stamp(n.createdAt) }}</time>
          </span>
        </button>
        <p v-if="!shown.length" class="empty">{{ hits ? '没有找到匹配的笔记' : view.type === 'trash' ? '回收站是空的' : view.type === 'template' ? '还没有模板，点右上角新建一个' : view.type === 'folder' ? '这个文件夹里还没有笔记' : '还没有笔记' }}</p>
      </div>
      <p v-if="view.type === 'template' && !hits" class="tip">模板里可以写变量，新建笔记时自动换成实际内容：<code v-text="'{{date}}'" /> 日期、<code v-text="'{{time}}'" /> 时间、<code v-text="'{{title}}'" /> 标题、<code v-text="'{{monday}}'" /> 本周一、<code v-text="'{{friday}}'" /> 本周五</p>
    </section>

    <NoteEditor v-if="current" ref="editor" :id="current" :folders="folders" :notes="live" :is-template="templates.some((n) => n.id === current)" @changed="reload" @follow="follow" @search="(t) => { query = t; slim = false }" />
    <section v-else-if="view.type === 'trash' && !hits" class="blank drag"><Trash2 /><p>{{ trashCount ? '选择一篇笔记，可以恢复或永久删除' : '回收站是空的' }}</p></section>
    <section v-else class="blank drag"><SquarePen /><p>选择一篇笔记，或新建一篇</p></section>

    <PopMenu v-if="popup" :key="`${popup.x},${popup.y}`" v-bind="popup" @close="popup = undefined" />
    <PickFolder v-if="placing" :title="`把“${placing.title}”放到哪里？`" :folders="folders" :current="placing.notebook" @close="placing = undefined" @pick="(p) => moveNote(placing!.id, p)" />
    <TagSky v-if="sky" :tags="tags" :notes="live.map((n) => n.tags)" :active="view.type === 'tag' ? view.name : ''" @close="sky = false" @pick="pickTag" />
    <RestoreSheet v-if="restoring" :remotes="remotes" @close="restoring = false" />
    <SettingsSheet v-if="settings" :sync="sync" @close="closeSettings" @moved="moved" @guide="closeSettings().then(() => startGuide(true))" @welcome="openWelcome" />
    <Guide v-if="guide" :steps="guide" @done="endGuide" />
  </div>
</template>
