// 标签星海的布局：纯函数，同样的标签总是排出同样的位置。
export interface Star { name: string; count: number; x: number; y: number; r: number; font: number; w: number; h: number }
export interface Line { a: number; b: number; n: number }

const textWidth = (s: string, font: number) => [...s].reduce((w, c) => w + (c > '\u2e7f' ? 1 : 0.62), 0) * font
function hash(s: string) {
  let h = 2166136261
  for (const c of s) h = Math.imul(h ^ c.codePointAt(0)!, 16777619)
  return (h >>> 0) / 2 ** 32
}

/** tags 是标签和笔记数；notes 是每篇笔记的标签，一起出现过的标签会靠近并连线。 */
export function layout(tags: [string, number][], notes: string[][]) {
  const list = [...tags].sort((a, b) => b[1] - a[1] || (a[0] < b[0] ? -1 : 1))
  const index = new Map(list.map(([name], i) => [name, i]))
  const near = list.map(() => new Map<number, number>())
  for (const t of notes) {
    const ids = [...new Set(t)].flatMap((n) => index.get(n) ?? []).slice(0, 30)
    for (const a of ids) for (const b of ids) if (a !== b) near[a].set(b, (near[a].get(b) ?? 0) + 1)
  }
  const top = Math.max(1, list[0]?.[1] ?? 1)
  const stars: Star[] = list.map(([name, count]) => {
    const p = Math.sqrt(count / top), r = 3 + 8 * p, font = Math.round(12 + 7 * p)
    return { name, count, r, font, x: 0, y: 0, w: Math.max(textWidth(name, font), r * 2) + 26, h: r * 2 + font * 1.4 + 20 }
  })
  const spread = Math.sqrt(stars.reduce((s, a) => s + a.w * a.h, 0)) * 0.55

  // 用格子记下已放的星，查重叠时只看附近
  const cell = 120, grid = new Map<string, Star[]>()
  const cells = (s: Star, visit: (key: string) => boolean | void) => {
    for (let x = Math.floor((s.x - s.w / 2) / cell); x <= Math.floor((s.x + s.w / 2) / cell); x++)
      for (let y = Math.floor((s.y - s.h / 2) / cell); y <= Math.floor((s.y + s.h / 2) / cell); y++) if (visit(`${x},${y}`)) return true
    return false
  }
  const hit = (s: Star) => cells(s, (k) => grid.get(k)?.some((o) => Math.abs(o.x - s.x) * 2 < o.w + s.w && Math.abs(o.y - s.y) * 2 < o.h + s.h))
  stars.forEach((s, i) => {
    // 从相关的星旁边开始找空位；没有相关的就散开放
    let cx = 0, cy = 0, sum = 0
    for (const [j, n] of near[i]) if (j < i) { cx += stars[j].x * n; cy += stars[j].y * n; sum += n }
    const turn = hash(s.name) * Math.PI * 2
    if (sum) { cx /= sum; cy /= sum }
    else if (i) { const d = spread * Math.sqrt(hash(s.name + '*')); cx = Math.cos(turn) * d * 1.5; cy = Math.sin(turn) * d }
    for (let k = 0; ; k++) {
      const d = 7 * Math.sqrt(k), a = turn + k * 2.4
      s.x = cx + Math.cos(a) * d * 1.5
      s.y = cy + Math.sin(a) * d
      if (!hit(s)) break
    }
    cells(s, (k) => { const c = grid.get(k); if (c) c.push(s); else grid.set(k, [s]) })
  })

  // 每颗星只连关系最近的三颗，免得成一团线
  const lines = new Map<string, Line>()
  near.forEach((m, i) => [...m].sort((p, q) => q[1] - p[1] || p[0] - q[0]).slice(0, 3).forEach(([j, n]) => { const a = Math.min(i, j), b = Math.max(i, j); lines.set(`${a},${b}`, { a, b, n }) }))
  return { stars, lines: [...lines.values()], near }
}

/** 缩小到看不清名字时，从最常用的开始挑出能放下、互不遮挡的名字，用 size 大小显示。 */
export function named(stars: Star[], size: number, most = 40) {
  const picked = new Set<number>(), boxes: number[][] = []
  for (let i = 0; i < stars.length && picked.size < most; i++) {
    const s = stars[i], f = Math.max(s.font, size), w = textWidth(s.name, f) + f, top = s.y - s.font * 0.7 - s.r, box = [s.x - w / 2, top, s.x + w / 2, top + s.r * 2 + f * 1.6]
    if (boxes.some((b) => box[0] < b[2] && b[0] < box[2] && box[1] < b[3] && b[1] < box[3])) continue
    boxes.push(box)
    picked.add(i)
  }
  return picked
}

/** 所有星所在的范围。 */
export function bounds(stars: Star[]) {
  const l = Math.min(...stars.map((s) => s.x - s.w / 2)), r = Math.max(...stars.map((s) => s.x + s.w / 2))
  const t = Math.min(...stars.map((s) => s.y - s.h / 2)), b = Math.max(...stars.map((s) => s.y + s.h / 2))
  return { x: (l + r) / 2, y: (t + b) / 2, w: r - l, h: b - t }
}
