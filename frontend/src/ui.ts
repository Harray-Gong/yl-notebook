// 全局提示、确认框和共用的小工具。
import { reactive } from 'vue'
import { getPref, setPref } from './prefs'

export const toasts = reactive<{ id: number; text: string; error: boolean }[]>([])
let nextId = 1

export function toast(text: string, error = false) {
  const id = nextId++
  toasts.push({ id, text, error })
  setTimeout(() => {
    const i = toasts.findIndex((t) => t.id === id)
    if (i >= 0) toasts.splice(i, 1)
  }, error ? 6000 : 2600)
}

/** 启动时是否显示欢迎画面，默认显示。 */
export const welcomeOn = () => getPref('welcome') !== 'off'
export const setWelcome = (on: boolean) => setPref('welcome', on ? 'on' : 'off')

export const message = (e: unknown) => (e instanceof Error ? e.message : String(e))

/** 执行操作，失败时提示并返回 undefined。 */
export async function attempt<T>(p: Promise<T>): Promise<T | undefined> {
  try {
    return await p
  } catch (e) {
    toast(message(e), true)
    return undefined
  }
}

export const ask = reactive<{ open: boolean; title: string; text: string; ok: string; cancel: string; done: (v: boolean) => void }>({
  open: false, title: '', text: '', ok: '', cancel: '', done: () => {},
})

export function confirm(title: string, text: string, ok: string, cancel = '取消'): Promise<boolean> {
  return new Promise((resolve) => {
    Object.assign(ask, { open: true, title, text, ok, cancel, done: (v: boolean) => { ask.open = false; resolve(v) } })
  })
}

/** 完整的日期和时间，例如 2026-12-29 19:53:08。 */
export const stamp = (iso: string) => new Date(iso).toLocaleString('sv')

export function when(iso: string): string {
  const d = new Date(iso), now = new Date()
  const day = (x: Date) => new Date(x.getFullYear(), x.getMonth(), x.getDate()).getTime()
  const diff = Math.round((day(now) - day(d)) / 86400000)
  if (diff === 0) return d.toLocaleTimeString('zh-CN', { hour: '2-digit', minute: '2-digit' })
  if (diff === 1) return '昨天'
  if (diff > 1 && diff < 7) return d.toLocaleDateString('zh-CN', { weekday: 'long' })
  return d.toLocaleDateString('zh-CN', { year: 'numeric', month: 'numeric', day: 'numeric' })
}

export const providers = [
  { id: 'onedrive', name: 'OneDrive' },
  { id: 'baidu', name: '百度网盘' },
  { id: 'aliyun', name: '阿里云盘' },
  { id: 'folder', name: '本地文件夹' },
]
export const providerName = (id: string) => providers.find((p) => p.id === id)?.name ?? id
