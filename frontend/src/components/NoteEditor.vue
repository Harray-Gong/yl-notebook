<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, shallowRef, watch } from 'vue'
import * as api from '../../wailsjs/go/main/App'
import type { main } from '../../wailsjs/go/models'
import { EditorState, RangeSetBuilder } from '@codemirror/state'
import { Decoration, EditorView, ViewPlugin, drawSelection, keymap, placeholder, type DecorationSet, type ViewUpdate } from '@codemirror/view'
import { autocompletion, completionKeymap, startCompletion, type CompletionContext } from '@codemirror/autocomplete'
import { defaultKeymap, history, historyKeymap, indentWithTab } from '@codemirror/commands'
import { HighlightStyle, syntaxHighlighting, syntaxTree } from '@codemirror/language'
import { markdown, markdownLanguage } from '@codemirror/lang-markdown'
import { tags as t } from '@lezer/highlight'
import { ArrowRightLeft, Bold, ChevronDown, ClipboardPaste, ClipboardType, Code, CodeXml, Columns2, Copy, Eraser, ExternalLink, Eye, Folder, FolderOpen, NotebookPen, Heading1, Heading2, Heading3, Heading4, Heading5, Heading6, Highlighter, History, Italic, LayoutTemplate, Link, List, ListOrdered, ListPlus, ListTodo, MessageSquareQuote, Minus, Paintbrush, Paperclip, Pencil, Percent, Pilcrow, Pin, PinOff, Quote, RotateCcw, Scissors, Search, Sigma, SquareDashed, SquareSigma, Strikethrough, Table, Text, Trash2, X } from '@lucide/vue'
import HistorySheet from './HistorySheet.vue'
import PickFolder from './PickFolder.vue'
import PickNote from './PickNote.vue'
import PopMenu, { type MenuItem } from './PopMenu.vue'
import * as fmt from '../format'
import { fromHtml, convert } from '../paste'
import { ClipboardGetText } from '../../wailsjs/runtime/runtime'
import { hydrate, render } from '../markdown'
import { mathTools } from '../mathbar'
import { attempt, confirm, message, toast } from '../ui'
import { getPref, setPref } from '../prefs'

const props = defineProps<{ id: string; folders: string[]; notes: main.Summary[]; isTemplate?: boolean }>()
const emit = defineEmits<{ changed: []; follow: [id: string]; search: [text: string] }>()

const note = shallowRef<main.Detail>()
const form = reactive({ title: '', notebook: '', tags: [] as string[], pinned: false })
const body = ref(''), newTag = ref('')
const mode = ref(getPref('editorMode') || 'edit')
const state = ref<'saved' | 'dirty' | 'failed'>('saved')
const showHistory = ref(false)
const host = ref<HTMLElement>(), preview = ref<HTMLElement>(), titleBox = ref<HTMLInputElement>()
let view: EditorView | undefined
let loading = false
let timer = 0
let chain: Promise<boolean> = Promise.resolve(true)

const readonly = computed(() => !!note.value?.trashed)
const effectiveMode = computed(() => (readonly.value ? 'preview' : mode.value))
const html = computed(() => (effectiveMode.value === 'edit' ? '' : render(body.value)))

const highlight = HighlightStyle.define([
  { tag: t.heading1, class: 'cm-h1' }, { tag: t.heading2, class: 'cm-h2' }, { tag: t.heading, class: 'cm-h3' },
  { tag: t.strong, fontWeight: '700' }, { tag: t.emphasis, fontStyle: 'italic' }, { tag: t.strikethrough, textDecoration: 'line-through' },
  { tag: t.monospace, class: 'cm-mono' }, { tag: [t.link, t.url], class: 'cm-url' }, { tag: [t.processingInstruction, t.quote], class: 'cm-dim' },
])

