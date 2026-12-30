import assert from 'node:assert/strict'
import { test } from 'node:test'
import { place } from './guide.ts'

test('引导气泡不出界、不挡住目标', () => {
  for (const [vw, vh] of [[1180, 760], [860, 560], [1920, 1080]]) for (let x = 0; x < vw - 40; x += 37) for (let y = 0; y < vh - 30; y += 29) for (const [w, h] of [[30, 28], [190, 32], [400, 74]]) {
    if (x + w > vw || y + h > vh) continue
    const p = place({ x, y, w, h }, 320, 170, vw, vh)
    assert.ok(p.x >= 0 && p.y >= 0 && p.x + 320 <= vw && p.y + 170 <= vh, JSON.stringify([vw, vh, x, y, w, h, p]))
    assert.ok(p.x >= x + w || p.x + 320 <= x || p.y >= y + h || p.y + 170 <= y, '挡住了 ' + JSON.stringify([vw, vh, x, y, w, h, p]))
  }
})
