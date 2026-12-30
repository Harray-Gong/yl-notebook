// 全局按钮提示：接管 title 属性，比系统提示出现得更快、样式统一。
let box: HTMLElement | undefined, target: HTMLElement | undefined, timer = 0, last = 0

function hide() {
  clearTimeout(timer)
  if (target?.dataset.tip) {
    if (!target.title) target.title = target.dataset.tip
    delete target.dataset.tip
  }
  if (box?.isConnected) { box.remove(); last = Date.now() }
  target = undefined
}
function show() {
  if (!target?.isConnected) return hide()
  const text = target.dataset.tip!
  const m = /^(.*?)\s*[（(]((?:Ctrl|Alt|Shift)\+.+)[)）]$/.exec(text)
  box ??= Object.assign(document.createElement('div'), { className: 'tooltip', role: 'tooltip' })
  box.textContent = m ? m[1] : text
  if (m) box.append(Object.assign(document.createElement('kbd'), { textContent: m[2] }))
  document.body.append(box)
  const r = target.getBoundingClientRect(), w = box.offsetWidth, h = box.offsetHeight
  const below = r.bottom + 7 + h < innerHeight
  box.style.left = Math.min(Math.max(r.left + r.width / 2 - w / 2, 8), innerWidth - w - 8) + 'px'
  box.style.top = (below ? r.bottom + 7 : r.top - h - 7) + 'px'
}
export function installTooltips() {
  document.addEventListener('pointerover', (e) => {
    const el = (e.target as Element).closest?.<HTMLElement>('[title]:not([title=""]), [data-tip]') ?? undefined
    if (el === target) return
    hide()
    if (!el || e.pointerType === 'touch') return
    target = el
    el.dataset.tip = el.title
    if (!el.getAttribute('aria-label') && !el.textContent?.trim()) el.setAttribute('aria-label', el.title)
    el.removeAttribute('title') // 避免与系统提示重复，离开时恢复
    timer = window.setTimeout(show, Date.now() - last < 300 ? 0 : 350)
  })
  for (const ev of ['pointerdown', 'keydown', 'wheel', 'blur']) window.addEventListener(ev, hide, { capture: true, passive: true })
  document.documentElement.addEventListener('pointerleave', hide)
}