function fresh_state(doc: string) {
  return EditorState.create({
    doc,
    extensions: [
      history(), drawSelection(), EditorView.lineWrapping, placeholder('开始输入，支持 Markdown'),
      mathTools(() => mode.value === 'edit'), // 分栏时右边已经有预览
      keymap.of([
        { key: 'Mod-b', run: () => mark('strong') }, { key: 'Mod-i', run: () => mark('em') },
        { key: 'Mod-Shift-h', run: () => mark('highlight', lastColor.value) }, { key: 'Mod-k', run: () => externalLink() },
        ...completionKeymap, indentWithTab, ...defaultKeymap, ...historyKeymap,
      ]),
      markdown({ base: markdownLanguage }), syntaxHighlighting(highlight), marks,
      autocompletion({ override: [linkNames], icons: false }),
      EditorView.contentAttributes.of({ spellcheck: 'false', 'aria-label': '正文' }),
      EditorView.updateListener.of((u) => { 
        if (u.docChanged) { body.value = u.state.doc.toString(); touched() }
        if (u.docChanged || u.selectionSet) { const m = u.state.selection.main; sel.value = { from: m.from, to: m.to } }
      }),
      EditorView.domEventHandlers({
        paste: (e) => takeFiles(e, e.clipboardData) || takeRich(e), drop: (e) => takeFiles(e, e.dataTransfer),
        contextmenu: openContext,
      }),
    ],
  })
}

function show(n: main.Detail) {
  loading = true
  note.value = n
  Object.assign(form, { title: n.title, notebook: n.notebook, tags: [...n.tags], pinned: n.pinned })
  body.value = n.body
  view?.setState(fresh_state(n.body))
  sel.value = { from: 0, to: 0 }
  state.value = 'saved'
  nextTick(() => { loading = false })
}
async function load() {
  const n = await attempt(api.GetNote(props.id))
  if (n && n.id === props.id) show(n)
}

function touched() {
  if (loading || readonly.value) return
  state.value = 'dirty'
  clearTimeout(timer)
  timer = window.setTimeout(flush, 700)
}
watch(form, touched, { deep: true, flush: 'sync' })
watch(() => props.id, load)
watch(mode, (m) => setPref('editorMode', m))
watch([html, preview, () => props.id], async () => { await nextTick(); if (preview.value) hydrate(preview.value, props.id) })

/** 立即保存。保存请求依次执行，返回是否成功。 */
function flush(): Promise<boolean> {
  if (titleBox.value && !loading && !readonly.value && note.value) form.title = titleBox.value.value // 标题平时在失去焦点时才提交，避免边输入边改文件名
  clearTimeout(timer)
  chain = chain.then(async () => {
    const n = note.value
    if (!n || state.value === 'saved') return true
    const sent = { ...form, tags: [...form.tags], body: body.value }
    state.value = 'saved'
    try {
      const r = await api.SaveNote(n.id, n.rev, sent)
      if (r.conflict && r.note.body !== sent.body) show(r.note)
      else {
        // 文件名和标签可能被规范化（非法字符、重名），显示实际结果
        loading = true
        if (form.title === sent.title) form.title = r.note.title
        if (form.notebook === sent.notebook) form.notebook = r.note.notebook
        if (form.tags.join() === sent.tags.join()) form.tags = [...r.note.tags]
        loading = false
        note.value = r.note
      }
      if (r.conflict) toast('这篇笔记刚在别处改过，两份内容都已保留')
      emit('changed')
      return true
    } catch (e) {
      state.value = 'failed'
      toast('保存失败：' + message(e), true)
      return false
    }
  })
  return chain
}
/** 同步带来新内容后刷新；有未保存的编辑时不动，由保存时的冲突处理兜底。 */
async function refresh() {
  if (state.value !== 'saved' || !note.value) return
  const n = await api.GetNote(props.id).catch(() => undefined)
  if (n && state.value === 'saved' && n.id === note.value?.id && n.rev !== note.value.rev) show(n)
}
async function focusNew(id: string) {
  if (mode.value === 'preview') mode.value = 'edit'
  for (let i = 0; i < 50 && note.value?.id !== id; i++) await new Promise((ok) => setTimeout(ok, 20))
  await nextTick()
  titleBox.value?.focus()
  titleBox.value?.select()
}
defineExpose({ flush, refresh, focusNew })

