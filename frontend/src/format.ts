// Markdown 格式命令。只处理文字和位置，不依赖编辑器，便于测试。
// 每个命令返回要做的修改和修改后的选区。

export type Mark = 'strong' | 'em' | 'strike' | 'highlight' | 'code' | 'math' | 'comment'
export type Block = 'ul' | 'ol' | 'task' | 'h1' | 'h2' | 'h3' | 'h4' | 'h5' | 'h6' | 'text' | 'quote'
export interface Sel { from: number; to: number }
export interface Edit { from: number; to: number; insert: string }
export interface Result { changes: Edit[]; sel: Sel }

/** 高亮颜色用 Obsidian 的写法：==🔴文字== */
export const colors = [
  { id: 'red', name: '红色', emoji: '🔴' }, { id: 'orange', name: '橙色', emoji: '🟠' }, { id: 'yellow', name: '黄色', emoji: '🟡' },
  { id: 'green', name: '绿色', emoji: '🟢' }, { id: 'blue', name: '蓝色', emoji: '🔵' }, { id: 'purple', name: '紫色', emoji: '🟣' },
]
export const colorOf = (text: string) => colors.find((c) => text.startsWith(c.emoji))

interface Range { type: Mark; from: number; to: number; open: number; close: number; color?: string }
const tokens: Record<Mark, string> = { strong: '**', em: '*', strike: '~~', highlight: '==', code: '`', math: '$', comment: '%%' }

/** 找出一行里成对的格式标记。open、close 是开始和结束标记的长度。 */
export function ranges(line: string): Range[] {
  const out: Range[] = [], stack: { type: Mark; ch: string; at: number; len: number; color?: string }[] = []
  const space = (i: number) => i < 0 || i >= line.length || /\s/.test(line[i])
  const word = (i: number) => i >= 0 && i < line.length && /[\p{L}\p{N}]/u.test(line[i])
  for (let i = 0; i < line.length;) {
    const ch = line[i]
    if (ch === '\\') { i += 2; continue }
    if (ch === '`' || ch === '$' || line.startsWith('%%', i)) { // 内部不再解析
      const mark = ch === '`' ? /^`+/.exec(line.slice(i))![0] : ch === '$' ? /^\$+/.exec(line.slice(i))![0] : '%%'
      const end = line.indexOf(mark, i + mark.length)
      if (end > 0 && !(mark === '$' && (space(i + 1) || space(end - 1)))) {
        out.push({ type: ch === '`' ? 'code' : ch === '$' ? 'math' : 'comment', from: i, to: end + mark.length, open: mark.length, close: mark.length })
        i = end + mark.length
      } else i += mark.length
      continue
    }
    if (!'*_~='.includes(ch)) { i++; continue }
    let n = 1
    while (line[i + n] === ch) n++
    const canOpen = !space(i + n) && !(ch === '_' && word(i - 1)), canClose = !space(i - 1) && !(ch === '_' && word(i + n))
    let at = i, left = ch === '*' || ch === '_' ? n : n === 2 ? 2 : 0
    const pop = (type: Mark, len: number) => {
      const k = stack.findLastIndex((s) => s.type === type && s.ch === ch)
      if (k < 0) return false
      const s = stack[k]
      stack.length = k
      out.push({ type, from: s.at, to: at + len, open: s.len, close: len, color: s.color })
      at += len
      left -= len
      return true
    }
    if (canClose) {
      if (ch === '~' || ch === '=') { if (left === 2) pop(ch === '~' ? 'strike' : 'highlight', 2) }
      else {
        const type = () => (stack.findLast((s) => s.ch === ch)?.type)
        while (left > 0) {
          const t = type()
          if (t === 'em' ? !pop('em', 1) : t === 'strong' && left >= 2 ? !pop('strong', 2) : true) break
        }
      }
    }
    if (canOpen && left > 0) {
      if (ch === '~') stack.push({ type: 'strike', ch, at, len: 2 })
      else if (ch === '=') {
        const c = colorOf(line.slice(at + 2))
        const gap = c && line[at + 2 + c.emoji.length] === ' ' ? 1 : 0
        stack.push({ type: 'highlight', ch, at, len: 2 + (c ? c.emoji.length + gap : 0), color: c?.id })
      } else {
        if (left >= 2) { stack.push({ type: 'strong', ch, at, len: 2 }); at += 2; left -= 2 }
        if (left >= 1) stack.push({ type: 'em', ch, at, len: 1 })
      }
    }
    i += n
  }
  return out.sort((a, b) => a.from - b.from || b.to - a.to)
}

