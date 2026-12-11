// M2-W2：用无头 Edge 检查屏蔽区域编辑器：在截图上点击画多边形、拖动顶点、加时间水印区域、保存。
// → 截图 → 删掉 RTCPeerConnection 后改用 LL-HLS。截图保存到 dev/data/w2m2-shots。
// 用法：EASYEYE_URL=http://192.168.10.78:18802 EASYEYE_PASS=... VCAM=rtsp://127.0.0.1:28554 node dev/m2/w2-check.mjs
import { spawn } from 'node:child_process'
import { mkdirSync, mkdtempSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'

const origin = process.env.EASYEYE_URL || 'http://127.0.0.1:8800'
const user = process.env.EASYEYE_USER || 'admin'
const pass = process.env.EASYEYE_PASS
if (!pass) throw new Error('set EASYEYE_PASS')
const vcam = process.env.VCAM || 'rtsp://127.0.0.1:28554'
const edge = process.env.EDGE || 'C:/Program Files (x86)/Microsoft/Edge/Application/msedge.exe'
const shots = 'dev/data/w2m2-shots'
mkdirSync(shots, { recursive: true })
const port = 9335
const sleep = (ms) => new Promise((r) => setTimeout(r, ms))

const profile = mkdtempSync(join(tmpdir(), 'ee-edge-'))
const browser = spawn(edge, [
  '--headless=new', `--remote-debugging-port=${port}`, `--user-data-dir=${profile}`,
  '--no-first-run', '--autoplay-policy=no-user-gesture-required', '--window-size=1440,900', 'about:blank',
], { stdio: 'ignore' })

async function cdpTarget() {
  for (let i = 0; i < 50; i++) {
    try {
      const list = await (await fetch(`http://127.0.0.1:${port}/json/list`)).json()
      const page = list.find((t) => t.type === 'page')
      if (page) return page.webSocketDebuggerUrl
    } catch {}
    await sleep(200)
  }
  throw new Error('Edge did not start')
}

const ws = new WebSocket(await cdpTarget())
await new Promise((r) => ws.addEventListener('open', r, { once: true }))
let seq = 0
const pending = new Map()
const consoleLines = []
ws.addEventListener('message', (ev) => {
  const msg = JSON.parse(ev.data)
  if (msg.id && pending.has(msg.id)) {
    pending.get(msg.id)(msg)
    pending.delete(msg.id)
  } else if (msg.method === 'Runtime.consoleAPICalled' && ['error', 'warning'].includes(msg.params.type)) {
    consoleLines.push(msg.params.type + ': ' + msg.params.args.map((a) => a.value ?? a.description).join(' '))
  } else if (msg.method === 'Runtime.exceptionThrown') {
    consoleLines.push('exception: ' + msg.params.exceptionDetails.exception?.description)
  }
})
const send = (method, params = {}) =>
  new Promise((resolve, reject) => {
    const id = ++seq
    pending.set(id, (m) => (m.error ? reject(new Error(`${method}: ${m.error.message}`)) : resolve(m.result)))
    ws.send(JSON.stringify({ id, method, params }))
  })
const evaluate = async (expr) => {
  const r = await send('Runtime.evaluate', { expression: expr, returnByValue: true, awaitPromise: true })
  if (r.exceptionDetails) throw new Error(r.exceptionDetails.exception?.description || r.exceptionDetails.text)
  return r.result.value
}
const shot = async (name) => {
  const { data } = await send('Page.captureScreenshot', { format: 'png' })
  writeFileSync(join(shots, name + '.png'), Buffer.from(data, 'base64'))
}
// 等某个条件成立，返回耗时（毫秒）；超时返回 -1
const waitFor = async (expr, ms = 15000) => {
  const t0 = Date.now()
  while (Date.now() - t0 < ms) {
    if (await evaluate(expr).catch(() => false)) return Date.now() - t0
    await sleep(100)
  }
  return -1
}
// 在 Naive UI 的输入框里输入：设置值并触发 input 事件
const typeInto = (sel, value) =>
  evaluate(`(() => { const el = document.querySelector('${sel} input'); el.value = ${JSON.stringify(value)}; el.dispatchEvent(new Event('input', { bubbles: true })); return true })()`)
const click = (sel) => evaluate(`(() => { const el = document.querySelector('${sel}'); if (!el) return false; el.click(); return true })()`)
const states = () => evaluate(`[...document.querySelectorAll('[data-state]')].map(p => p.dataset.state + (p.querySelector('.tag') ? '/hls' : ''))`)
await send('Page.enable')
await send('Runtime.enable')
const out = {}
await send('Page.navigate', { url: origin + '/live' })
await waitFor(`!!document.querySelector('[data-test="username"]')`)
await typeInto('[data-test="username"]', user)
await typeInto('[data-test="password"]', pass)
await click('[data-test="submit"]')
await waitFor(`location.pathname === '/live'`)

// 先用接口添加一台虚拟摄像头
out.add = await evaluate(`fetch('/api/v1/cameras', { method: 'POST', headers: { 'Content-Type': 'application/json', 'X-CSRF-Token': document.cookie.match(/easyeye_csrf=([^;]+)/)[1] },
  body: JSON.stringify({ name: '虚拟 1', mainUrl: '${vcam}/vcam1_main', subUrl: '${vcam}/vcam1_sub' }) }).then(r => r.status)`)
await sleep(8000) // 等拉到流，截图才有画面

await send('Page.navigate', { url: origin + '/cameras' })
await waitFor(`!!document.querySelector('[data-test="masks-1"]')`)
await click('[data-test="masks-1"]')
out.snapshotMs = await waitFor(`(() => { const i = document.querySelector('[data-test="mask-dialog"] img'); return i && i.complete && i.naturalWidth > 0 })()`, 15000)
const box = await evaluate(`(() => { const r = document.querySelector('[data-test="mask-canvas"]').getBoundingClientRect(); return { x: r.left, y: r.top, w: r.width, h: r.height } })()`)
const mouse = async (type, fx, fy) =>
  send('Input.dispatchMouseEvent', { type, x: box.x + box.w * fx, y: box.y + box.h * fy, button: 'left', clickCount: 1 })
const tap = async (fx, fy) => { await mouse('mousePressed', fx, fy); await mouse('mouseReleased', fx, fy); await sleep(150) }
// 画一个三角形：点击三个顶点，再点第一个顶点闭合
await tap(0.6, 0.6)
await tap(0.95, 0.6)
await tap(0.95, 0.95)
await tap(0.6, 0.6)
out.masksAfterDraw = await evaluate(`document.querySelectorAll('[data-test^="mask-"][data-test$="0"], polygon.mask').length`)
// 拖动第二个顶点到 (0.8, 0.4)
await mouse('mousePressed', 0.95, 0.6)
for (const f of [0.9, 0.85, 0.8]) await mouse('mouseMoved', f, 0.6 - (0.95 - f))
await mouse('mouseReleased', 0.8, 0.4)
await sleep(200)
await click('[data-test="mask-timestamp"]')
await sleep(200)
await shot('01-editor')
await click('[data-test="mask-save"]')
await waitFor(`!document.querySelector('[data-test="mask-dialog"]')`, 5000)
await sleep(500)
const cams = await evaluate(`fetch('/api/v1/cameras').then(r => r.json())`)
out.saved = cams[0].motionMasks
out.listLabel = await evaluate(`document.querySelector('[data-test="masks-1"]').textContent.trim()`)
await shot('02-list')
out.console = consoleLines.slice(0, 20)
console.log(JSON.stringify(out, null, 2))
ws.close()
browser.kill()
process.exit(0)
