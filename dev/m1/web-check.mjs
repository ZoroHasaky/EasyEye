// M1-W2：用无头 Edge 走一遍 Web 页面：登录 → 在摄像头页添加摄像头（测试连接）→ 宫格（WebRTC）→ 单画面 → 码流切换
// → 截图 → 删掉 RTCPeerConnection 后改用 LL-HLS。每一步截图保存到 dev/data/w2-shots。
// 用法：EASYEYE_URL=http://192.168.10.78:18802 EASYEYE_PASS=... VCAM=rtsp://127.0.0.1:28554 node dev/m1/web-check.mjs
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
const shots = 'dev/data/w2-shots'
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
// 在页面中记录每个播放器的状态变化（相对页面打开的毫秒数）
await send('Page.addScriptToEvaluateOnNewDocument', { source: `
  window.__log = []
  new MutationObserver((ms) => { for (const m of ms) if (m.attributeName === 'data-state') {
    const el = m.target; const name = el.querySelector('.cam-name')?.textContent
    window.__log.push(Math.round(performance.now()) + ' ' + name + ' ' + el.dataset.state + (el.querySelector('.tag') ? '/hls' : ''))
  } }).observe(document, { subtree: true, attributes: true, attributeFilter: ['data-state'] })
` })
const out = {}

// 登录
await send('Page.navigate', { url: origin + '/live' })
await waitFor(`!!document.querySelector('[data-test="username"]')`)
await typeInto('[data-test="username"]', user)
await typeInto('[data-test="password"]', pass)
await click('[data-test="submit"]')
await waitFor(`location.pathname === '/live'`)
out.afterLogin = await evaluate('location.pathname')
await sleep(800)
await shot('01-empty')

// 添加两台摄像头：一台有子码流，一台只有主码流
async function addCamera(name, main, sub) {
  await send('Page.navigate', { url: origin + '/cameras?add=1' })
  await waitFor(`!!document.querySelector('[data-test="main-url"] input')`)
  await typeInto('[data-test="main-url"]', main)
  if (sub) await typeInto('[data-test="sub-url"]', sub)
  const t0 = Date.now()
  await click('[data-test="next"]')
  const ok = await waitFor(`!!document.querySelector('[data-test="name"] input')`, 20000)
  const probe = await evaluate(`[...document.querySelectorAll('[data-test^="probe-"]')].map(e => e.textContent.trim()).join(' | ')`)
  const hints = await evaluate(`document.querySelector('[data-test="hints"]')?.textContent.trim() ?? ''`)
  await shot(`02-probe-${name}`)
  if (ok < 0) return { probe, error: await evaluate(`document.querySelector('[data-test="error"]')?.textContent ?? ''`) }
  await typeInto('[data-test="name"]', name)
  await click('[data-test="submit"]')
  await waitFor(`location.pathname === '/live' && location.search.includes('camera=')`)
  return { probeMs: Date.now() - t0, probe, hints }
}
out.add1 = await addCamera('客厅', `${vcam}/vcam1_main`, `${vcam}/vcam1_sub`)
out.afterAdd = await evaluate('location.pathname + location.search')
// 添加后进入单画面：主码流
out.singleFirstFrameMs = await waitFor(`document.querySelector('[data-state]')?.dataset.state === 'playing'`, 20000)
await sleep(1500)
out.singleLog = await evaluate('window.__log')
out.singleVideo = await evaluate(`(() => { const v = document.querySelector('video'); return v.videoWidth + 'x' + v.videoHeight })()`)
await shot('03-single-main')
out.add2 = await addCamera('门口', `${vcam}/vcam2_main`)
// 一个错误的地址：显示中文原因
await send('Page.navigate', { url: origin + '/cameras?add=1' })
await waitFor(`!!document.querySelector('[data-test="main-url"] input')`)
await typeInto('[data-test="main-url"]', `${vcam}/nope`)
await click('[data-test="next"]')
await waitFor(`!!document.querySelector('[data-test="probe-main"]')`, 20000)
out.badProbe = await evaluate(`document.querySelector('[data-test="probe-main"]').textContent.trim()`)
await shot('04-probe-bad')

