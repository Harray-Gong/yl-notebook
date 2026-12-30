// 外观：跟随系统、浅色或深色。样式只看 <html data-theme>，由这里决定。
import { ref, watch } from 'vue'
import { WindowSetDarkTheme, WindowSetLightTheme, WindowSetSystemDefaultTheme } from '../wailsjs/runtime/runtime'
import { getPref, setPref } from './prefs'

export type Theme = 'auto' | 'light' | 'dark'
export const themes: { id: Theme; name: string }[] = [{ id: 'auto', name: '跟随系统' }, { id: 'light', name: '浅色' }, { id: 'dark', name: '深色' }]

const saved = getPref('theme')
export const theme = ref<Theme>(saved === 'light' || saved === 'dark' ? saved : 'auto')

export function installTheme() {
  const system = matchMedia('(prefers-color-scheme: dark)')
  const apply = () => { document.documentElement.dataset.theme = theme.value === 'auto' ? (system.matches ? 'dark' : 'light') : theme.value }
  system.addEventListener('change', apply)
  watch(theme, (t) => {
    setPref('theme', t)
    apply()
    // 窗口背后的毛玻璃也要一起换
    if (t === 'auto') WindowSetSystemDefaultTheme()
    else if (t === 'dark') WindowSetDarkTheme()
    else WindowSetLightTheme()
  }, { immediate: true })
}
