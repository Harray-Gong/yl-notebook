// 数学块的公式面板用到的数据和纯函数。
// 模板里 ‹序号:示例› 是要填的空，插入后按 Tab 依次跳转。
/** show 是按钮上的样子，公式太长放不下时才需要。 */
export interface Formula { name: string; tex: string; show?: string }

const r = String.raw
const f = (name: string, tex: string, show?: string): Formula => ({ name, tex, show })
const symbols = (text: string) => text.trim().split(/\s*\n\s*/).map((l) => { const i = l.indexOf(' '); return f(l.slice(i + 1), l.slice(0, i)) })

export const formulas: { name: string; wide?: boolean; items: Formula[] }[] = [
  {
    name: '常用', items: [
      f('分数', r`\frac{‹1:a›}{‹2:b›}`), f('上标（次方）', r`‹1:x›^{‹2:2›}`), f('下标', r`‹1:x›_{‹2:i›}`), f('根号', r`\sqrt{‹1:x›}`), f('n 次根号', r`\sqrt[‹1:n›]{‹2:x›}`),
      f('括号（自动变高）', r`\left( ‹1:x› \right)`), f('绝对值', r`\left| ‹1:x› \right|`), f('平均值', r`\bar{‹1:x›}`), f('向量', r`\vec{‹1:a›}`), f('对数', r`\log_{‹1:2›} ‹2:x›`),
      f('求和', r`\sum_{‹1:i=1›}^{‹2:n›} ‹3:x_i›`), f('连乘', r`\prod_{‹1:i=1›}^{‹2:n›} ‹3:x_i›`), f('积分', r`\int_{‹1:a›}^{‹2:b›} ‹3:f(x)› \, dx`, r`\int_a^b x`), f('极限', r`\lim_{‹1:x \to 0›} ‹2:f(x)›`, r`\lim_{x \to 0}`), f('导数', r`\frac{d‹1:y›}{d‹2:x›}`),
      f('文字', r`\text{‹1:文字›}`),
    ],
  },
  {
    name: '符号', items: symbols(r`
      \times 乘号
      \div 除号
      \cdot 点乘
      \pm 正负号
      \le 小于等于
      \ge 大于等于
      \ne 不等于
      \approx 约等于
      \equiv 恒等于
      \propto 正比于
      \infty 无穷大
      \to 趋向
      \Rightarrow 推出
      \Leftrightarrow 等价
      \in 属于
      \notin 不属于
      \subset 包含于
      \cup 并集
      \cap 交集
      \emptyset 空集
      \forall 任意
      \exists 存在
      \partial 偏导
      \nabla 梯度
      \angle 角
      \perp 垂直
      \parallel 平行
      ^\circ 度
      \% 百分号
      \cdots 省略号`),
  },
  {
    name: '希腊字母', items: symbols(r`
      \alpha 阿尔法
      \beta 贝塔
      \gamma 伽马
      \delta 德尔塔
      \epsilon 艾普西隆
      \theta 西塔
      \lambda 兰姆达
      \mu 缪
      \pi 派
      \rho 柔
      \sigma 西格玛
      \tau 陶
      \varphi 斐
      \chi 卡方
      \omega 欧米伽
      \Gamma 大写伽马
      \Delta 大写德尔塔
      \Theta 大写西塔
      \Sigma 大写西格玛
      \Phi 大写斐
      \Omega 大写欧米伽`),
  },
  {
    name: '多行', wide: true, items: [
      f('方程组', '\\begin{cases}\n‹1:x + y = 3› \\\\\n‹2:x - y = 1›\n\\end{cases}'),
      f('分段函数', '‹1:f(x)› = \\begin{cases}\n‹2:x› & ‹3:x \\ge 0› \\\\\n‹4:-x› & ‹5:x < 0›\n\\end{cases}'),
      f('矩阵', '\\begin{pmatrix}\n‹1:a› & ‹2:b› \\\\\n‹3:c› & ‹4:d›\n\\end{pmatrix}'),
      f('行列式', '\\begin{vmatrix}\n‹1:a› & ‹2:b› \\\\\n‹3:c› & ‹4:d›\n\\end{vmatrix}'),
      f('多步推导（等号对齐）', '\\begin{aligned}\n‹1:y› &= ‹2:2(x + 1)› \\\\\n&= ‹3:2x + 2›\n\\end{aligned}'),
    ],
  },
  {
    name: '现成公式', wide: true, items: [
      f('增长率', r`\text{增长率} = \frac{\text{‹1:本期›} - \text{‹2:上期›}}{\text{‹3:上期›}} \times 100\%`),
      f('完成率', r`\text{完成率} = \frac{\text{‹1:实际›}}{\text{‹2:计划›}} \times 100\%`),
      f('加权平均', r`\bar{x} = \frac{\sum_{i=1}^{n} w_i x_i}{\sum_{i=1}^{n} w_i}`),
      f('平均值', r`\bar{x} = \frac{1}{n} \sum_{i=1}^{n} x_i`),
      f('标准差', r`\sigma = \sqrt{\frac{1}{n} \sum_{i=1}^{n} (x_i - \bar{x})^2}`),
      f('复利', r`A = P \left( 1 + \frac{r}{n} \right)^{nt}`),
      f('一元二次方程求根', r`x = \frac{-b \pm \sqrt{b^2 - 4ac}}{2a}`),
      f('勾股定理', r`a^2 + b^2 = c^2`),
      f('圆的面积', r`S = \pi r^2`),
      f('贝叶斯公式', r`P(A \mid B) = \frac{P(B \mid A) \, P(A)}{P(B)}`),
    ],
  },
]

