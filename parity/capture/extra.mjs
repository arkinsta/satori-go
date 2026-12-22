// Fixtures that Satori's own tests lack: Tailwind classes, realistic cards, and
// random trees (seeded, so they're always the same).
import { readFileSync } from 'node:fs'
import { join } from 'node:path'
import { satori, setCurrentTest } from './recorder.mjs'

const assets = join(process.env.SATORI_DIR, 'test/assets')
const font = (file, name, weight) => ({ name, weight, style: 'normal', data: readFileSync(join(assets, file)) })
const geist = [font('Geist-Regular.ttf', 'Geist', 400), font('Geist-Bold.ttf', 'Geist', 700)]
const roboto = [font('Roboto-Regular.ttf', 'Roboto', 400), font('Roboto-Bold.ttf', 'Roboto', 700)]
const h = (type, props, ...children) => ({
  type,
  props: { ...props, ...(children.length && { children: children.length === 1 ? children[0] : children }) },
})
const record = async (name, element, options) => {
  setCurrentTest(name)
  try {
    await satori(element, options)
  } catch (error) {
    console.log(name, '->', String(error.message).slice(0, 120))
  }
}

// The user-facing example of the README of Satori.
await record('extra > hello', h('div', { style: { color: 'black' } }, 'hello, world'), { width: 600, height: 400, fonts: [roboto[0]] })

for (const file of ['og-card', 'pricing', 'tailwind']) {
  const element = JSON.parse(readFileSync(join(process.env.EXAMPLES_DIR, file + '.json'), 'utf8'))
  await record(`extra > example ${file}`, element, { width: 1200, height: 630, fonts: geist })
}

const classes = `
p-4|px-2 py-6|pt-1 pb-2 pl-3 pr-4|p-[13px]|m-4|mx-auto w-10|-mt-2 ml-3|m-[5%]|w-1/2 h-10|w-full h-full|w-[50px] h-[20px]
min-w-[60px] min-h-[30px]|max-w-xs max-h-20|size-10|aspect-square w-10|aspect-video w-20|inset-0 absolute|absolute top-2 right-3
absolute -bottom-1 left-1/2|relative top-1|flex flex-row gap-2|flex flex-col gap-x-4 gap-y-1|flex flex-row-reverse|flex-wrap|flex-1
grow shrink-0|basis-1/2|items-center justify-between|items-end justify-around|items-baseline justify-evenly|self-end|content-center|hidden
text-xs|text-sm|text-base|text-lg|text-xl|text-2xl|text-4xl|text-[17px]|text-red-500|text-blue-600/50|text-[#ff00aa]|text-white bg-black
text-center|text-right|text-justify|font-bold|font-light|font-black|italic|underline|line-through|no-underline|uppercase|lowercase|capitalize
leading-none|leading-6|leading-relaxed|leading-[3]|tracking-tight|tracking-widest|tracking-[0.2em]|truncate|line-clamp-1|line-clamp-2
whitespace-nowrap|whitespace-pre|break-all|break-words|bg-red-500|bg-slate-900/75|bg-[#123456]|bg-[rgb(1,2,3)]|bg-transparent
bg-gradient-to-r from-red-500 to-blue-500|bg-gradient-to-br from-indigo-500 via-purple-500 to-pink-500|bg-opacity-50 bg-green-500
border|border-2 border-red-500|border-t-4 border-green-300|border-dashed border-2|border-dotted border-4|border-x-2|border-[3px]
rounded|rounded-lg|rounded-full|rounded-t-xl|rounded-tl-3xl|rounded-[7px]|shadow|shadow-sm|shadow-md|shadow-lg|shadow-xl|shadow-2xl|shadow-none
opacity-50|opacity-[.33]|overflow-hidden|overflow-visible|z-10|rotate-45|-rotate-12|scale-50|translate-x-4 translate-y-2|skew-x-6|origin-top-left rotate-12
scale-x-75|blur-sm|brightness-50|grayscale|mix-blend-multiply|underline decoration-red-500 decoration-2|underline underline-offset-4
sm:text-red-500|md:p-10|lg:hidden|dark:bg-black|hover:bg-red-500|not-a-class|p-4 p-8|object-cover|box-border|box-content|static|divide-x|space-x-4
text-gray-50|text-zinc-400|text-amber-300|text-emerald-700|text-sky-200|text-fuchsia-900|text-rose-100|text-current|bg-inherit|font-sans|font-mono
ring|ring-2 ring-blue-500|outline|outline-none|select-none|cursor-pointer|text-ellipsis overflow-hidden|text-wrap|text-balance|text-pretty
grid grid-cols-2 gap-2|col-span-2|bg-cover|bg-center|bg-no-repeat|clip-path-none|backdrop-blur|order-1|float-right|inline|inline-flex|block|table`
for (const tw of classes.trim().split(/[|\n]/)) {
  await record(
    `extra > tailwind > ${tw}`,
    h('div', { style: { display: 'flex', flexDirection: 'column', width: '100%', height: '100%', background: '#eee' } },
      h('div', { tw }, h('span', { tw: 'text-inherit' }, 'The quick brown fox'), h('div', { tw: 'w-6 h-6 bg-blue-300' })),
      h('p', {}, 'after')),
    { width: 200, height: 160, fonts: geist })
}

