// M1-S7：用无头 Edge 和 hls.js 播放正式服务端的录像回放，检查首帧、拖动和跨文件播放。
// 用法：EASYEYE_URL=http://192.168.10.78:18802 EASYEYE_PASS=... node dev/m1/vod-check.mjs <cameraId> <at RFC3339> [倍速]
// hls.js 取 web/node_modules 中的版本，经 CDP 注入页面（服务端在 M1-W3 之前没有回放页面）。
import { spawn } from 'node:child_process'
import { mkdtempSync, readFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'

const root = join(dirname(fileURLToPath(import.meta.url)), '..', '..')
const hlsjs = readFileSync(join(root, 'web', 'node_modules', 'hls.js', 'dist', 'hls.min.js'), 'utf8')
const origin = process.env.EASYEYE_URL || 'http://127.0.0.1:8800'
const user = process.env.EASYEYE_USER || 'admin'
const pass = process.env.EASYEYE_PASS
if (!pass) throw new Error('set EASYEYE_PASS')
const [cam = '1', at, rate = '1'] = process.argv.slice(2)
if (!at) throw new Error('usage: vod-check.mjs <cameraId> <at> [rate]')
const edge = process.env.EDGE || 'C:/Program Files (x86)/Microsoft/Edge/Application/msedge.exe'
const port = 9335
const sleep = (ms) => new Promise((r) => setTimeout(r, ms))

const profile = mkdtempSync(join(tmpdir(), 'ee-edge-'))
const browser = spawn(edge, [
  '--headless=new', `--remote-debugging-port=${port}`, `--user-data-dir=${profile}`,
  '--no-first-run', '--autoplay-policy=no-user-gesture-required', '--window-size=1280,800', 'about:blank',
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
ws.addEventListener('message', (ev) => {
  const msg = JSON.parse(ev.data)
  if (msg.id && pending.has(msg.id)) {
    pending.get(msg.id)(msg)
    pending.delete(msg.id)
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

await send('Page.enable')
await send('Page.navigate', { url: origin + '/' })
await sleep(1500)
// 页面的 CSP 不允许内联脚本，用 CDP 直接在页面上下文中执行 hls.js
await send('Runtime.evaluate', { expression: hlsjs })

const result = await evaluate(`(async () => {
  const out = { steps: [] }
  const step = (k, v) => out.steps.push({ t: Math.round(performance.now() - t0), k, v })
  const t0 = performance.now()
  let r = await fetch('/api/v1/auth/login', { method: 'POST', headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ username: ${JSON.stringify(user)}, password: ${JSON.stringify(pass)}, client: 'web' }) })
  step('login', r.status)
  r = await fetch('/api/v1/cameras/${cam}/playback?at=' + encodeURIComponent(${JSON.stringify(at)}))
  const win = await r.json()
  step('window', { status: r.status, ...win })
  if (r.status !== 200) return out
  const video = document.createElement('video')
  video.muted = true; video.playsInline = true
  video.style = 'position:fixed;inset:0;width:100%;height:100%;background:#000;z-index:9999'
  document.body.appendChild(video)
  const hls = new Hls({ startPosition: win.offset })
  const errors = []
  hls.on(Hls.Events.ERROR, (_, d) => errors.push(d.details + (d.fatal ? ' (fatal)' : '')))
  const tracks = []
  hls.on(Hls.Events.BUFFER_CODECS, (_, d) => Object.entries(d).forEach(([k, v]) => tracks.push(k + ':' + v.codec)))
  hls.loadSource(win.playlist)
  hls.attachMedia(video)
  const t1 = performance.now()
  await new Promise((res) => { video.requestVideoFrameCallback(() => res()); video.play().catch(() => {}); setTimeout(res, 15000) })
  step('firstFrame', { ms: Math.round(performance.now() - t1), currentTime: video.currentTime, w: video.videoWidth, h: video.videoHeight })
  // 实际时刻 = windowStart + currentTime（docs/05 §2.4）
  const real = () => new Date(new Date(win.windowStart).getTime() + video.currentTime * 1000).toISOString()
  step('realTime', real())
  video.playbackRate = ${Number(rate)}
  // 拖到窗口末尾前 6 秒，看能否跨文件播到结尾
  const end = (new Date(win.windowEnd) - new Date(win.windowStart)) / 1000
  const t2 = performance.now()
  video.currentTime = Math.max(0, end - 6)
  await new Promise((res) => { video.addEventListener('seeked', res, { once: true }); setTimeout(res, 10000) })
  step('seeked', { ms: Math.round(performance.now() - t2), to: video.currentTime })
  await new Promise((res) => { video.addEventListener('ended', res, { once: true }); setTimeout(res, 20000) })
  const q = video.getVideoPlaybackQuality()
  step('end', { currentTime: video.currentTime, ended: video.ended, windowLength: end, decoded: q.totalVideoFrames, dropped: q.droppedVideoFrames, real: real() })
  out.errors = errors
  out.levels = tracks
  return out
})()`)

for (const s of result.steps) console.log(`${String(s.t).padStart(6)}ms ${s.k}: ${JSON.stringify(s.v)}`)
console.log('levels', result.levels, 'errors', result.errors)
ws.close()
browser.kill()
process.exit(0)