// ---- 编辑辅助 ----
const sel = shallowRef<fmt.Sel>({ from: 0, to: 0 })
const lastColor = ref(getPref('highlight') || 'default')
const now = computed(() => (effectiveMode.value === 'preview' ? fmt.active('', { from: 0, to: 0 }) : fmt.active(body.value, { from: Math.min(sel.value.from, body.value.length), to: Math.min(sel.value.to, body.value.length) })))

// 编辑区里的 ==高亮== 和 %%注释%% 直接显示效果
const marks = ViewPlugin.fromClass(class {
  decorations: DecorationSet
  constructor(v: EditorView) { this.decorations = this.build(v) }
  update(u: ViewUpdate) { if (u.docChanged || u.viewportChanged || syntaxTree(u.state) !== syntaxTree(u.startState)) this.decorations = this.build(u.view) }
  build(v: EditorView) {
    const out = new RangeSetBuilder<Decoration>()
    for (const { from, to } of v.visibleRanges) {
      for (let at = from; at <= to;) {
        const line = v.state.doc.lineAt(at)
        at = line.to + 1
        if (!/==|%%/.test(line.text) || /Code/.test(syntaxTree(v.state).resolveInner(line.from, 1).name)) continue
        for (const r of fmt.ranges(line.text)) {
          if (r.type === 'highlight') out.add(line.from + r.from, line.from + r.to, Decoration.mark({ class: `hl ${r.color ?? ''}` }))
          else if (r.type === 'comment') out.add(line.from + r.from, line.from + r.to, Decoration.mark({ class: 'cm-dim' }))
        }
      }
    }
    return out.finish()
  }
}, { decorations: (p) => p.decorations })