// Random trees. SEED and COUNT make others.
let seed = Number(process.env.SEED ?? 1)
const random = () => {
  seed = (Math.imul(seed, 1103515245) + 12345) & 0x7fffffff
  return ((seed >>> 8) & 0xffff) / 0x10000
}
const pick = (list) => list[Math.floor(random() * list.length)]
const maybe = (p, props) => (random() < p ? props() : {})
const px = (max) => Math.round(random() * max)
const color = () => pick(['red', '#1d4ed8', 'rgba(0,128,0,.5)', 'hsl(280 80% 60%)', 'oklch(0.7 0.15 80)', 'white', '#111827', '#f59e0b80'])
const size = () => pick([px(120), px(60), `${10 + px(90)}%`, 'auto', `${1 + px(5)}em`, `calc(${px(50)}% + ${px(20)}px)`])
const gradient = () => pick([
  () => `linear-gradient(${px(360)}deg, ${color()}, ${color()} ${px(100)}%, ${color()})`,
  () => `radial-gradient(${pick(['circle', 'ellipse'])} at ${px(100)}% ${px(100)}%, ${color()}, ${color()})`,
  () => `repeating-linear-gradient(${px(90)}deg, ${color()} 0 ${1 + px(8)}px, ${color()} 0 ${10 + px(8)}px)`,
  () => `conic-gradient(from ${px(360)}deg, ${color()}, ${color()})`,
])()
const words = 'the quick brown fox jumps over a lazy dog — naïve façade, “quotes” & 42% supercalifragilistic AVATAR To fi ffl'.split(' ')
const text = () => Array.from({ length: 1 + px(9) }, () => pick(words)).join(' ')
const style = () => ({
  display: pick(['flex', 'flex', 'flex', 'block', 'grid', 'inline-block']),
  ...maybe(0.5, () => ({ width: size() })),
  ...maybe(0.4, () => ({ height: size() })),
  ...maybe(0.4, () => ({ flexDirection: pick(['row', 'column', 'row-reverse', 'column-reverse']) })),
  ...maybe(0.3, () => ({ flexWrap: 'wrap' })),
  ...maybe(0.3, () => ({ alignItems: pick(['center', 'flex-start', 'flex-end', 'baseline', 'stretch']) })),
  ...maybe(0.3, () => ({ justifyContent: pick(['center', 'space-between', 'space-around', 'flex-end', 'space-evenly']) })),
  ...maybe(0.3, () => ({ gap: px(12) })),
  ...maybe(0.4, () => ({ padding: pick([px(16), `${px(10)}px ${px(20)}px`, '5%']) })),
  ...maybe(0.3, () => ({ margin: pick([px(12), `${px(9)}px auto`, `-${px(6)}px 0 0 ${px(9)}px`]) })),
  ...maybe(0.4, () => ({ backgroundColor: color() })),
  ...maybe(0.25, () => ({ backgroundImage: gradient() })),
  ...maybe(0.1, () => ({ backgroundSize: `${5 + px(30)}px ${5 + px(30)}px` })),
  ...maybe(0.3, () => ({ border: `${1 + px(5)}px ${pick(['solid', 'dashed', 'dotted', 'double', 'inset'])} ${color()}` })),
  ...maybe(0.1, () => ({ borderBottomWidth: px(9) })),
  ...maybe(0.3, () => ({ borderRadius: pick([px(30), '50%', `${px(20)}px ${px(9)}px`, `${px(40)}px / ${px(20)}px`]) })),
  ...maybe(0.15, () => ({ boxShadow: `${pick(['', 'inset '])}${px(8)}px ${px(8)}px ${px(12)}px ${px(4)}px ${color()}` })),
  ...maybe(0.15, () => ({ overflow: 'hidden' })),
  ...maybe(0.15, () => ({ opacity: random().toFixed(2) })),
  ...maybe(0.12, () => ({ transform: pick([`rotate(${px(90)}deg)`, `scale(${(0.5 + random()).toFixed(2)})`, `translate(${px(20)}px, -${px(30)}%) skewX(${px(20)}deg)`]) })),
  ...maybe(0.08, () => ({ position: 'absolute', top: px(40), left: size() })),
  ...maybe(0.06, () => ({ filter: pick(['blur(2px)', 'grayscale(1)', 'brightness(.5) contrast(1.2)', 'hue-rotate(90deg)']) })),
  ...maybe(0.05, () => ({ clipPath: pick(['circle(40%)', 'polygon(0 0, 100% 0, 50% 100%)', 'inset(5px 10px round 4px)']) })),
  ...maybe(0.04, () => ({ maskImage: 'linear-gradient(to right, black, transparent)' })),
  ...maybe(0.35, () => ({ fontSize: 8 + px(28) })),
  ...maybe(0.25, () => ({ color: color() })),
  ...maybe(0.15, () => ({ fontWeight: pick([400, 700, 'bold', 600]) })),
  ...maybe(0.15, () => ({ lineHeight: pick([1, 1.5, '20px', 'normal']) })),
  ...maybe(0.15, () => ({ letterSpacing: pick([1, -0.5, '.1em']) })),
  ...maybe(0.2, () => ({ textAlign: pick(['center', 'right', 'justify']) })),
  ...maybe(0.15, () => ({ textDecoration: pick(['underline', 'line-through', 'underline dashed red', 'overline']) })),
  ...maybe(0.1, () => ({ textShadow: `${px(4)}px ${px(4)}px ${px(4)}px ${color()}` })),
  ...maybe(0.1, () => ({ whiteSpace: pick(['nowrap', 'pre', 'pre-wrap', 'pre-line']) })),
  ...maybe(0.1, () => ({ wordBreak: pick(['break-all', 'break-word', 'keep-all']) })),
  ...maybe(0.08, () => ({ lineClamp: 1 + px(2) })),
  ...maybe(0.08, () => ({ textTransform: pick(['uppercase', 'capitalize']) })),
  ...maybe(0.06, () => ({ textWrap: pick(['balance', 'pretty']) })),
})
const tree = (depth) => {
  const count = depth === 0 ? 0 : 1 + px(3)
  const children = Array.from({ length: count }, () => (random() < 0.35 ? text() : tree(depth - 1)))
  if (count === 0 && random() < 0.7) children.push(text())
  return h(pick(['div', 'div', 'span', 'p', 'h2']), { style: style() }, ...children)
}
for (let i = 0; i < Number(process.env.COUNT ?? 400); i++) {
  await record(`extra > random > ${i}`, tree(1 + (i % 3)), { width: 300, height: 200, fonts: i % 2 ? geist : roboto })
}
