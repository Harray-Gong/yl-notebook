import test from 'node:test'
import assert from 'node:assert/strict'
import { active, clear, footnote, insertBlock, ranges, setBlock, toggle, type Mark, type Result } from './format.ts'

// 用 «» 标出选区
function parse(s: string) {
  const from = s.indexOf('«'), to = s.indexOf('»') - 1
  return { doc: s.replace(/[«»]/g, ''), sel: { from, to } }
}
function apply(doc: string, r: Result) {
  let out = '', at = 0
  for (const c of r.changes) { assert(c.from >= at, '修改重叠'); out += doc.slice(at, c.from) + c.insert; at = c.to }
  out += doc.slice(at)
  assert(r.sel.from >= 0 && r.sel.to <= out.length)
  return out.slice(0, r.sel.from) + '«' + out.slice(r.sel.from, r.sel.to) + '»' + out.slice(r.sel.to)
}
const run = (s: string, f: (doc: string, sel: { from: number; to: number }) => Result) => { const p = parse(s); return apply(p.doc, f(p.doc, p.sel)) }
const T = (type: Mark, color?: string) => (d: string, s: { from: number; to: number }) => toggle(d, s, type, color)

test('切换行内格式', () => {
  assert.equal(run('a «b c» d', T('strong')), 'a **«b c»** d')
  assert.equal(run('a **«b c»** d', T('strong')), 'a «b c» d')
  assert.equal(run('a «**b c**» d', T('strong')), 'a «b c» d')
  assert.equal(run('**«x»**', T('em')), '***«x»***')
  assert.equal(run('***«x»***', T('strong')), '*«x»*')
  assert.equal(run('***«x»***', T('em')), '**«x»**')
  assert.equal(run('hel«»lo wd', T('strong')), '**hel«»lo** wd')
  assert.equal(run('a «»', T('code')), 'a `«»`')
  assert.equal(run('«ab **cd» ef**', T('strike')), '~~«ab **cd» ef**~~')
  assert.equal(run('«a **b** c»', T('strong')), '**«a b c»**')
  assert.equal(run('- «一\n- 二»', T('strong')), '- **«一**\n- **二»**')
  assert.equal(run('«$x$»', T('math')), '«x»')
})
test('高亮颜色与叠加', () => {
  assert.equal(run('«字»', T('highlight', 'red')), '==🔴«字»==')
  assert.equal(run('==🔴«字»==', T('highlight', 'blue')), '==🔵«字»==')
  assert.equal(run('==🔴«字»==', T('highlight', 'red')), '«字»')
  assert.equal(run('==🔴«字»==', T('highlight')), '==«字»==')
  assert.equal(run('==🔴 «字»==', T('highlight', 'red')), '«字»')
  const p = parse('==🔴 ~~***这是一«个啥»东西***~~==')
  const a = active(p.doc, p.sel)
  assert.deepEqual([...a.marks].sort(), ['em', 'highlight', 'strike', 'strong'])
  assert.equal(a.color, 'red')
  assert.equal(run('==🔴 ~~***这是一«个啥»东西***~~==', clear), '这是一«个啥»东西')
  assert.equal(run('«==🔴 ~~***这***~~== `x`»', clear), '«这 x»')
})
test('不误认标记', () => {
  for (const s of ['a * b * c', '2*3', 'snake_case_name', '价格 $5 和 $6', 'a == b == c', '- * x', '\\*x\\*']) assert.deepEqual(ranges(s).filter((r) => r.type !== 'math' || s.includes('$5 和')), [], s)
})
test('段落', () => {
  assert.equal(run('«»标题', (d, s) => setBlock(d, s, 'h2')), '## «»标题')
  assert.equal(run('## 标«»题', (d, s) => setBlock(d, s, 'h2')), '标«»题')
  assert.equal(run('## 标«»题', (d, s) => setBlock(d, s, 'task')), '- [ ] 标«»题')
  assert.equal(run('«a\n\n  - b»', (d, s) => setBlock(d, s, 'ol')), '1. «a\n\n  2. b»')
  assert.equal(run('> «a»', (d, s) => setBlock(d, s, 'ul')), '> - «a»')
  assert.equal(run('«a\nb»', (d, s) => setBlock(d, s, 'quote')), '> «a\n> b»')
  assert.equal(run('> «a\n> b»', (d, s) => setBlock(d, s, 'quote')), '«a\nb»')
  assert.equal(active('- [x] a', { from: 6, to: 6 }).block, 'task')
})
test('插入', () => {
  assert.equal(run('x«»', (d, s) => insertBlock(d, s, '```‹js›\n```')), 'x\n\n```«js»\n```\n')
  assert.equal(run('«»', (d, s) => insertBlock(d, s, '---‹›')), '---«»\n')
  assert.equal(run('甲«»乙', footnote), '甲[^1]乙\n\n[^1]: «»')
  assert.equal(run('甲[^1]乙«»\n\n[^1]: 注', footnote), '甲[^1]乙[^2]\n\n[^1]: 注\n[^2]: «»')
})
test('随机往返：加上再去掉应还原', () => {
  let seed = 7
  const rnd = (n: number) => (seed = (seed * 1103515245 + 12345) & 0x7fffffff) % n
  const marks: Mark[] = ['strong', 'em', 'strike', 'highlight']
  for (let i = 0; i < 3000; i++) {
    const word = '甲乙丙丁 戊己庚辛', a = rnd(4), b = a + 1 + rnd(4)
    let doc = word, sel = { from: a, to: b }
    const used = marks.filter(() => rnd(2))
    for (const phase of [0, 1]) for (const m of phase ? [...used].sort(() => rnd(3) - 1) : used) {
      const r = toggle(doc, sel, m, m === 'highlight' ? 'green' : undefined)
      const marked = apply(doc, r)
      doc = marked.replace(/[«»]/g, ''); sel = r.sel
      assert.equal(active(doc, sel).marks.has(m), !phase, `${used} ${m} ${doc}`)
    }
    assert.equal(doc, word, String(used))
  }
})
