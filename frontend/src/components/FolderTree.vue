<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import * as api from '../../wailsjs/go/main/App'
import { ChevronRight, Ellipsis, Folder, FolderInput, FolderOpen, FolderPlus, Pencil, SquarePen, Trash2 } from '@lucide/vue'
import PickFolder from './PickFolder.vue'
import PopMenu, { type MenuItem } from './PopMenu.vue'
import { attempt, confirm, toast } from '../ui'
import { getPref, setPref } from '../prefs'

const props = defineProps<{ folders: string[]; counts: Map<string, number>; active: string; before: () => Promise<boolean> }>()
const emit = defineEmits<{ select: [path: string]; renamed: [from: string, to: string]; changed: []; create: [path: string]; drop: [note: string, path: string] }>()

const parent = (p: string) => p.slice(0, Math.max(0, p.lastIndexOf('/')))
const base = (p: string) => p.slice(p.lastIndexOf('/') + 1)
const join = (dir: string, name: string) => (dir ? `${dir}/${name}` : name)

const closed = ref(new Set<string>(JSON.parse(getPref('closedFolders') || '[]')))
function fold(p: string, shut = !closed.value.has(p)) {
  const s = new Set(closed.value)
  if (shut) s.add(p); else s.delete(p)
  closed.value = s
  setPref('closedFolders', JSON.stringify([...s]))
}
const parents = computed(() => new Set(props.folders.map(parent)))
const rows = computed(() => {
  const kids = new Map<string, string[]>()
  for (const f of props.folders) kids.set(parent(f), [...(kids.get(parent(f)) ?? []), f])
  const out: { path: string; depth: number; edit?: 'new' | 'rename' }[] = []
  const add = (dir: string, depth: number) => {
    if (editing.value?.mode === 'new' && editing.value.path === dir) out.push({ path: join(dir, '\0'), depth, edit: 'new' })
    for (const f of (kids.get(dir) ?? []).sort((a, b) => base(a).localeCompare(base(b), 'zh-CN', { numeric: true }))) {
      out.push({ path: f, depth, edit: editing.value?.mode === 'rename' && editing.value.path === f ? 'rename' : undefined })
      if (!closed.value.has(f)) add(f, depth + 1)
    }
  }
  add('', 0)
  return out
})
watch(() => props.active, (p) => { for (let d = parent(p); d; d = parent(d)) if (closed.value.has(d)) fold(d, false) }) // 选中的文件夹总是可见

// ---- 新建和改名：直接在列表里输入名字 ----
const editing = ref<{ mode: 'new' | 'rename'; path: string }>()
const name = ref('')
let busy = false
async function edit(mode: 'new' | 'rename', path = '') {
  if (mode === 'new' && path) fold(path, false)
  name.value = mode === 'rename' ? base(path) : ''
  editing.value = { mode, path }
  await nextTick()
  const box = document.querySelector<HTMLInputElement>('.folder-name')
  box?.focus()
  box?.select()
}
async function commit(e: Event) {
  const now = editing.value, text = name.value.trim()
  if (!now || busy) return
  if (!text || (now.mode === 'rename' && text === base(now.path))) { editing.value = undefined; return }
  if (/[/\\]/.test(text)) { toast('名称里不能有 / 或 \\', true); return }
  busy = true
  try {
    if (now.mode === 'new') {
      const made = await attempt(api.CreateFolder(join(now.path, text)))
      if (made) { editing.value = undefined; emit('changed'); emit('select', made) }
    } else if (await move(now.path, join(parent(now.path), text))) editing.value = undefined
  } finally {
    busy = false
    if (editing.value && e.type === 'blur') editing.value = undefined
  }
}
async function move(from: string, to: string) {
  if (!(await props.before())) return false
  const made = await attempt(api.MoveFolder(from, to))
  if (made === undefined) return false
  for (const c of [...closed.value]) if (c === from || c.startsWith(from + '/')) { fold(c, false); fold(made + c.slice(from.length), true) }
  emit('renamed', from, made)
  return true
}
async function remove(p: string) {
  const n = props.counts.get(p) ?? 0
  if (!(await confirm(`删除文件夹“${base(p)}”？`, n ? `里面的 ${n} 篇笔记和附件会移到回收站，30 天内可以恢复。` : '这个文件夹里没有笔记。如果有附件，会移到回收站。', '删除'))) return
  if (!(await props.before())) return
  if ((await attempt(api.DeleteFolder(p).then(() => true))) && n) toast('笔记已移到回收站')
  emit('changed')
}

