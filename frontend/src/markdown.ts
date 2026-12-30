import MarkdownIt from 'markdown-it'
import footnote from 'markdown-it-footnote'
import katex from 'katex'
import { roomy } from './math'
import { LinkImage } from '../wailsjs/go/main/App'
import { colorOf } from './format'

// html: false —— 笔记里的 HTML 只当文本显示，不执行。
const md = new MarkdownIt({ html: false, linkify: true, breaks: true }).use(footnote)
const esc = md.utils.escapeHtml
const external = /^[a-z][a-z0-9+.-]*:|^\/\//i
const picture = /\.(png|jpe?g|gif|webp|bmp)$/i
const decode = (s: string) => { try { return decodeURIComponent(s) } catch { return s } }

const img = (target: string, alt: string, width = '') =>
  `<img data-src="${esc(target)}" alt="${esc(alt)}"${width ? ` width="${width}"` : ''}>`

// Obsidian 双链：[[目标#标题|显示文字]]、![[图片|宽度]]
md.inline.ruler.before('link', 'wikilink', (state, silent) => {
  const m = /^(!?)\[\[([^\[\]|\n]+)(?:\|([^\[\]\n]*))?\]\]/.exec(state.src.slice(state.pos, state.pos + 1000))
  if (!m) return false
  if (!silent) {
    const target = m[2].trim(), label = m[3]?.trim() ?? ''
    state.push('html_inline', '', 0).content = m[1] && picture.test(target)
      ? img(target, target, /^\d+/.exec(label)?.[0])
      : m[1] && /\.base$/i.test(target)
      ? `<a class="base" data-link="${esc(target)}"><b>${esc(target.replace(/^.*\//, ''))}</b>数据库视图，请在 Obsidian 中查看和编辑</a>`
      : `<a data-link="${esc(target)}">${esc(label || target)}</a>`
  }
  state.pos += m[0].length
  return true
})

md.renderer.rules.image = (tokens, i) => {
  const src = String(tokens[i].attrGet('src') ?? '')
  // 不加载外部图片，防止泄露阅读行为；显示成链接。
  return external.test(src)
    ? `<a href="${esc(src)}">${esc(tokens[i].content || src)}</a>`
    : img(decode(src), tokens[i].content)
}
md.renderer.rules.link_open = (tokens, i, options, _env, self) => {
  const href = String(tokens[i].attrGet('href') ?? '')
  if (!external.test(href)) tokens[i].attrs = [['data-link', decode(href)]]
  return self.renderToken(tokens, i, options)
}

// ==高亮==、==🔴带颜色==
md.inline.ruler.before('emphasis', 'highlight', (state, silent) => {
  const m = /^==(?=[^\s=])((?:(?!==)[^\n])*?[^\s=])==(?!=)/.exec(state.src.slice(state.pos, state.posMax))
  if (!m || silent) return false
  const end = state.pos + m[0].length, max = state.posMax, color = colorOf(m[1])
  const open = state.push('mark_open', 'mark', 1)
  if (color) open.attrSet('class', color.id)
  state.pos += 2 + (color ? color.emoji.length + (m[1][color.emoji.length] === ' ' ? 1 : 0) : 0)
  state.posMax = end - 2
  state.md.inline.tokenize(state)
  state.push('mark_close', 'mark', -1)
  state.pos = end
  state.posMax = max
  return true
})

// %%注释%% 只在编辑时可见
md.inline.ruler.before('emphasis', 'comment', (state, silent) => {
  const m = /^%%[\s\S]*?%%/.exec(state.src.slice(state.pos, state.posMax))
  if (!m) return false
  if (!silent) state.push('text', '', 0)
  state.pos += m[0].length
  return true
})

