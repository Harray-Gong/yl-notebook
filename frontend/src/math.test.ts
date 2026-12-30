import assert from 'node:assert/strict'
import { test } from 'node:test'
import katex from 'katex'
import { formulas, mathBlock, nextSlot, plain, roomy, toSnippet } from './math.ts'

const at = (s: string) => { const pos = s.indexOf('|'); return mathBlock(s.replace('|', ''), pos)?.tex }
test('识别光标所在的数学块', () => {
  assert.equal(at('a\n\n$$\nx|\n$$\n\nb'), '\nx\n')
  assert.equal(at('$$|\n\n$$'), '\n\n')
  assert.equal(at('$$x|^2$$'), 'x^2')
  assert.equal(at('$$\nx\n$$\n文|字\n$$\ny\n$$'), undefined)
  assert.equal(at('$$\nx\n$$\n文字\n$$\ny|\n$$'), '\ny\n')
  assert.equal(at('```\n$$\nx|\n$$\n```'), undefined)
  assert.equal(at('```\n$$\n```\n$$\nx|\n$$'), '\nx\n')
  assert.equal(at('$$\n没有结尾|'), undefined)
  assert.equal(at('价格 $|5'), undefined)
})
test('Tab 跳到下一个花括号', () => {
  const t = '\\frac{\\sqrt{x}}{b}\n', go = (s: string) => t.slice(...nextSlot(t, t.indexOf(s) + s.length))
  assert.equal(go('\\sqrt{x'), 'b')
  assert.equal(go('{b'), '')
  assert.deepEqual(nextSlot(t, t.length - 2), [t.length - 1, t.length - 1])
})
test('面板里的公式都能显示', () => {
  for (const g of formulas) for (const f of g.items) {
    assert.doesNotThrow(() => katex.renderToString(plain(f.tex), { throwOnError: true, strict: 'ignore' }), f.name)
    assert.ok(!/[‹›]/.test(plain(f.tex)) && !/[‹›]/.test(toSnippet(f.tex)), f.name)
    for (const m of f.tex.matchAll(/‹\d+:([^›]*)›/g)) assert.ok(!/[{}]/.test(m[1]), f.name)
  }
})

test('公式里的中文上下留空', () => {
  const tall = (t: string) => Number(/height:([\d.]+)em/.exec(katex.renderToString(t, { displayMode: true, output: 'html' }))![1])
  const t = String.raw`\frac{\text{实际}}{\text{计划}}`
  assert.ok(tall(roomy(t)) > tall(t) + 0.2)
  for (const same of [String.raw`\frac{a}{b}`, String.raw`\text{abc}`, '\\times']) assert.equal(roomy(same), same)
  for (const g of formulas) for (const f of g.items) katex.renderToString(roomy(f.show ?? plain(f.tex)), { throwOnError: true, strict: 'ignore' })
})
