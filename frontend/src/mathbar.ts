import { hasNextSnippetField, nextSnippetField, snippet } from '@codemirror/autocomplete'
import { StateEffect, StateField, type EditorState } from '@codemirror/state'
import { EditorView, keymap, showTooltip, type Tooltip } from '@codemirror/view'
import { h, render } from 'vue'
import MathBar from './components/MathBar.vue'
import { hasHole, mathBlock, nextSlot, toSnippet, type Formula } from './math'

const blockAt = (s: EditorState) => mathBlock(s.doc.toString(), s.selection.main.head)

/** 当前选区是不是用户自己选的。跳到填空处时自动选中的示例不算，插入时直接替换。 */
const byUser = StateField.define<boolean>({
  create: () => false,
  update: (v, tr) => (tr.selection || tr.docChanged ? tr.isUserEvent('select') : v),
})

function pick(view: EditorView, f: Formula) {
  const m = view.state.selection.main, chosen = view.state.field(byUser, false) ? view.state.sliceDoc(m.from, m.to) : ''
  if (!hasHole(f.tex)) {
    // 以字母结尾的命令后面要空一格，否则会和后面的字母连在一起
    view.dispatch(view.state.replaceSelection(f.tex + (/\\[a-zA-Z]+$/.test(f.tex) ? ' ' : '')), { scrollIntoView: true, userEvent: 'input' })
  } else {
    snippet(toSnippet(f.tex))(view, null, m.from, m.to)
    if (chosen.trim()) { // 选中的内容放进第一个空
      view.dispatch(view.state.replaceSelection(chosen), { userEvent: 'input' })
      if (hasNextSnippetField(view.state)) nextSnippetField(view)
    }
  }
  view.focus()
}

/** 光标在数学块里时，在块的下方显示公式面板。 */
export function mathTools(preview: () => boolean) {
  const focused = StateEffect.define<boolean>()
  const create = (view: EditorView) => {
    const dom = document.createElement('div')
    dom.className = 'mathbar'
    // 面板下面放不下时把正文往上滚，但光标所在的行始终留在视野里
    // 要等编辑器量完新高度再滚，否则会被它自己的位置校正抵消
    const reveal = () => requestAnimationFrame(() => requestAnimationFrame(() => view.requestMeasure({
      key: dom,
      read: () => {
        const b = dom.isConnected && blockAt(view.state)
        const end = b && view.coordsAtPos(b.line), caret = view.coordsAtPos(view.state.selection.main.head)
        if (!end || !caret) return 0
        const box = view.scrollDOM.getBoundingClientRect()
        return Math.min(end.bottom + dom.offsetHeight + 14 - box.bottom, caret.top - box.top - 6)
      },
      write: (by) => { if (by > 0) view.scrollDOM.scrollTop += by },
    })))
    const draw = () => render(h(MathBar, { tex: blockAt(view.state)?.tex ?? '', preview: preview(), onPick: (f: Formula) => pick(view, f), onResized: reveal }), dom)
    draw()
    return { dom, resize: false, mount: () => { reveal() }, update: (u: { docChanged: boolean; selectionSet: boolean }) => { if (u.docChanged || u.selectionSet) draw(); if (u.docChanged) reveal() }, destroy: () => render(null, dom) }
  }
  const field = StateField.define<{ on: boolean; tip: Tooltip | null }>({
    create: () => ({ on: false, tip: null }),
    update(v, tr) {
      let on = v.on
      for (const e of tr.effects) if (e.is(focused)) on = e.value
      if (on === v.on && !tr.docChanged && !tr.selection) return v
      const b = on ? blockAt(tr.state) : undefined
      if (!b) return { on, tip: null }
      return { on, tip: v.tip?.pos === b.line ? v.tip : { pos: b.line, above: false, strictSide: true, create } }
    },
    provide: (f) => showTooltip.from(f, (v) => v.tip),
  })
  return [
    field, byUser,
    EditorView.focusChangeEffect.of((_, on) => focused.of(on)),
    keymap.of([{
      key: 'Tab', run: (view) => {
        const b = blockAt(view.state)
        if (!b) return false
        const [from, to] = nextSlot(b.tex, view.state.selection.main.to - b.from)
        view.dispatch({ selection: { anchor: b.from + from, head: b.from + to }, scrollIntoView: true })
        return true
      },
    }]),
  ]
}
