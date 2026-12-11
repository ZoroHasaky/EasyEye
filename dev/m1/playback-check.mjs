// M1-W3：用无头 Edge 检查回放页和系统状态页（在 web-check.mjs 添加过摄像头、录了一段时间之后运行）。
// 打开回放页 → 自动从当天第一段录像播放 → 点击时间轴跳转 → 4 倍速 → 换摄像头保留时刻 → 播到窗口末尾自动接下一段
// → 系统状态页 → 手机竖屏。截图保存到 dev/data/w3-shots。
// 用法：EASYEYE_URL=http://192.168.10.78:18802 EASYEYE_PASS=... node dev/m1/playback-check.mjs
import { spawn } from 'node:child_process'
import { mkdirSync, mkdtempSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'

const origin = process.env.EASYEYE_URL || 'http://127.0.0.1:8800'
const user = process.env.EASYEYE_USER || 'admin'
const pass = process.env.EASYEYE_PASS
if (!pass) throw new Error('set EASYEYE_PASS')
const edge = process.env.EDGE || 'C:/Program Files (x86)/Microsoft/Edge/Application/msedge.exe'
const shots = 'dev/data/w3-shots'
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
async function clickTimeline(frac) {
  const r = await evaluate(`(() => { const r = document.querySelector('[data-test="timeline"] canvas').getBoundingClientRect(); return { x: r.left, y: r.top, w: r.width } })()`)
  const x = r.x + r.w * frac
  const y = r.y + 40
  await send('Input.dispatchMouseEvent', { type: 'mouseMoved', x, y })
  await send('Input.dispatchMouseEvent', { type: 'mousePressed', x, y, button: 'left', clickCount: 1 })
  await send('Input.dispatchMouseEvent', { type: 'mouseReleased', x, y, button: 'left', clickCount: 1 })
}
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

// 回放页：选第一个摄像头，从当天第一段录像开始
const t0 = Date.now()
await send('Page.navigate', { url: origin + '/playback' })
out.firstFrameMs = await waitFor(playing, 20000)
out.firstFrameFromNavMs = Date.now() - t0
out.url = await evaluate('location.pathname + location.search')
out.dayTitle = await text('[data-test="day-title"]')
out.recorded = await evaluate(`document.querySelector('.tl-sub')?.textContent.trim()`)
out.calendarDays = await evaluate(`[...document.querySelectorAll('[data-test^="day-"].has')].map(e => e.dataset.test.slice(4))`)
out.clockStart = await text('[data-test="clock"]')
await sleep(2000)
await shot('01-playback')

// 时间轴范围：用接口查当天的时间轴，点击第一段录像的 70% 处
const tl = await evaluate(`(async () => {
  const id = location.pathname.split('/').pop()
  const d = new URLSearchParams(location.search).get('date')
  const day = new Date(document.querySelector('[data-test="stamp"]').textContent.slice(0, 10) + 'T00:00:00+08:00')
  const from = day.toISOString(), to = new Date(day.getTime() + 86400000).toISOString()
  const r = await (await fetch('/api/v1/cameras/' + id + '/timeline?from=' + from + '&to=' + to)).json()
  return { from: day.getTime(), recs: r.recordings.map(x => [Date.parse(x.start), Date.parse(x.end)]) }
})()`)
out.timeline = tl.recs.map(([a, b]) => `${new Date(a).toISOString().slice(11, 19)}-${new Date(b).toISOString().slice(11, 19)}`)
const [rs, re] = tl.recs[0]
const target = rs + (re - rs) * 0.7
await clickTimeline((target - tl.from) / 86400000)
const seekT0 = Date.now()
await sleep(300)
out.seekFirstFrameMs = (await waitFor(playing, 15000)) + 300
await sleep(500)
const clockAfterSeek = await text('[data-test="clock"]')
const targetClock = new Date(target + 8 * 3600_000).toISOString().slice(11, 19)
out.seek = { target: targetClock, clock: clockAfterSeek, waitedMs: Date.now() - seekT0 }
await shot('02-seek')

// 4 倍速：10 秒内时钟应前进约 40 秒
await click('[data-test="speed-4"]')
const clockToSec = (c) => c.split(':').reduce((s, x) => s * 60 + Number(x), 0)
const c1 = clockToSec(await text('[data-test="clock"]'))
await sleep(10000)
const c2 = clockToSec(await text('[data-test="clock"]'))
out.speed4 = { advancedSec: c2 - c1, rate: await evaluate(`document.querySelector('[data-test="playback-video"]').playbackRate`) }
await click('[data-test="speed-1"]')

// 暂停 / 继续
await click('[data-test="play"]')
await sleep(500)
out.paused = await evaluate(`document.querySelector('[data-test="playback-video"]').paused`)
await click('[data-test="play"]')
await sleep(800)
out.resumed = !(await evaluate(`document.querySelector('[data-test="playback-video"]').paused`))

// 换摄像头：保留日期和时刻
const before = await text('[data-test="clock"]')
const other = await evaluate(`[...document.querySelectorAll('[data-test^="pb-cam-"]')].find(b => !b.classList.contains('active'))?.dataset.test`)
if (other) {
  await click(`[data-test="${other}"]`)
  await sleep(500)
  out.switchFirstFrameMs = (await waitFor(playing, 15000)) + 500
  out.switchCamera = { before, after: await text('[data-test="clock"]'), url: await evaluate('location.pathname + location.search') }
  await shot('03-switch')
}

// 跳到最后一段录像结束前 6 秒，等它播完：之后没有录像（或正在录像的窗口继续播）
const last = tl.recs.at(-1)
await clickTimeline((last[1] - 6000 - tl.from) / 86400000)
await sleep(12000)
out.atEnd = { status: await text('[data-test="playback-status"]'), clock: await text('[data-test="clock"]') }
await shot('04-end')

// 系统状态页
await send('Page.navigate', { url: origin + '/system' })
await waitFor(`!!document.querySelector('[data-test^="sys-row-"]')`)
await sleep(1500)
out.system = {
  storage: await evaluate(`document.querySelector('[data-test="storage-card"]')?.innerText.replace(/\\s+/g, ' ')`),
  cpu: await evaluate(`document.querySelector('[data-test="cpu-card"]')?.innerText.replace(/\\s+/g, ' ')`),
  memory: await evaluate(`document.querySelector('[data-test="memory-card"]')?.innerText.replace(/\\s+/g, ' ')`),
  uptime: await evaluate(`document.querySelector('[data-test="uptime-card"]')?.innerText.replace(/\\s+/g, ' ')`),
  rows: await evaluate(`[...document.querySelectorAll('[data-test^="sys-row-"]')].map(r => r.innerText.replace(/\\s+/g, ' '))`),
}
await shot('05-system')

// 手机竖屏：回放
await send('Emulation.setDeviceMetricsOverride', { width: 390, height: 844, deviceScaleFactor: 2, mobile: true })
await send('Page.navigate', { url: origin + '/playback' })
await waitFor(playing, 20000)
await sleep(1500)
await shot('06-mobile-playback')
await click('[data-test="day-title"]')
await sleep(500)
out.mobileCalendarShown = await evaluate(`getComputedStyle(document.querySelector('.side')).display !== 'none'`)
await shot('07-mobile-calendar')
await send('Emulation.clearDeviceMetricsOverride')

out.console = consoleLines.slice(0, 20)
console.log(JSON.stringify(out, null, 2))
ws.close()
browser.kill()
process.exit(0)
