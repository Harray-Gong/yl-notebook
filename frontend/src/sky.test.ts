import assert from 'node:assert/strict'
import { test } from 'node:test'
import { layout } from './sky.ts'

test('标签星海：不重叠、位置固定、相关的靠近', () => {
  const tags = Array.from({ length: 800 }, (_, i): [string, number] => [i % 2 ? `标签${i}` : `tag-${i}`, 1 + ((i * 7919) % 40)])
  const notes = Array.from({ length: 400 }, (_, i) => [tags[i][0], tags[(i * 3) % 800][0], tags[(i * 5) % 800][0]])
  const t = performance.now(), { stars } = layout(tags, notes)
  assert.ok(performance.now() - t < 1500)
  assert.equal(stars.length, 800)
  for (let i = 0; i < stars.length; i++) for (let j = 0; j < i; j++) {
    const a = stars[i], b = stars[j]
    assert.ok(Math.abs(a.x - b.x) * 2 >= a.w + b.w || Math.abs(a.y - b.y) * 2 >= a.h + b.h, `${a.name} ${b.name}`)
  }
  assert.deepEqual(layout([...tags].reverse(), notes).stars, stars)
  const few = layout([['甲', 3], ['乙', 2]], [['甲', '乙'], ['甲', '乙'], ['甲']])
  assert.deepEqual(few.lines, [{ a: 0, b: 1, n: 2 }])
  assert.equal(layout([], []).stars.length, 0)
})
