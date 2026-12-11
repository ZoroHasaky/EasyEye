// M1-S5：用无头 Edge 通过正式服务端的媒体代理播放 WebRTC（WHEP），并检查注销后预览被关闭。
// 用法：EASYEYE_URL=http://192.168.10.78:18802 EASYEYE_USER=admin EASYEYE_PASS=... node dev/m1/whep-check.mjs [cameraId] [stream]
// 结果打印到标准输出
import { spawn } from 'node:child_process'
import { mkdtempSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'

const origin = process.env.EASYEYE_URL || 'http://127.0.0.1:8080'
const user = process.env.EASYEYE_USER || 'admin'
const pass = process.env.EASYEYE_PASS
if (!pass) throw new Error('set EASYEYE_PASS')
const [cam = '1', stream = 'main'] = process.argv.slice(2)
const edge = process.env.EDGE || 'C:/Program Files (x86)/Microsoft/Edge/Application/msedge.exe'
const port = 9334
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

// 在页面中执行：Web 方式登录（Cookie），WHEP 播放，统计首帧和解码帧数
const result = await evaluate(`(async () => {
  const csrf = () => document.cookie.match(/easyeye_csrf=([^;]+)/)?.[1] || ''
  const out = {}
  let r = await fetch('/api/v1/auth/login', { method: 'POST', headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ username: ${JSON.stringify(user)}, password: ${JSON.stringify(pass)}, client: 'web' }) })
  out.login = r.status
  const pc = new RTCPeerConnection()
  pc.addTransceiver('video', { direction: 'recvonly' })
  pc.addTransceiver('audio', { direction: 'recvonly' })
  const video = document.createElement('video')
  video.muted = true; video.autoplay = true; video.playsInline = true
  video.style = 'position:fixed;inset:0;width:100%;height:100%;background:#000;z-index:9999'
  document.body.appendChild(video)
  pc.ontrack = (ev) => { video.srcObject = ev.streams[0] }
  await pc.setLocalDescription(await pc.createOffer())
  await new Promise((res) => { if (pc.iceGatheringState === 'complete') res(); pc.onicegatheringstatechange = () => pc.iceGatheringState === 'complete' && res(); setTimeout(res, 3000) })
  const t0 = performance.now()
  // 不带 CSRF 头应被拒绝
  r = await fetch('/api/v1/media/cameras/${cam}/${stream}/whep', { method: 'POST', headers: { 'Content-Type': 'application/sdp' }, body: pc.localDescription.sdp })
  out.noCsrf = r.status + ' ' + (await r.json()).error.code
  r = await fetch('/api/v1/media/cameras/${cam}/${stream}/whep', { method: 'POST',
    headers: { 'Content-Type': 'application/sdp', 'X-CSRF-Token': csrf() }, body: pc.localDescription.sdp })
  out.whep = r.status
  out.location = r.headers.get('Location')
  if (r.status !== 201) { out.error = await r.text(); return out }
  await pc.setRemoteDescription({ type: 'answer', sdp: await r.text() })
  await new Promise((res) => { video.requestVideoFrameCallback(() => { out.firstFrameMs = Math.round(performance.now() - t0); res() }); setTimeout(res, 10000) })
  await new Promise((res) => setTimeout(res, 4000))
  const stats = await pc.getStats()
  stats.forEach((s) => {
    if (s.type === 'inbound-rtp' && s.kind === 'video') Object.assign(out, { framesDecoded: s.framesDecoded, width: s.frameWidth, height: s.frameHeight, fps: s.framesPerSecond })
    if (s.type === 'inbound-rtp' && s.kind === 'audio') out.audioPackets = s.packetsReceived
    if (s.type === 'candidate-pair' && s.nominated && s.state === 'succeeded') out.pair = s.id
  })
  stats.forEach((s) => { if (s.type === 'remote-candidate' && out.pair && stats.get(out.pair)?.remoteCandidateId === s.id) out.remote = s.protocol + ' ' + s.address + ':' + s.port })
  out.iceBefore = pc.iceConnectionState
  window.__pc = pc
  // 注销：服务端应关闭这个会话，WebRTC 连接随之断开
  r = await fetch('/api/v1/auth/logout', { method: 'POST', headers: { 'X-CSRF-Token': csrf() } })
  out.logout = r.status
  const frames0 = out.framesDecoded
  await new Promise((res) => { const t = setInterval(() => { if (['disconnected', 'failed', 'closed'].includes(pc.iceConnectionState)) { clearInterval(t); res() } }, 200); setTimeout(() => { clearInterval(t); res() }, 15000) })
  out.iceAfterLogout = pc.iceConnectionState
  // 已注销：会话地址不能再用
  r = await fetch(out.location, { method: 'DELETE', headers: { 'X-CSRF-Token': csrf() } })
  out.deleteAfterLogout = r.status
  return out
})()`)

console.log(JSON.stringify(result, null, 2))
ws.close()
browser.kill()
process.exit(0)
