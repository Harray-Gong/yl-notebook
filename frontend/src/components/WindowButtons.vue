<script setup lang="ts">
import { onMounted, onUnmounted, ref } from 'vue'
import { Quit, WindowIsMaximised, WindowMinimise, WindowToggleMaximise } from '../../wailsjs/runtime/runtime'

const maximised = ref(false)
const flags = () => (window as unknown as { wails?: { flags: { shouldDrag: boolean; enableResize: boolean; resizeEdge?: string } } }).wails?.flags
const resize = async () => {
  const max = await WindowIsMaximised(), f = flags()
  if (f && max !== maximised.value) {
    // 放大后没有边框可拖；不关掉的话，点屏幕最上沿会被当成改大小，双击就失灵
    f.enableResize = !max
    f.resizeEdge = undefined
    document.documentElement.style.cursor = ''
  }
  maximised.value = max
}

// 双击标题栏放大或还原，工具栏那一行的空白处也算。
// 要等第二次松开鼠标才执行：按住时鼠标被网页占用，Windows 会忽略“还原”命令，窗口就缩不回去。
let last = { time: 0, x: 0, y: 0 }, armed = false
const near = (e: MouseEvent, d: number) => Math.abs(e.screenX - last.x) < d && Math.abs(e.screenY - last.y) < d
function onBar(e: MouseEvent) {
  const el = e.target as Element
  return el.matches('.bar') || (e.clientY <= 56 && getComputedStyle(el).getPropertyValue('--wails-draggable').trim() === 'drag')
}
function press(e: MouseEvent) {
  armed = false
  if (e.button !== 0 || !onBar(e)) { last.time = 0; return }
  const twice = e.timeStamp - last.time < 500 && near(e, 10)
  last = { time: twice ? 0 : e.timeStamp, x: e.screenX, y: e.screenY }
  if (!twice) return
  e.preventDefault() // 不选中标题文字
  const f = flags()
  if (f) f.shouldDrag = false // 这一下不再触发拖动
  armed = true
}
function release(e: MouseEvent) {
  if (armed && e.button === 0 && near(e, 10)) setTimeout(WindowToggleMaximise)
  armed = false
}
// 按下后移动超过几个像素才算拖动，否则手稍有抖动，系统就会接管鼠标，第二次点击会丢失
function move(e: MouseEvent) {
  if (e.buttons === 1 && flags()?.shouldDrag && near(e, 5)) e.stopImmediatePropagation()
}
onMounted(() => {
  window.addEventListener('mousedown', press)
  window.addEventListener('mouseup', release)
  window.addEventListener('mousemove', move, true)
  window.addEventListener('resize', resize)
  resize()
})
onUnmounted(() => {
  window.removeEventListener('mousedown', press)
  window.removeEventListener('mouseup', release)
  window.removeEventListener('mousemove', move, true)
  window.removeEventListener('resize', resize)
})
</script>

<template>
  <div class="lights">
    <button class="close" title="关闭" aria-label="关闭" @click="Quit()">
      <svg viewBox="0 0 14 14"><path d="M4.4 4.4l5.2 5.2M9.6 4.4L4.4 9.6" /></svg>
    </button>
    <button class="min" title="最小化" aria-label="最小化" @click="WindowMinimise()">
      <svg viewBox="0 0 14 14"><path d="M3.7 7h6.6" /></svg>
    </button>
    <button class="max" :title="maximised ? '还原' : '最大化'" :aria-label="maximised ? '还原' : '最大化'" @click="WindowToggleMaximise()">
      <svg viewBox="0 0 14 14" class="solid"><path :d="maximised ? 'M6.5 6.5H2.9L6.5 2.9zM7.5 7.5h3.6L7.5 11.1z' : 'M4.1 4.1h4.5L4.1 8.6zM9.9 9.9H5.4l4.5-4.5z'" /></svg>
    </button>
  </div>
</template>