const prefixOf = (line: string) => /^\s*(?:>\s?)*\s*(?:#{1,6}\s+|[-*+]\s+(?:\[.\]\s+)?|\d+[.)]\s+)?/.exec(line)![0].length

interface Line { from: number; text: string }
function linesOf(doc: string, sel: Sel): Line[] {
  const out: Line[] = []
  let from = doc.lastIndexOf('\n', sel.from - 1) + 1
  for (;;) {
    let end = doc.indexOf('\n', from)
    if (end < 0) end = doc.length
    out.push({ from, text: doc.slice(from, end) })
    if (end >= sel.to || end === doc.length) return out
    from = end + 1
  }
}

/** 选区在每一行里对应的文字；没有选中时取光标处的词。 */
function segments(doc: string, sel: Sel) {
  return linesOf(doc, sel).flatMap(({ from, text }) => {
    let a = Math.max(sel.from - from, 0), b = Math.min(sel.to - from, text.length)
    if (sel.from === sel.to) {
      const w = /[\p{L}\p{N}]/u
      while (a > 0 && w.test(text[a - 1])) a--
      while (b < text.length && w.test(text[b])) b++
    } else {
      a = Math.max(a, prefixOf(text))
      while (a < b && /\s/.test(text[a])) a++
      while (b > a && /\s/.test(text[b - 1])) b--
    }
    return a < b || sel.from === sel.to ? [{ from, text, a, b }] : []
  })
}
const covering = (text: string, type: Mark, a: number, b: number) => ranges(text).filter((r) => r.type === type && r.from <= a && r.to >= b).pop()

/** 选区当前带有哪些格式，用于菜单打勾。 */
export function active(doc: string, sel: Sel): { marks: Set<Mark>; color?: string; block: Block; quote: boolean } {
  const segs = segments(doc, sel), marks = new Set<Mark>()
  let color: string | undefined
  for (const type of Object.keys(tokens) as Mark[]) {
    const found = segs.map((s) => covering(s.text, type, s.a, s.b))
    if (found.length && found.every(Boolean)) {
      marks.add(type)
      if (type === 'highlight') color = found[0]!.color ?? 'default'
    }
  }
  const lines = linesOf(doc, sel).filter((l, _, all) => all.length === 1 || l.text.trim())
  const kinds = new Set(lines.map((l) => blockOf(l.text).kind))
  return { marks, color, block: kinds.size === 1 ? [...kinds][0] : 'text', quote: lines.length > 0 && lines.every((l) => /^\s*>/.test(l.text)) }
}

/** 应用修改后某个位置的新坐标。 */
function shift(changes: Edit[], pos: number, after: boolean) {
  let out = pos
  for (const c of changes) {
    if (c.to < pos || (c.to === pos && (c.from < pos || after))) out += c.insert.length - (c.to - c.from)
    else if (c.from < pos) out = out - (pos - c.from) + Math.min(pos - c.from, c.insert.length)
  }
  return out
}
function finish(changes: Edit[], sel: Sel): Result {
  changes.sort((a, b) => a.from - b.from || a.to - b.to)
  const from = shift(changes, sel.from, true), to = sel.from === sel.to ? from : shift(changes, sel.to, false)
  return { changes, sel: { from: Math.min(from, to), to: Math.max(from, to) } }
}

const strip = (base: number, r: Range): Edit[] => [
  { from: base + r.from, to: base + r.from + r.open, insert: '' }, { from: base + r.to - r.close, to: base + r.to, insert: '' },
]

/** 切换一种格式；color 只用于高亮，'default' 表示不带颜色。 */
export function toggle(doc: string, sel: Sel, type: Mark, color = 'default'): Result {
  const segs = segments(doc, sel)
  const emoji = colors.find((c) => c.id === color)?.emoji ?? ''
  const open = tokens[type] + (type === 'highlight' ? emoji : ''), close = tokens[type]
  if (segs.every((s) => s.a === s.b)) {
    return { changes: [{ from: sel.from, to: sel.from, insert: open + close }], sel: { from: sel.from + open.length, to: sel.from + open.length } }
  }
  const found = segs.map((s) => covering(s.text, type, s.a, s.b))
  if (found.every(Boolean)) {
    if (type === 'highlight' && found.some((r) => (r!.color ?? 'default') !== color)) { // 只换颜色
      return finish(segs.map((s, i) => ({ from: s.from + found[i]!.from, to: s.from + found[i]!.from + found[i]!.open, insert: open })), sel)
    }
    return finish(segs.flatMap((s, i) => strip(s.from, found[i]!)), sel)
  }
  const changes: Edit[] = []
  for (const s of segs) {
    if (s.a === s.b || (covering(s.text, type, s.a, s.b) && type !== 'highlight')) continue
    let { a, b } = s
    const all = ranges(s.text)
    for (let again = true; again;) { // 不切断已有的成对标记
      again = false
      for (const r of all) {
        const inA = r.from + r.open, inB = r.to - r.close
        if (r.to <= a || r.from >= b || (a >= inA && b <= inB) || (a <= r.from && b >= r.to)) continue
        const na = Math.min(a, r.from), nb = Math.max(b, r.to)
        if (na !== a || nb !== b) { a = na; b = nb; again = true }
      }
    }
    for (const r of all) if (r.type === type && r.from >= a && r.to <= b) changes.push(...strip(s.from, r))
    changes.push({ from: s.from + a, to: s.from + a, insert: open }, { from: s.from + b, to: s.from + b, insert: close })
  }
  return merge(changes, sel)
}
/** 同一位置的删除和插入合并成一次替换。 */
function merge(changes: Edit[], sel: Sel): Result {
  changes.sort((a, b) => a.from - b.from || a.to - b.to)
  const out: Edit[] = []
  for (const c of changes) {
    const p = out[out.length - 1]
    if (p && c.from <= p.to) { p.insert += c.insert; p.to = Math.max(p.to, c.to) } else out.push({ ...c })
  }
  return finish(out, sel)
}

/** 去掉选区内（或包住选区）的全部行内格式。 */
export function clear(doc: string, sel: Sel): Result {
  const changes: Edit[] = []
  for (const s of segments(doc, sel)) {
    for (const r of ranges(s.text)) if (r.to > s.a && r.from < s.b) changes.push(...strip(s.from, r))
  }
  return finish(changes, sel)
}

const kindOf = (mark: string): Block =>
  !mark ? 'text' : mark[0] === '#' ? (`h${mark.trim().length}` as Block) : /\[.\]/.test(mark) ? 'task' : /^\d/.test(mark) ? 'ol' : 'ul'
function blockOf(line: string) {
  const [, quote, indent, mark] = /^(\s*(?:>\s?)*)(\s*)(#{1,6}\s+|[-*+]\s+\[.\]\s+|[-*+]\s+|\d+[.)]\s+)?/.exec(line)!
  return { quote, indent, mark: mark ?? '', kind: kindOf(mark ?? '') }
}

/** 设置段落类型；已经是这种类型时恢复为正文。引用可以与其他类型叠加。 */
export function setBlock(doc: string, sel: Sel, kind: Block): Result {
  let lines = linesOf(doc, sel)
  if (lines.length > 1) lines = lines.filter((l) => l.text.trim())
  if (kind === 'quote') {
    const off = lines.every((l) => /^\s*>/.test(l.text))
    return finish(lines.map((l) => (off
      ? { from: l.from, to: l.from + /^\s*>\s?/.exec(l.text)![0].length, insert: '' }
      : { from: l.from, to: l.from, insert: '> ' })), sel)
  }
  const now = lines.map((l) => blockOf(l.text))
  if (now.every((b) => b.kind === kind)) kind = 'text'
  let n = 0
  return finish(lines.map((l, i) => {
    const b = now[i], heading = kind[0] === 'h'
    const mark = kind === 'text' ? '' : kind === 'ul' ? '- ' : kind === 'task' ? '- [ ] ' : kind === 'ol' ? `${++n}. ` : '#'.repeat(+kind[1]) + ' '
    const from = l.from + b.quote.length
    return { from: heading ? from : from + b.indent.length, to: from + b.indent.length + b.mark.length, insert: mark }
  }), sel)
}

/** 插入独占若干行的内容，前后补空行。text 里的 ‹› 标出插入后选中的部分。 */
export function insertBlock(doc: string, sel: Sel, text: string): Result {
  const before = doc.slice(0, sel.from), after = doc.slice(sel.to)
  const pre = !before || /\n\s*\n$/.test(before) ? '' : before.endsWith('\n') ? '\n' : '\n\n'
  const post = !after.trim() ? '\n' : /^\s*\n\s*\n/.test(after) ? '' : after.startsWith('\n') ? '\n' : '\n\n'
  const a = text.indexOf('‹'), b = text.indexOf('›') - 1
  const at = sel.from + pre.length
  return { changes: [{ from: sel.from, to: sel.to, insert: pre + text.replace(/[‹›]/g, '') + post }], sel: { from: at + a, to: at + b } }
}

export function footnote(doc: string, sel: Sel): Result {
  const used = [...doc.matchAll(/\[\^(\d+)\]/g)].map((m) => +m[1])
  const ref = `[^${Math.max(0, ...used) + 1}]`
  const tail = (/\n\[\^[^\]]+\]:[^\n]*\n*$/.test(doc) ? (doc.endsWith('\n') ? '' : '\n') : doc.endsWith('\n\n') ? '' : doc.endsWith('\n') ? '\n' : '\n\n') + `${ref}: `
  const end = doc.length + ref.length + tail.length
  return { changes: [{ from: sel.to, to: sel.to, insert: ref }, { from: doc.length, to: doc.length, insert: tail }], sel: { from: end, to: end } }
}

export const quoteLines = (s: string) => s.split('\n').map((l) => '> ' + l).join('\n')
