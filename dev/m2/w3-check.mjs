// M2-W3：时间轴增强检查：三档缩放、放大后拖动平移、移动片段色块、上一个 / 下一个移动。
// 截图保存到 dev/data/w3m2-shots。需要一台已录像几分钟、有移动片段的摄像头（fn 上的 vcam1）。
// 用法：EASYEYE_URL=http://192.168.10.78:18802 EASYEYE_PASS=... node dev/m2/w3-check.mjs
import { spawn } from 'node:child_process'
import { mkdirSync, mkdtempSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'

const origin = process.env.EASYEYE_URL || 'http://127.0.0.1:8800'
const user = process.env.EASYEYE_USER || 'admin'
const pass = process.env.EASYEYE_PASS
if (!pass) throw new Error('set EASYEYE_PASS')
const edge = process.env.EDGE || 'C:/Program Files (x86)/Microsoft/Edge/Application/msedge.exe'
const shots = 'dev/data/w3m2-shots'
mkdirSync(shots, { recursive: true })
const port = 9336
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
const waitFor = async (expr, ms = 15000) => {
  const t0 = Date.now()
  while (Date.now() - t0 < ms) {
    if (await evaluate(expr).catch(() => false)) return Date.now() - t0
    await sleep(100)
  }
  return -1
}
const typeInto = (sel, value) =>
  evaluate(`(() => { const el = document.querySelector('${sel} input'); el.value = ${JSON.stringify(value)}; el.dispatchEvent(new Event('input', { bubbles: true })); return true })()`)
const click = (sel) => evaluate(`(() => { const el = document.querySelector('${sel}'); if (!el) return false; el.click(); return true })()`)
const text = (sel) => evaluate(`document.querySelector('${sel}')?.textContent.trim() ?? ''`)
// 在时间轴上按比例位置点击（真实的鼠标事件，经过 pointerdown/pointerup）
const timelineState = `(() => { const t = document.querySelector('[data-test="timeline"]'); return { zoom: t.dataset.zoom, viewStart: Number(t.dataset.viewStart) } })()`
const canvasBox = `(() => { const r = document.querySelector('[data-test="timeline"] canvas').getBoundingClientRect(); return { x: r.left, y: r.top, w: r.width } })()`
const playing = `(() => { const v = document.querySelector('[data-test="playback-video"]'); return !!v && !v.paused && v.readyState >= 3 && v.currentTime > 0 })()`

await send('Page.enable')
await send('Runtime.enable')
const out = {}
await send('Page.navigate', { url: origin + '/login' })
await waitFor(`!!document.querySelector('[data-test="username"]')`)
await typeInto('[data-test="username"]', user)
await typeInto('[data-test="password"]', pass)
await click('[data-test="submit"]')
await waitFor(`location.pathname === '/live'`)

await send('Page.navigate', { url: origin + '/playback' })
out.firstFrameMs = await waitFor(playing, 20000)
// 时间轴上的移动片段
out.motion = await evaluate(`(async () => {
  const id = location.pathname.split('/').pop()
  const now = Date.now(), from = new Date(now - 3600_000).toISOString(), to = new Date(now + 60_000).toISOString()
  const r = await (await fetch('/api/v1/cameras/' + id + '/timeline?from=' + from + '&to=' + to)).json()
  return r.motionEvents.map(m => ({ start: m.start.slice(11, 19), end: m.end.slice(11, 19), peak: Math.round(m.peak * 1000) / 1000, ongoing: m.ongoing }))
})()`)
out.legend = await evaluate(`document.querySelector('.legend')?.textContent.replace(/\s+/g, ' ').trim()`)
await shot('01-24h')

// 1 小时档：以播放时刻为中心
await click('[data-test="zoom-1h"]')
await sleep(300)
out.zoom1h = await evaluate(timelineState)
await shot('02-1h')
// 10 分钟档，再向左拖动 1/4 屏（向后平移 2.5 分钟）
await click('[data-test="zoom-10m"]')
await sleep(300)
const before = await evaluate(timelineState)
const b = await evaluate(canvasBox)
const y = b.y + 40
await send('Input.dispatchMouseEvent', { type: 'mousePressed', x: b.x + b.w * 0.75, y, button: 'left', clickCount: 1 })
for (const f of [0.7, 0.6, 0.5]) await send('Input.dispatchMouseEvent', { type: 'mouseMoved', x: b.x + b.w * f, y, buttons: 1 })
await send('Input.dispatchMouseEvent', { type: 'mouseReleased', x: b.x + b.w * 0.5, y, button: 'left', clickCount: 1 })
await sleep(300)
const after = await evaluate(timelineState)
out.pan10m = { zoom: after.zoom, movedSeconds: Math.round((after.viewStart - before.viewStart) / 1000) }
await shot('03-10m-panned')
// 滚轮缩小两次回到 24 小时档
for (let i = 0; i < 2; i++) await send('Input.dispatchMouseEvent', { type: 'mouseWheel', x: b.x + b.w / 2, y, deltaX: 0, deltaY: 120 })
await sleep(300)
out.wheelBack = (await evaluate(timelineState)).zoom

// 上一个 / 下一个移动
out.prevLabel = await text('[data-test="prev-seg"]')
const clock0 = await text('[data-test="clock"]')
await click('[data-test="prev-seg"]')
await sleep(1500)
out.prevJump = { from: clock0, to: await text('[data-test="clock"]') }
await click('[data-test="prev-seg"]')
await sleep(1500)
const clock1 = await text('[data-test="clock"]')
await click('[data-test="next-seg"]')
await sleep(1500)
out.nextJump = { from: clock1, to: await text('[data-test="clock"]') }
await shot('04-after-jumps')

out.console = consoleLines.slice(0, 20)
console.log(JSON.stringify(out, null, 2))
ws.close()
browser.kill()
process.exit(0)
