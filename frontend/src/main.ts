import { loadPrefs } from './prefs'
import 'katex/dist/katex.min.css'
import './style.css'

// 各模块加载时就会读设置，所以先取回设置再加载界面
loadPrefs().then(() => import('./start'))
