// 新手引导的内容。找不到或看不见的目标会自动跳过。
export interface Step { part: 'main' | 'edit'; at: string; title: string; text: string }

export const steps: Step[] = [
  { part: 'main', at: '.list .new', title: '从这里新建笔记', text: '点左边的笔新建一篇空白笔记，快捷键 Ctrl+N。点旁边的小箭头，可以用周报、会议纪要等模板新建。' },
  { part: 'edit', at: '.editor .tools', title: '不用记 Markdown 语法', text: '选中文字，再点按钮就能加粗、高亮、变成列表。“插入”里还有表格、图片和常用公式。写完不用保存，软件会自动存好。' },
  { part: 'edit', at: '.editor .modes', title: '三种看法', text: '“编辑”用来写，“预览”看排好版的样子，“分栏”左边写、右边同时看效果。' },
  { part: 'edit', at: '.editor .meta', title: '归类和打标签', text: '点“放入文件夹”给笔记归类。在“+ 标签”里输入文字后按回车，就加上一个标签，一篇笔记可以有好几个。' },
  { part: 'main', at: '.sidebar .with-add', title: '用文件夹整理', text: '点右边的图标新建文件夹，建好后把笔记直接拖进去。在文件夹上点右键，可以改名或移动。' },
  { part: 'main', at: '.sidebar [title=标签星海]', title: '标签星海', text: '所有标签像星星一样排开，常一起出现的会连上线。点一颗星，就能看到对应的笔记。' },
  { part: 'main', at: '.list .search', title: '搜标题，也搜正文', text: '记得笔记里的几个字就能找到它，多个词用空格隔开。快捷键 Ctrl+F。' },
  { part: 'main', at: '.foot .item', title: '同步到云盘', text: '软件会定时同步。想马上同步，或者从云盘恢复，就点这里。笔记在云盘里是普通文件，可以直接打开。' },
  { part: 'main', at: '.foot .icon', title: '设置在这里', text: '可以换深色或浅色、改同步时间、连接云盘。想再看一遍引导，也在“设置 → 通用”里。' },
]

export interface Box { x: number; y: number; w: number; h: number }
/** 目标在窗口里的范围；工具栏这类自身没有尺寸的元素，按里面的内容算。看不见时返回空。 */
export function locate(at: string): Box | undefined {
  const el = document.querySelector(at)
  if (!el) return
  let all = [el.getBoundingClientRect()]
  if (!all[0].width) all = [...el.children].map((c) => c.getBoundingClientRect()).filter((r) => r.width)
  if (!all.length) return
  const x = Math.min(...all.map((r) => r.left)), y = Math.min(...all.map((r) => r.top))
  return { x, y, w: Math.max(...all.map((r) => r.right)) - x, h: Math.max(...all.map((r) => r.bottom)) - y }
}
export type Side = 'bottom' | 'top' | 'right' | 'left'
/** 气泡放在目标的哪一边：依次试下、右、上、左，放得下就用；arrow 是箭头在那条边上的位置。 */
export function place(t: Box, bw: number, bh: number, vw: number, vh: number, gap = 14, edge = 12): { side: Side; x: number; y: number; arrow: number } {
  const clamp = (v: number, max: number) => Math.max(edge, Math.min(v, max - edge))
  const fits: [Side, boolean][] = [['bottom', t.y + t.h + gap + bh + edge <= vh], ['right', t.x + t.w + gap + bw + edge <= vw], ['top', t.y - gap - bh >= edge], ['left', t.x - gap - bw >= edge]]
  const side = fits.find(([, ok]) => ok)?.[0] ?? 'bottom'
  const cx = t.x + t.w / 2, cy = t.y + t.h / 2, flat = side === 'bottom' || side === 'top'
  const x = flat ? clamp(cx - bw / 2, vw - bw) : side === 'right' ? t.x + t.w + gap : t.x - gap - bw
  const y = flat ? (side === 'bottom' ? Math.min(t.y + t.h + gap, vh - bh - edge) : t.y - gap - bh) : clamp(cy - bh / 2, vh - bh)
  const at = flat ? cx - x : cy - y, len = flat ? bw : bh
  return { side, x, y, arrow: Math.max(22, Math.min(at, len - 22)) }
}