// 摄像头列表
await send('Page.navigate', { url: origin + '/cameras' })
await waitFor(`document.querySelectorAll('[data-test^="row-"]').length === 2`)
await sleep(2500)
out.rows = await evaluate(`[...document.querySelectorAll('[data-test^="row-"]')].map(r => r.innerText.replace(/\\s+/g, ' ').trim())`)
await shot('05-cameras')

// 宫格：子码流 WebRTC
await send('Page.navigate', { url: origin + '/live' })
out.gridFirstFrameMs = await waitFor(`[...document.querySelectorAll('[data-state]')].length === 2 && [...document.querySelectorAll('[data-state]')].every(p => p.dataset.state === 'playing')`, 20000)
await sleep(1500)
out.gridStates = await states()
out.gridLog = await evaluate('window.__log')
out.gridVideos = await evaluate(`[...document.querySelectorAll('video')].map(v => v.videoWidth + 'x' + v.videoHeight)`)
await shot('06-grid')

// 双击进入单画面，切换到流畅
await evaluate(`document.querySelector('[data-test^="tile-"]').dispatchEvent(new MouseEvent('dblclick', { bubbles: true }))`)
await waitFor(`!!document.querySelector('[data-test="stream-sub"]')`)
await click('[data-test="stream-sub"]')
out.subSwitchMs = await waitFor(`(() => { const v = document.querySelector('video'); return document.querySelector('[data-state]').dataset.state === 'playing' && v.videoWidth > 0 && v.videoWidth <= 704 })()`, 15000)
out.subVideo = await evaluate(`(() => { const v = document.querySelector('video'); return v.videoWidth + 'x' + v.videoHeight })()`)
out.subNoAudioHint = await evaluate(`document.querySelector('[data-test="sub-no-audio"]')?.textContent ?? ''`)
await shot('07-single-sub')

// 截图：拦截下载，检查文件名和 PNG 内容
// CSP 的 connect-src 不含 blob:，不能 fetch 下载地址，改为记下传给 createObjectURL 的 Blob
out.screenshot = await evaluate(`(async () => {
  const origClick = HTMLAnchorElement.prototype.click
  const origURL = URL.createObjectURL
  let blob, name
  URL.createObjectURL = (b) => { blob = b; return origURL(b) }
  HTMLAnchorElement.prototype.click = function () { name = this.download }
  document.querySelector('[data-test="screenshot"]').click()
  await new Promise(r => setTimeout(r, 800))
  HTMLAnchorElement.prototype.click = origClick
  URL.createObjectURL = origURL
  if (!blob) return 'no download'
  const b = await blob.arrayBuffer()
  const sig = [...new Uint8Array(b.slice(1, 4))].map(c => String.fromCharCode(c)).join('')
  return name + ' ' + b.byteLength + ' bytes ' + sig
})()`)

// 模拟防 WebRTC 泄漏的扩展：页面加载后删掉 RTCPeerConnection，回到宫格应改用 LL-HLS
await evaluate(`delete window.RTCPeerConnection; window.RTCPeerConnection = undefined; true`)
await click('[data-test="back"]')
out.hlsFirstFrameMs = await waitFor(`[...document.querySelectorAll('[data-state]')].length === 2 && [...document.querySelectorAll('[data-state]')].every(p => p.dataset.state === 'playing')`, 30000)
out.hlsStates = await states()
await sleep(1000)
await shot('08-grid-hls')
await evaluate(`document.querySelector('[data-test^="tile-"]').dispatchEvent(new MouseEvent('dblclick', { bubbles: true }))`)
await waitFor(`document.querySelector('[data-state]')?.dataset.state === 'playing'`, 30000)
out.singleHlsNotice = await evaluate(`document.querySelector('[data-test="notice"]')?.textContent ?? ''`)
await shot('09-single-hls')

// 手机竖屏
await send('Emulation.setDeviceMetricsOverride', { width: 390, height: 844, deviceScaleFactor: 2, mobile: true })
await click('[data-test="back"]')
await sleep(3000)
await shot('10-mobile-grid')
await send('Emulation.clearDeviceMetricsOverride')

out.console = consoleLines.slice(0, 20)
console.log(JSON.stringify(out, null, 2))
ws.close()
browser.kill()
process.exit(0)