const hole = /‹(\d+):([^›]*)›/g
/** 去掉填空标记，得到可以直接显示的公式。 */
export const plain = (tex: string) => tex.replace(hole, '$2')
export const hasHole = (tex: string) => tex.search(hole) >= 0
/** 汉字比西文字母高，KaTeX 不知道，会贴住分数线。排版前给 \text 里的中文垫一个看不见的支撑，不改动笔记内容。 */
export const roomy = (tex: string) => tex.replace(/\\text\{([^{}\\]*[\u2e80-\u9fff\uff00-\uffef][^{}\\]*)\}/g, String.raw`\text{\rule[-0.28em]{0em}{1.24em}$1}`)
/** 转成编辑器的片段写法。示例里不能有花括号。 */
export const toSnippet = (tex: string) => tex.replace(hole, (_, n, text) => '${' + n + ':' + text + '}')

export interface MathBlock { from: number; to: number; line: number; tex: string }
/** 光标所在的数学块：from、to 是两个 $$ 之间的范围，line 是结尾那一行的开头。代码块里的不算。 */
export function mathBlock(doc: string, pos: number): MathBlock | undefined {
  let at = 0, code = '', open = -1
  for (const line of doc.split('\n')) {
    const text = line.trim(), start = at
    at += line.length + 1
    if (open >= 0) {
      if (!text.endsWith('$$')) continue
      const to = start + line.lastIndexOf('$$')
      if (pos >= open && pos <= to) return { from: open, to, line: start, tex: doc.slice(open, to) }
      open = -1
    } else if (code) {
      if (text.startsWith(code) && !text.replaceAll(code[0], '')) code = ''
    } else if (/^(`{3,}|~{3,})/.test(text)) code = /^(`+|~+)/.exec(text)![0]
    else if (text.startsWith('$$')) {
      const from = start + line.indexOf('$$') + 2
      if (text.length > 4 && text.endsWith('$$')) {
        const to = start + line.lastIndexOf('$$')
        if (pos >= from && pos <= to) return { from, to, line: start, tex: doc.slice(from, to) }
      } else if (!text.slice(2).includes('$$')) open = from
    }
    if (open < 0 && start > pos) return
  }
}

/** 按 Tab 时要去的位置：下一个花括号里的内容，没有就到公式末尾。 */
export function nextSlot(tex: string, at: number): [number, number] {
  const a = tex.indexOf('{', at)
  const end = tex.trimEnd().length
  if (a < 0 || /\\(begin|end)$/.test(tex.slice(0, a))) return [Math.max(at, end), Math.max(at, end)]
  let depth = 0
  for (let i = a; i < tex.length; i++) {
    if (tex[i] === '{') depth++
    else if (tex[i] === '}' && !--depth) return [a + 1, i]
  }
  return [a + 1, a + 1]
}