// ---- 菜单 ----
const menu = ref<{ items: MenuItem[]; x: number; y: number; path: string }>()
const moving = ref('')
function open(e: MouseEvent, path: string) {
  menu.value = {
    x: e.clientX, y: e.clientY, path, items: [
      { label: '在这里新建笔记', icon: SquarePen, run: () => emit('create', path) },
      { label: '新建子文件夹', icon: FolderPlus, run: () => edit('new', path) },
      { sep: true },
      { label: '重命名', icon: Pencil, run: () => edit('rename', path) },
      { label: '移动到…', icon: FolderInput, run: () => { moving.value = path } },
      { label: '在文件管理器中打开', icon: FolderOpen, run: () => attempt(api.RevealFolder(path)) },
      { sep: true },
      { label: '删除', icon: Trash2, run: () => remove(path) },
    ],
  }
}
async function moveInto(dir: string) {
  const from = moving.value
  moving.value = ''
  if (dir !== parent(from)) await move(from, join(dir, base(from)))
}

// ---- 把笔记拖进文件夹 ----
const over = ref('')
function dragover(e: DragEvent, p: string) {
  if (!e.dataTransfer?.types.includes('text/x-note')) return
  e.preventDefault()
  over.value = p
}
function dropped(e: DragEvent, p: string) {
  over.value = ''
  const id = e.dataTransfer?.getData('text/x-note')
  if (id) { e.preventDefault(); emit('drop', id, p) }
}
</script>

<template>
  <h4 class="with-add">文件夹<button class="icon" title="新建文件夹" @click="edit('new')"><FolderPlus /></button></h4>
  <template v-for="r in rows" :key="r.path">
    <div v-if="r.edit" class="item editing" :style="{ paddingLeft: 8 + r.depth * 14 + 'px' }">
      <Folder /><input v-model="name" class="folder-name" placeholder="文件夹名称" spellcheck="false" maxlength="80" @keydown.enter.prevent="!$event.isComposing && commit($event)" @keydown.esc.stop="editing = undefined" @blur="commit" />
    </div>
    <div v-else class="item folder" role="button" tabindex="0" :class="{ on: active === r.path, over: over === r.path }" :style="{ paddingLeft: 8 + r.depth * 14 + 'px' }"
      @click="emit('select', r.path)" @keydown.enter="emit('select', r.path)" @keydown.f2="edit('rename', r.path)" @contextmenu.prevent="open($event, r.path)"
      @dragover="dragover($event, r.path)" @dragleave="over = ''" @drop="dropped($event, r.path)">
      <component :is="active === r.path ? FolderOpen : Folder" /><span>{{ base(r.path) }}</span>
      <i>{{ counts.get(r.path) ?? 0 }}</i>
      <button class="more" title="更多操作" @click.stop="open($event, r.path)"><Ellipsis /></button>
      <button v-if="parents.has(r.path)" class="fold" :class="{ open: !closed.has(r.path) }" :title="closed.has(r.path) ? '展开' : '收起'" @click.stop="fold(r.path)"><ChevronRight /></button>
    </div>
  </template>
  <button v-if="!rows.length" class="item hint" @click="edit('new')"><FolderPlus /><span>新建文件夹</span></button>
  <PopMenu v-if="menu" :key="menu.path + menu.y" :items="menu.items" :x="menu.x" :y="menu.y" @close="menu = undefined" />
  <PickFolder v-if="moving" :title="`把“${base(moving)}”移动到哪里？`" :folders="folders.filter((f) => f !== moving && !f.startsWith(moving + '/'))" :current="parent(moving)" @close="moving = ''" @pick="moveInto" />
</template>
