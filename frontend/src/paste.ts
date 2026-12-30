import TurndownService from 'turndown'
// @ts-expect-error 没有类型声明
import { gfm } from 'turndown-plugin-gfm'

const td = new TurndownService({ headingStyle: 'atx', hr: '---', bulletListMarker: '-', codeBlockStyle: 'fenced', emDelimiter: '*' })
td.use(gfm)
td.addRule('item', {
  filter: 'li',
  replacement: (text, node) => {
    const list = node.parentNode as HTMLElement
    const mark = list.nodeName === 'OL' ? `${Number(list.getAttribute('start') || 1) + [...list.children].indexOf(node as HTMLElement)}. ` : '- '
    return mark + text.trim().replace(/\n/g, '\n' + ' '.repeat(mark.length)) + (node.nextSibling ? '\n' : '')
  },
})
td.addRule('strike', { filter: ['del', 's'], replacement: (t) => `~~${t}~~` })
td.addRule('mark', { filter: 'mark', replacement: (t) => `==${t}==` })
td.remove(['script', 'style', 'title', 'noscript'])

/** 把网页、Word 等复制来的富文本转成 Markdown；没有值得保留的格式时返回空。 */
export function fromHtml(data: DataTransfer | null) {
  const html = data?.getData('text/html')
  if (!html || data!.types.includes('vscode-editor-data')) return ''
  return convert(html)
}
export function convert(html: string) {
  const doc = new DOMParser().parseFromString(html, 'text/html')
  // Google 文档等会用不加粗的 <b> 包住全文
  for (const b of doc.querySelectorAll<HTMLElement>('b, strong')) if (/^(normal|400)$/.test(b.style.fontWeight)) b.replaceWith(...b.childNodes)
  if (!doc.body.querySelector('a[href],b,strong,em,i,del,s,mark,h1,h2,h3,h4,h5,h6,li,table,img,code,pre,blockquote,hr')) return ''
  return td.turndown(doc.body).trim()
}