// $公式$ 与 $$公式块$$
const math = (tex: string, displayMode: boolean) => katex.renderToString(roomy(tex), { displayMode, throwOnError: false, strict: 'ignore' })
md.inline.ruler.before('escape', 'math', (state, silent) => {
  const m = /^(?:\$\$([^$]+)\$\$|\$(?!\s)((?:\\.|[^\\$\n])+?)(?<!\s)\$(?!\d))/.exec(state.src.slice(state.pos, state.posMax))
  if (!m) return false
  if (!silent) state.push('html_inline', '', 0).content = math(m[1] ?? m[2], !!m[1])
  state.pos += m[0].length
  return true
})
/** 从一行 mark 开始、到以 mark 结尾的一行为止的块。 */
function fenced(name: string, mark: string, html: (text: string) => string) {
  md.block.ruler.before('fence', name, (state, start, last, silent) => {
    const line = (n: number) => state.src.slice(state.bMarks[n] + state.tShift[n], state.eMarks[n]).trimEnd()
    const first = line(start)
    if (!first.startsWith(mark) || state.sCount[start] - state.blkIndent >= 4) return false
    let end = start
    if (first.length < mark.length * 2 || !first.endsWith(mark)) {
      if (first.indexOf(mark, mark.length) > 0) return false // 同一行里已经结束，后面还有文字
      do { end++ } while (end < last && !line(end).endsWith(mark))
      if (end >= last) return false
    }
    if (silent) return true
    const text = Array.from({ length: end - start + 1 }, (_, i) => line(start + i)).join('\n').slice(mark.length, -mark.length)
    const t = state.push('html_block', '', 0)
    t.content = html(text)
    t.map = [start, end + 1]
    state.line = end + 1
    return true
  }, { alt: ['paragraph', 'blockquote', 'list'] })
}
fenced('math_block', '$$', (t) => (t.trim() ? math(t, true) : ''))
fenced('comment_block', '%%', () => '')

// > [!note] 标题
const calloutNames: Record<string, string> = { note: '笔记', info: '信息', tip: '提示', todo: '待办', success: '完成', question: '问题', warning: '注意', failure: '失败', danger: '危险', bug: '缺陷', example: '示例', quote: '引用', abstract: '摘要' }
md.core.ruler.before('inline', 'callout', (state) => {
  const t = state.tokens
  for (let i = 0; i + 3 < t.length; i++) {
    if (t[i].type !== 'blockquote_open' || t[i + 1].type !== 'paragraph_open') continue
    const m = /^\[!([\w-]+)\][+-]?[ \t]*([^\n]*)(?:\n|$)/.exec(t[i + 2].content)
    if (!m) continue
    const type = m[1].toLowerCase()
    t[i].attrSet('class', 'callout')
    t[i].attrSet('data-callout', type)
    const open = new state.Token('paragraph_open', 'p', 1), text = new state.Token('inline', '', 0), close = new state.Token('paragraph_close', 'p', -1)
    open.attrSet('class', 'callout-title')
    open.block = close.block = text.block = true
    text.content = m[2] || calloutNames[type] || m[1]
    text.children = []
    const rest = t[i + 2].content.slice(m[0].length)
    t[i + 2].content = rest
    t.splice(i + 1, rest ? 0 : 3, open, text, close)
  }
})

// 记下每个块在原文中的行号，用于分栏时同步滚动
md.core.ruler.push('lines', (state) => {
  for (const t of state.tokens) if (t.map && t.nesting >= 0 && t.type !== 'inline') t.attrSet('data-line', String(t.map[0]))
})

md.core.ruler.push('tasks', (state) => {
  const t = state.tokens
  for (let i = 2; i < t.length; i++) {
    const first = t[i].children?.[0]
    if (t[i].type !== 'inline' || t[i - 2].type !== 'list_item_open' || first?.type !== 'text') continue
    const m = /^\[([ xX])\]\s+/.exec(first.content)
    if (!m) continue
    first.content = first.content.slice(m[0].length)
    t[i - 2].attrJoin('class', m[1] === ' ' ? 'task' : 'task done')
  }
})

export const render = (text: string) => md.render(text)

const cache = new Map<string, string>()
export const clearImages = () => cache.clear()

/** 读取并填充预览里的图片。 */
export async function hydrate(root: HTMLElement, noteId: string) {
  for (const el of root.querySelectorAll<HTMLImageElement>('img[data-src]')) {
    const target = el.dataset.src!, key = noteId + '\0' + target
    let src = cache.get(key)
    if (!src) {
      src = await LinkImage(noteId, target).catch(() => '')
      if (src) cache.set(key, src)
    }
    if (src) el.src = src
    else el.replaceWith(Object.assign(document.createElement('span'), { className: 'missing', textContent: `找不到图片：${target}` }))
  }
}