/** 输入 [[ 后按标题补全笔记。 */
function linkNames(c: CompletionContext) {
  const m = c.matchBefore(/\[\[[^[\]|#\n]*/)
  if (!m) return null
  const closed = c.state.sliceDoc(c.pos, c.pos + 2) === ']]'
  return {
    from: m.from + 2, validFor: /^[^[\]|#\n]*$/,
    options: props.notes.filter((n) => n.id !== props.id).map((n) => ({
      label: n.title, detail: n.notebook,
      apply: (v: EditorView, _: unknown, from: number, to: number) => {
        const text = linkTo(n)
        v.dispatch({ changes: { from, to, insert: text + (closed ? '' : ']]') }, selection: { anchor: from + text.length + 2 } })
      },
    })),
  }
}
/** 双链里的写法：标题唯一时只写标题，否则带上文件夹。 */
const linkTo = (n: main.Summary) => (n.notebook && props.notes.some((o) => o.id !== n.id && o.title === n.title) ? `${n.notebook}/${n.title}` : n.title)

function apply(f: (doc: string, s: fmt.Sel) => fmt.Result) {
  if (!view || readonly.value) return true
  const m = view.state.selection.main
  const r = f(view.state.doc.toString(), { from: m.from, to: m.to })
  view.dispatch({ changes: r.changes, selection: { anchor: r.sel.from, head: r.sel.to }, scrollIntoView: true, userEvent: 'input.format' })
  view.focus()
  return true
}
const mark = (type: fmt.Mark, color?: string) => apply((d, s) => fmt.toggle(d, s, type, color))
const block = (kind: fmt.Block) => apply((d, s) => fmt.setBlock(d, s, kind))
const picked = () => (view ? view.state.sliceDoc(sel.value.from, sel.value.to) : '')
function highlightWith(color: string) {
  lastColor.value = color
  setPref('highlight', color)
  mark('highlight', color)
}
function insert(text: string) {
  if (!view) return
  view.dispatch(view.state.replaceSelection(text), { scrollIntoView: true, userEvent: 'input.paste' })
  view.focus()
}
/** 用 text 替换选区；‹› 之间的部分在插入后保持选中。 */
function template(text: string) {
  return apply((_, s) => {
    const a = text.indexOf('‹'), b = text.indexOf('›') - 1
    return { changes: [{ ...s, insert: text.replace(/[‹›]/g, '') }], sel: { from: s.from + a, to: s.from + b } }
  })
}
const safe = (t: string) => t.replace(/[‹›]/g, '')
function noteLink() {
  template(`[[‹${safe(picked())}›]]`)
  if (view) startCompletion(view)
}
function externalLink() {
  const t = safe(picked())
  return /^https?:\/\/\S+$/.test(t) ? template(`[‹文字›](${t})`) : t ? template(`[${t}](‹https://›)`) : template('[‹文字›](https://)')
}
const insertBlock = (text: string) => apply((d, s) => fmt.insertBlock(d, s, text))
// ---- 菜单 ----
const headings = [Heading1, Heading2, Heading3, Heading4, Heading5, Heading6]
const blockName = computed(() => ({ text: '正文', ul: '无序列表', ol: '有序列表', task: '任务列表' } as Record<string, string>)[now.value.block] ?? `${now.value.block[1]} 级标题`)
const colorItems = (): MenuItem[] => [
  { label: '默认', icon: Highlighter, checked: now.value.color === 'default', run: () => highlightWith('default') },
  ...fmt.colors.map((c) => ({ label: c.name, color: `var(--${c.id})`, checked: now.value.color === c.id, run: () => highlightWith(c.id) })),
]
const formatItems = (): MenuItem[] => {
  const on = (m: fmt.Mark) => now.value.marks.has(m)
  return [
    { label: '加粗', icon: Bold, key: 'Ctrl+B', checked: on('strong'), run: () => mark('strong') },
    { label: '倾斜', icon: Italic, key: 'Ctrl+I', checked: on('em'), run: () => mark('em') },
    { label: '删除线', icon: Strikethrough, checked: on('strike'), run: () => mark('strike') },
    { label: '高亮', icon: Highlighter, children: colorItems() },
    { sep: true },
    { label: '代码', icon: Code, checked: on('code'), run: () => mark('code') },
    { label: '数学', icon: Sigma, checked: on('math'), run: () => mark('math') },
    { label: '注释', icon: Percent, checked: on('comment'), run: () => mark('comment') },
    { sep: true },
    { label: '清除格式', icon: Eraser, run: () => apply(fmt.clear) },
  ]
}
const blockItems = (): MenuItem[] => {
  const item = (label: string, icon: MenuItem['icon'], kind: fmt.Block): MenuItem => ({ label, icon, checked: kind === 'quote' ? now.value.quote : now.value.block === kind, run: () => block(kind) })
  return [
    item('无序列表', List, 'ul'), item('有序列表', ListOrdered, 'ol'), item('任务列表', ListTodo, 'task'), { sep: true },
    ...headings.map((h, i) => item(`${i + 1} 级标题`, h, `h${i + 1}` as fmt.Block)), item('正文', Text, 'text'), { sep: true },
    item('引用', Quote, 'quote'),
  ]
}
const insertItems = (): MenuItem[] => [
  { label: '脚注', icon: NotebookPen, run: () => apply(fmt.footnote) },
  { label: '表格', icon: Table, run: () => insertBlock('| ‹列 1› | 列 2 | 列 3 |\n| --- | --- | --- |\n|  |  |  |\n|  |  |  |') },
  { label: '标注', icon: MessageSquareQuote, run: () => insertBlock(`> [!note] ‹标题›\n${fmt.quoteLines(safe(picked()) || '内容')}`) },
  { label: '分隔线', icon: Minus, run: () => insertBlock('---‹›') },
  { sep: true },
  { label: '代码块', icon: CodeXml, run: () => insertBlock('```\n‹' + safe(picked()) + '›\n```') },
  { label: '数学块', icon: SquareSigma, run: () => insertBlock('$$\n‹' + safe(picked()) + '›\n$$') },
]
const popup = shallowRef<{ items: MenuItem[]; x: number; y: number }>()
function drop(e: MouseEvent, items: MenuItem[]) {
  const r = (e.currentTarget as HTMLElement).getBoundingClientRect()
  popup.value = { items, x: r.left, y: r.bottom + 5 }
}
function openContext(e: MouseEvent, v: EditorView) {
  e.preventDefault()
  const at = v.posAtCoords({ x: e.clientX, y: e.clientY }), m = v.state.selection.main
  if (at !== null && (m.empty || at < m.from || at > m.to)) v.dispatch({ selection: { anchor: at } })
  v.focus()
  const text = picked(), none = !text, line = text.replace(/\s+/g, ' ').trim()
  popup.value = {
    x: e.clientX, y: e.clientY, items: [
      { label: '新增链接', icon: Link, run: noteLink },
      { label: '新增外部链接', icon: ExternalLink, key: 'Ctrl+K', run: externalLink },
      { sep: true },
      { label: '全选', icon: SquareDashed, key: 'Ctrl+A', run: () => { v.dispatch({ selection: { anchor: 0, head: v.state.doc.length } }); v.focus() } },
      ...(line ? [
        { label: `查找“${line.length > 18 ? line.slice(0, 18) + '…' : line}”`, icon: Search, run: () => emit('search', line) },
        { label: '将所选内容移动到其他笔记…', icon: ArrowRightLeft, run: () => { moving.value = true } },
      ] : []),
      { label: '文本格式', icon: Paintbrush, children: formatItems() },
      { label: '段落设置', icon: Pilcrow, children: blockItems() },
      { label: '插入', icon: ListPlus, children: insertItems() },
      { sep: true },
      { label: '剪切', icon: Scissors, key: 'Ctrl+X', disabled: none, run: () => copy(true) },
      { label: '复制', icon: Copy, key: 'Ctrl+C', disabled: none, run: () => copy(false) },
      { label: '粘贴', icon: ClipboardPaste, key: 'Ctrl+V', run: paste },
      { label: '以纯文本形式粘贴', icon: ClipboardType, run: async () => insert(((await attempt(ClipboardGetText())) ?? '').replace(/\r\n/g, '\n')) },
    ],
  }
}
async function copy(cut: boolean) {
  const text = picked()
  try { await navigator.clipboard.writeText(text) } catch (e) { toast('复制失败：' + message(e), true); return }
  if (cut) insert('')
}
async function paste() {
  try {
    for (const item of await navigator.clipboard.read()) {
      const image = item.types.find((t) => t.startsWith('image/'))
      if (image && !item.types.includes('text/plain')) { await addFiles([new File([await item.getType(image)], `图片.${image.slice(6).replace('jpeg', 'jpg')}`, { type: image })]); return }
      const rich = item.types.includes('text/html') ? convert(await (await item.getType('text/html')).text()) : ''
      if (rich) { insert(rich); return }
    }
  } catch { /* 读不到富文本时按纯文本处理 */ }
  insert(((await attempt(ClipboardGetText())) ?? '').replace(/\r\n/g, '\n'))
}
function takeRich(e: ClipboardEvent) {
  const text = fromHtml(e.clipboardData)
  if (!text) return false
  e.preventDefault()
  insert(text)
  return true
}

// ---- 移动所选内容 ----
const moving = ref(false), placing = ref(false)
function place(path: string) {
  placing.value = false
  form.notebook = path
  flush()
}
async function moveTo(target?: main.Summary, title = '') {
  moving.value = false
  const text = picked(), from = props.id
  if (!text.trim() || !(await flush())) return
  // 先写进目标，再从原文删除，中途失败也不会丢内容
  const made = target
    ? await attempt(api.GetNote(target.id).then((n) => api.SaveNote(n.id, n.rev, { title: n.title, notebook: n.notebook, tags: n.tags, pinned: n.pinned, body: (n.body.trimEnd() ? n.body.trimEnd() + '\n\n' : '') + text.trim() + '\n' })).then((r) => r.note))
    : await attempt(api.CreateNote({ title, notebook: note.value?.notebook ?? '', tags: [], pinned: false, body: text.trim() + '\n' }))
  if (!made) return
  if (props.id === from && picked() === text) insert(`[[${linkTo(made)}]]`)
  toast(`已移动到“${made.title}”`)
  emit('changed')
}

// ---- 分栏 ----
const ratio = ref(Number(getPref('split')) || 50)
const panes = ref<HTMLElement>()
function resize(e: PointerEvent) {
  const bar = e.currentTarget as HTMLElement
  bar.setPointerCapture(e.pointerId)
  bar.onpointermove = (m) => {
    const r = panes.value!.getBoundingClientRect()
    ratio.value = Math.min(75, Math.max(25, ((m.clientX - r.left) / r.width) * 100))
  }
  bar.onpointerup = () => { bar.onpointermove = null; setPref('split', String(ratio.value)) }
}
function resetSplit() { ratio.value = 50; setPref('split', '50') }

let leader = '', release = 0
/** 两边按内容对齐滚动：正在滚动的一边带动另一边。 */
function syncScroll(side: 'source' | 'preview') {
  if (effectiveMode.value !== 'split' || !view || !preview.value || (leader && leader !== side)) return
  leader = side
  clearTimeout(release)
  release = window.setTimeout(() => { leader = '' }, 120)
  const src = view.scrollDOM, out = preview.value, top = out.getBoundingClientRect().top - out.scrollTop
  const points: [number, number][] = [[0, 0]]
  for (const el of out.querySelectorAll<HTMLElement>('[data-line]')) {
    const n = Number(el.dataset.line) + 1
    if (n > view.state.doc.lines) break
    const a = view.lineBlockAt(view.state.doc.line(n).from).top, b = el.getBoundingClientRect().top - top - 20
    const p = points[points.length - 1]
    if (a > p[0] && b > p[1]) points.push([a, b])
  }
  points.push([Math.max(src.scrollHeight - src.clientHeight, points[points.length - 1][0] + 1), Math.max(out.scrollHeight - out.clientHeight, points[points.length - 1][1] + 1)])
  const [x, y] = side === 'source' ? [0, 1] : [1, 0]
  const at = side === 'source' ? src.scrollTop : out.scrollTop
  const i = Math.max(1, points.findIndex((p) => p[x] >= at)), p = points[i - 1], q = points[i]
  const to = p[y] + ((q[y] - p[y]) * (at - p[x])) / (q[x] - p[x])
  if (side === 'source') out.scrollTop = to
  else src.scrollTop = to
}

const modes = [
  { id: 'edit', icon: Pencil, name: '编辑', tip: '编辑：只显示编辑区' },
  { id: 'split', icon: Columns2, name: '分栏', tip: '分栏：左边编辑，右边实时预览' },
  { id: 'preview', icon: Eye, name: '预览', tip: '预览：只看排版后的效果' },
]

async function pickFiles() {
  const list = await attempt(api.PickAttachments(props.id))
  if (list?.length) insert(list.join('\n') + '\n')
}
function takeFiles(e: Event, data: DataTransfer | null) {
  const files = [...(data?.files ?? [])]
  if (!files.length) return false
  e.preventDefault()
  addFiles(files)
  return true
}
async function addFiles(files: File[]) {
  for (const f of files) {
    if (f.size > 50 << 20) { toast(`${f.name} 超过 50 MB`, true); continue }
    const url = await new Promise<string>((ok, no) => {
      const r = new FileReader()
      r.onload = () => ok(r.result as string)
      r.onerror = () => no(r.error)
      r.readAsDataURL(f)
    }).catch(() => '')
    const a = await attempt(api.AddAttachment(props.id, f.name || '图片.png', url.slice(url.indexOf(',') + 1)))
    if (a) insert(a + '\n')
  }
}
function clickPreview(e: MouseEvent) {
  const a = (e.target as HTMLElement).closest('a')
  if (!a) return
  e.preventDefault()
  const link = a.dataset.link, hash = a.getAttribute('href')
  if (hash?.startsWith('#')) { document.getElementById(decodeURIComponent(hash.slice(1)))?.scrollIntoView({ block: 'center', behavior: 'smooth' }); return }
  if (link !== undefined) attempt(api.FollowLink(props.id, link)).then((id) => id && emit('follow', id))
  else api.OpenLink(a.getAttribute('href') ?? '')
}

function addTag() {
  const v = newTag.value.trim().replace(/^#/, '')
  if (v && !form.tags.includes(v)) form.tags.push(v)
  newTag.value = ''
}
async function act(p: Promise<unknown>) {
  await attempt(p)
  emit('changed')
  await load()
}
async function trash() {
  if (await flush()) {
    await attempt(api.TrashNote(props.id))
    toast('已移到回收站（.trash 文件夹），30 天后自动删除')
    await load()
    emit('changed')
  }
}
async function purge() {
  if (await confirm('永久删除？', '会从这台电脑的回收站里删除，无法恢复。', '删除')) {
    await attempt(api.PurgeNote(props.id))
    emit('changed')
  }
}
async function openHistory() { if (await flush()) showHistory.value = true }
function reverted(n: main.Detail) {
  showHistory.value = false
  show(n)
  emit('changed')
}

onMounted(() => {
  view = new EditorView({ parent: host.value!, state: fresh_state('') })
  view.scrollDOM.addEventListener('scroll', () => syncScroll('source'), { passive: true })
  load()
})
onBeforeUnmount(() => { flush(); view?.destroy(); view = undefined })
</script>

<template>
  <section class="editor">
    <div class="page">
    <header class="bar drag">
      <template v-if="readonly">
        <p class="crumb"><span class="where"><template v-if="note?.notebook">{{ note.notebook }}<i>/</i></template><b>{{ note?.title }}</b></span></p>
        <button class="btn" @click="act(api.RestoreNote(id))"><RotateCcw />恢复</button>
        <button class="btn danger" @click="purge"><Trash2 />永久删除</button>
      </template>
      <template v-else>
        <div class="glass group acts">
        <button class="icon" :title="form.pinned ? '取消置顶' : '置顶：固定在列表最前面'" @click="form.pinned = !form.pinned"><PinOff v-if="form.pinned" /><Pin v-else /></button>
        <button class="icon" title="在文件夹中显示" @click="attempt(api.RevealNote(id))"><FolderOpen /></button>
        <button class="icon" title="历史版本" @click="openHistory"><History /></button>
        <button class="icon" title="移到回收站" @click="trash"><Trash2 /></button>
        </div>
        <div class="segment glass modes"><button v-for="m in modes" :key="m.id" :title="m.tip" :class="{ on: mode === m.id }" @click="mode = m.id"><component :is="m.icon" /><span>{{ m.name }}</span></button></div>
    <div v-if="effectiveMode !== 'preview'" class="tools" role="toolbar" aria-label="格式" @mousedown.prevent>
      <div class="glass group">
      <button class="pick" title="段落样式" @click="drop($event, blockItems())">{{ blockName }}<ChevronDown /></button>
      </div>
      <div class="glass group">
      <button class="icon" title="加粗 (Ctrl+B)" :class="{ on: now.marks.has('strong') }" @click="mark('strong')"><Bold /></button>
      <button class="icon" title="倾斜 (Ctrl+I)" :class="{ on: now.marks.has('em') }" @click="mark('em')"><Italic /></button>
      <button class="icon" title="删除线" :class="{ on: now.marks.has('strike') }" @click="mark('strike')"><Strikethrough /></button>
      <span class="duo" :class="{ on: now.marks.has('highlight') }">
        <button class="icon" title="高亮 (Ctrl+Shift+H)" @click="mark('highlight', now.color ?? lastColor)"><Highlighter /><i :style="{ background: lastColor === 'default' ? 'var(--accent)' : `var(--${lastColor})` }"></i></button>
        <button class="icon slim" title="高亮颜色" @click="drop($event, colorItems())"><ChevronDown /></button>
      </span>
      <button class="icon" title="行内代码" :class="{ on: now.marks.has('code') }" @click="mark('code')"><Code /></button>
      <button class="icon" title="清除格式" @click="apply(fmt.clear)"><Eraser /></button>
      </div>
      <div class="glass group">
      <button class="icon" title="无序列表" :class="{ on: now.block === 'ul' }" @click="block('ul')"><List /></button>
      <button class="icon" title="有序列表" :class="{ on: now.block === 'ol' }" @click="block('ol')"><ListOrdered /></button>
      <button class="icon" title="任务列表" :class="{ on: now.block === 'task' }" @click="block('task')"><ListTodo /></button>
      <button class="icon" title="引用" :class="{ on: now.quote }" @click="block('quote')"><Quote /></button>
      </div>
      <div class="glass group">
      <button class="icon" title="链接到其他笔记" @click="noteLink"><Link /></button>
      <button class="icon" title="外部链接 (Ctrl+K)" @click="externalLink"><ExternalLink /></button>
      <button class="icon" title="添加图片或附件" @click="pickFiles"><Paperclip /></button>
      <button class="pick" title="插入表格、标注、公式等" @click="drop($event, insertItems())">插入<ChevronDown /></button>
      </div>
    </div>
      </template>
    </header>

    <p v-if="note?.file" class="blank">{{ note.title }}<br />{{ note.snippet }}</p>
    <div v-show="!note?.file" ref="panes" class="panes" :class="effectiveMode" :style="{ '--left': ratio + '%' }">
      <div class="pane">
        <div class="head">
          <span v-if="state !== 'saved'" class="state" :class="{ bad: state === 'failed' }">{{ { dirty: '正在保存…', failed: '未保存' }[state] }}</span>
          <input ref="titleBox" v-model.lazy="form.title" class="title" placeholder="标题" :readonly="readonly" spellcheck="false" @keydown.enter.prevent="view?.focus()" />
          <div class="meta">
            <span v-if="isTemplate" class="chip place" title="修改后，下次用它新建笔记时生效"><LayoutTemplate /><span>模板</span></span>
            <button v-else class="chip place" :title="form.notebook ? '所在文件夹，点击可以移动' : '点击选择或新建文件夹'" :disabled="readonly" @click="placing = true"><Folder /><span>{{ form.notebook || '放入文件夹' }}</span></button>
            <span v-for="(g, i) in form.tags" :key="g" class="chip">#{{ g }}<button v-if="!readonly" title="移除标签" @click="form.tags.splice(i, 1)"><X /></button></span>
            <input v-if="!readonly" v-model="newTag" class="chip add" placeholder="+ 标签" @keydown.enter.prevent="!$event.isComposing && addTag()" @blur="addTag" />
          </div>
        </div>
        <div v-show="effectiveMode !== 'preview'" ref="host" class="source"></div>
      </div>
      <div v-if="effectiveMode === 'split'" class="divider" title="拖动调整宽度，双击恢复对半" @pointerdown="resize" @dblclick="resetSplit"></div>
      <div v-if="effectiveMode !== 'edit'" ref="preview" class="preview" @click="clickPreview" @scroll="syncScroll('preview')">
        <h1 v-if="effectiveMode === 'split'" class="title">{{ note?.title }}</h1>
        <article v-html="html"></article>
      </div>
    </div>
    </div>
    <PopMenu v-if="popup" :key="`${popup.x},${popup.y}`" v-bind="popup" @close="popup = undefined" />
    <PickNote v-if="moving" :notes="notes.filter((n) => n.id !== id)" @close="moving = false" @pick="(n) => moveTo(n)" @create="(t) => moveTo(undefined, t)" />
    <PickFolder v-if="placing" title="把这篇笔记放到哪里？" :folders="folders" :current="form.notebook" @close="placing = false" @pick="place" />
    <HistorySheet v-if="showHistory" :id="id" @close="showHistory = false" @reverted="reverted" />
  </section>
</template>
