// M0-3：用无头 Edge 打开实验台测试页，分别以 WebRTC 和 LL-HLS 播放所有画面，收集首帧时间、编码、帧率等数据。
// 用法：node dev/m0/browser-check.mjs [webrtc|hls ...]  结果写入 dev/data/lab/browser-*.json 和截图
import { spawn } from 'node:child_process'
import { mkdirSync, mkdtempSync, readFileSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'

const root = join(dirname(fileURLToPath(import.meta.url)), '..', '..')
const dataDir = join(root, 'dev', 'data', 'lab')
// LAB_URL 指向其他机器上的实验台，例如 http://192.168.10.78:8800/?t=12345678
const labURL = process.env.LAB_URL || readFileSync(join(dataDir, 'lab-url.txt'), 'utf8').trim()
const origin = new URL(labURL).origin
const edge = process.env.EDGE || 'C:/Program Files (x86)/Microsoft/Edge/Application/msedge.exe'
const modes = process.argv.slice(2).length ? process.argv.slice(2) : ['webrtc', 'hls']
const port = 9333
const sleep = (ms) => new Promise((r) => setTimeout(r, ms))

const profile = mkdtempSync(join(tmpdir(), 'ee-edge-'))
// EDGE_PREFS 预置浏览器设置。例如模拟 WebRTC Control 一类扩展禁用 UDP 的情况：
// EDGE_PREFS='{"webrtc":{"ip_handling_policy":"disable_non_proxied_udp"}}'
if (process.env.EDGE_PREFS) {
  mkdirSync(join(profile, 'Default'))
  writeFileSync(join(profile, 'Default', 'Preferences'), process.env.EDGE_PREFS)
}
const browser = spawn(edge, [
  '--headless=new', `--remote-debugging-port=${port}`, `--user-data-dir=${profile}`,
  '--no-first-run', '--autoplay-policy=no-user-gesture-required', '--window-size=1600,1400', 'about:blank',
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
const evaluate = async (expr) => (await send('Runtime.evaluate', { expression: expr, returnByValue: true, awaitPromise: true })).result.value

await send('Page.enable')
await send('Page.navigate', { url: labURL }) // 带令牌访问一次，写入 Cookie
await sleep(1500)

// QUERY 追加到测试页地址，例如 QUERY="cams=1&streams=main" 只测一路；WAIT 覆盖等待时间（毫秒）
const extra = process.env.QUERY ? `&${process.env.QUERY}` : ''
const tag = process.env.TAG ? `-${process.env.TAG}` : ''
for (const mode of modes) {
  if (mode === 'vod') {
    await send('Page.navigate', { url: `${origin}/?${process.env.QUERY || 'vod=2&ago=200'}` })
    for (let i = 0; i < 90; i++) {
      await sleep(1000)
      const done = await evaluate(`(window.labResults.vod?.steps || []).some(s => s.k === 'done')`)
      if (done) break
    }
    const r = JSON.parse(await evaluate('JSON.stringify(window.labResults)'))
    writeFileSync(join(dataDir, `browser-vod${tag}.json`), JSON.stringify(r, null, 2))
    const shot = await send('Page.captureScreenshot', { format: 'png' })
    writeFileSync(join(dataDir, `browser-vod${tag}.png`), Buffer.from(shot.data, 'base64'))
    console.log('== vod')
    for (const s of r.vod?.steps || []) console.log(`  ${s.k}: ${JSON.stringify(s.val)}`)
    continue
  }
  await send('Page.navigate', { url: `${origin}/?auto=${mode}${extra}` })
  const wait = Number(process.env.WAIT) || (mode === 'hls' ? 25000 : 15000)
  await sleep(wait)
  const results = await evaluate('JSON.stringify(window.labResults)')
  writeFileSync(join(dataDir, `browser-${mode}${tag}.json`), results)
  const shot = await send('Page.captureScreenshot', { format: 'png' })
  writeFileSync(join(dataDir, `browser-${mode}${tag}.png`), Buffer.from(shot.data, 'base64'))
  const r = JSON.parse(results)
  console.log(`== ${mode}  (${r.ua.match(/Edg\/[\d.]+/)?.[0]})`)
  if (mode === modes[0]) console.log('caps', JSON.stringify(r.caps))
  for (const [k, t] of Object.entries(r.tiles)) {
    const extra = mode === 'webrtc'
      ? `codec=${t.codec} fps=${t.fps} jitterBuf=${t.jitterBufferMs}ms freeze=${t.freezeCount} ice=${t.ice}` +
        ` dec=${t.decoder}${t.hwDecoder ? '(hw)' : ''} luma=${t.luma?.mean}±${t.luma?.sd}`
      : `latency=${t.latency}s buffer=${t.buffered}s codec=${t.levelCodec}`
    console.log(`  ${k.padEnd(7)} ${String(t.tracks).padEnd(12)} first=${t.firstFrameMs}ms ${t.width}x${t.height} ${extra}${t.error ? ' ERROR ' + t.error : ''}`)
  }
}
ws.close()
browser.kill()
process.exit(0)
