// 界面设置，存在软件的配置文件里。启动时先 loadPrefs，之后同步读取。
import { Prefs, SetPrefs } from '../wailsjs/go/main/App'

const keys = ['theme', 'welcome', 'slim', 'editorMode', 'highlight', 'split', 'closedFolders', 'mathbar', 'mathtab'] // 旧版存过的
let prefs: Record<string, string> = {}
let saving: Promise<unknown> = Promise.resolve()

export async function loadPrefs() {
  try { prefs = (await Prefs()) ?? {} } catch { /* 读不到就用默认值 */ }
  // 旧版存在 WebView 里，搬过来一次
  const old: Record<string, string> = {}
  for (const k of keys) {
    const v = localStorage.getItem(k)
    if (v !== null && !(k in prefs)) old[k] = v
  }
  if (Object.keys(old).length) save(old)
}

function save(p: Record<string, string>) {
  Object.assign(prefs, p)
  saving = saving.then(() => SetPrefs(p)).catch((e) => console.error('保存设置失败', e)) // 排队写，后改的不会被先改的盖掉
}

export const getPref = (key: string): string | null => prefs[key] ?? null
export const setPref = (key: string, value: string) => { if (prefs[key] !== value) save({ [key]: value }) }
/** 退出前等设置写完。 */
export const prefsSaved = () => saving
