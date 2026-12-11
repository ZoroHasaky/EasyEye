// M2-W1：用无头 Edge 走一遍添加摄像头向导：局域网发现 → 选择 TP-Link → 读取 ONVIF 码流 → 测试连接 → 保存。
// → 截图 → 删掉 RTCPeerConnection 后改用 LL-HLS。截图保存到 dev/data/w1m2-shots。只用子码流，避免与用户实例争抢主码流连接。
// 用法：EASYEYE_URL=http://192.168.10.78:18802 EASYEYE_PASS=... VCAM=rtsp://127.0.0.1:28554 CAM_HOST=192.168.10.93 CAM_USER=admin CAM_PASS=... node dev/m2/w1-check.mjs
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
const shots = 'dev/data/w1m2-shots'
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
const camHost = process.env.CAM_HOST
const camUser = process.env.CAM_USER || 'admin'
const camPass = process.env.CAM_PASS
if (!camHost || !camPass) throw new Error('set CAM_HOST and CAM_PASS')

await send('Page.enable')
await send('Runtime.enable')
const out = {}
await send('Page.navigate', { url: origin + '/live' })
await waitFor(`!!document.querySelector('[data-test="username"]')`)
await typeInto('[data-test="username"]', user)
await typeInto('[data-test="password"]', pass)
await click('[data-test="submit"]')
await waitFor(`location.pathname === '/live'`)

await send('Page.navigate', { url: origin + '/cameras?add=1' })
out.discoverMs = await waitFor(`!!document.querySelector('[data-test="found"]') || !!document.querySelector('[data-test="camera-dialog"] .n-empty')`, 10000)
out.found = await evaluate(`[...document.querySelectorAll('[data-test="found"] li')].map(li => li.textContent.trim())`)
await shot('01-discover')
await click(`[data-test="found-${camHost}"]`)
await waitFor(`!!document.querySelector('[data-test="onvif-password"] input')`)
await typeInto('[data-test="onvif-username"]', camUser)
await typeInto('[data-test="onvif-password"]', camPass)
const t0 = Date.now()
await click('[data-test="onvif-read"]')
await waitFor(`!!document.querySelector('[data-test="onvif-device"]') || !!document.querySelector('[data-test="onvif-error"]')`)
out.readMs = Date.now() - t0
out.device = await evaluate(`document.querySelector('[data-test="onvif-device"]')?.textContent?.trim() ?? document.querySelector('[data-test="onvif-error"]')?.textContent`)
out.mainChoice = await evaluate(`document.querySelector('[data-test="onvif-main"]')?.textContent?.trim()`)
await shot('02-onvif-read')
// 主码流改选为子码流那一路（704×576），子码流选“不使用”：避免与用户实例争抢摄像头主码流的连接。
// 通过界面上的下拉框选择：点开选择框，再点弹出层中的选项
async function pick(sel, text) {
  await click(`${sel} .n-base-selection`)
  await waitFor(`[...document.querySelectorAll('.n-base-select-option')].some(o => o.textContent.includes(${JSON.stringify(text)}))`, 3000)
  const ok = await evaluate(`(() => { const o = [...document.querySelectorAll('.n-base-select-option')].find(o => o.textContent.includes(${JSON.stringify(text)})); if (!o) return false; o.click(); return true })()`)
  await sleep(300)
  return ok
}
out.pickMain = await pick('[data-test="onvif-main"]', '704')
out.pickSub = await pick('[data-test="onvif-sub"]', '不使用')
out.choice = await evaluate(`[document.querySelector('[data-test="onvif-main"]').textContent.trim(), document.querySelector('[data-test="onvif-sub"]').textContent.trim()]`)
if (!out.pickMain || !out.pickSub || !out.choice[0].includes('704')) {
  console.log(JSON.stringify(out, null, 2))
  throw new Error('could not pick the sub stream; stop before touching the main stream')
}
await click('[data-test="onvif-use"]')
out.probeMs = await waitFor(`!!document.querySelector('[data-test="probe-main"]')`, 20000)
out.probe = await evaluate(`document.querySelector('[data-test="probe-main"]')?.textContent?.trim()`)
await shot('03-probe')
await typeInto('[data-test="name"]', 'TP 子码流')
await click('[data-test="submit"]')
await waitFor(`location.pathname === '/live'`, 10000)
out.afterSave = await evaluate('location.pathname + location.search')
await sleep(3000)
await shot('04-live')
const cams = await evaluate(`fetch('/api/v1/cameras').then(r => r.json())`)
out.saved = cams.map((c) => ({ name: c.name, mainUrl: c.mainUrl, onvifPort: c.onvifPort, brand: c.brand, model: c.model }))
out.console = consoleLines.slice(0, 20)
console.log(JSON.stringify(out, null, 2))
ws.close()
browser.kill()
process.exit(0)
