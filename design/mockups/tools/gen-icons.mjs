// 从 @material-design-icons/svg 的 round 目录生成渲染图用的图标表（assets/icons-material.js）。
// 这套图标与 App 的 res/drawable/ic_*.xml 是同一套（Material Icons 圆角版，Apache-2.0）。
// 用法：node tools/gen-icons.mjs <解压出的 svg 目录> <输出文件>
// 只接受由 <path d> 和 <circle> 组成的 24×24 图标，其他内容一律报错，不写进输出。
import { readdirSync, readFileSync, writeFileSync } from 'node:fs'
import { basename, join } from 'node:path'

const [dir, out] = process.argv.slice(2)
if (!dir || !out) {
  console.error('usage: node gen-icons.mjs <svg dir> <output js>')
  process.exit(2)
}

const SHAPE = '(?:<path d="[A-Za-z0-9 .,-]+"/>|<circle cx="[0-9.]+" cy="[0-9.]+" r="[0-9.]+"/>)'
const SVG = new RegExp(
  `^<svg xmlns="http://www\\.w3\\.org/2000/svg" width="24" height="24" viewBox="0 0 24 24">(${SHAPE}+)</svg>\\s*$`,
)

const icons = {}
const bad = []
for (const file of readdirSync(dir).sort()) {
  if (!file.endsWith('.svg')) continue
  const m = SVG.exec(readFileSync(join(dir, file), 'utf8'))
  if (m) icons[basename(file, '.svg')] = m[1]
  else bad.push(file)
}
if (bad.length) {
  console.error('unexpected svg content: ' + bad.join(', '))
  process.exit(1)
}

const lines = Object.entries(icons).map(([name, body]) => `  ${name}: '${body}',`)
writeFileSync(
  out,
  '// 由 tools/gen-icons.mjs 生成，不要手改。Material Icons 圆角版（Apache-2.0），与 App 的图标是同一套。\n' +
    `window.EE_ICONS = {\n${lines.join('\n')}\n}\n`,
)
console.log(`${lines.length} icons -> ${out}`)
