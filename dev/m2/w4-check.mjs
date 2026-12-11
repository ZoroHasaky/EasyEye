// M2-W4：用无头 Edge 检查成员与邀请：管理员生成邀请 → 另一个浏览器打开邀请链接、在浏览器中注册 → 成员只看到授权的摄像头 → 我的账号页。
// → 截图 → 删掉 RTCPeerConnection 后改用 LL-HLS。截图保存到 dev/data/w4m2-shots。
// 用法：EASYEYE_URL=http://192.168.10.78:18802 EASYEYE_PASS=... VCAM=rtsp://127.0.0.1:28554 node dev/m2/w4-check.mjs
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
const shots = 'dev/data/w4m2-shots'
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
const login = async (u, p) => {
  await send('Page.navigate', { url: origin + '/login' })
  await waitFor(`!!document.querySelector('[data-test="username"]')`)
  await typeInto('[data-test="username"]', u)
  await typeInto('[data-test="password"]', p)
  await click('[data-test="submit"]')
  await waitFor(`location.pathname === '/live'`)
}
await login(user, pass)
const csrf = `document.cookie.match(/easyeye_csrf=([^;]+)/)[1]`
// 两台虚拟摄像头，邀请只给第一台
for (const [n, p] of [['门口', 'vcam1'], ['客厅', 'vcam2']]) {
  await evaluate(`fetch('/api/v1/cameras', { method: 'POST', headers: { 'Content-Type': 'application/json', 'X-CSRF-Token': ${csrf} },
    body: JSON.stringify({ name: '${n}', mainUrl: '${vcam}/${p}_main', subUrl: '${vcam}/${p}_sub', recordEnabled: false, motionEnabled: false }) }).then(r => r.status)`)
}
await send('Page.navigate', { url: origin + '/members' })
await waitFor(`!!document.querySelector('[data-test="new-invite"]')`)
await click('[data-test="new-invite"]')
await waitFor(`!!document.querySelector('[data-test="invite-dialog"] input[type="checkbox"]') || !!document.querySelector('[data-test="invite-dialog"] .n-checkbox')`)
// 取消第二台摄像头的两个勾选（表格第 2 行）
await evaluate(`(() => { const rows = document.querySelectorAll('[data-test="invite-dialog"] tbody tr'); rows[1].querySelectorAll('.n-checkbox').forEach(c => c.click()); return rows.length })()`)
await sleep(200)
await click('[data-test="create-invite"]')
await waitFor(`!!document.querySelector('[data-test="invite-link"] input')`)
const link = await evaluate(`document.querySelector('[data-test="invite-link"] input').value`)
out.linkShape = link.replace(/invite\/[^?]+/, 'invite/<code>').replace(/fp=[0-9a-f]+/, 'fp=<64 hex>')
out.qr = await evaluate(`!!document.querySelector('[data-test="invite-created"] svg[data-test="qr"]')`)
await shot('01-invite')

// 退出登录后打开邀请链接（同一个无头浏览器，清掉 Cookie 就相当于另一台手机）
await send('Network.enable')
await send('Network.clearBrowserCookies')
await send('Page.navigate', { url: link })
await waitFor(`!!document.querySelector('[data-test="invite-browser"]') || !!document.querySelector('[data-test="invite-invalid"]')`)
out.invitePage = await evaluate(`document.querySelector('[data-test="invite-page"]').textContent.replace(/\s+/g, ' ').slice(0, 80)`)
await shot('02-invite-page')
await click('[data-test="invite-browser"]')
await sleep(200)
await typeInto('[data-test="invite-username"]', 'grandma')
await typeInto('[data-test="invite-password"]', 'sunny-garden-42')
await click('[data-test="invite-submit"]')
out.afterRegister = (await waitFor(`location.pathname === '/live'`, 10000)) >= 0
await sleep(3000)
out.memberCameras = await evaluate(`fetch('/api/v1/cameras').then(r => r.json()).then(l => l.map(c => c.name))`)
out.memberNav = await evaluate(`[...document.querySelectorAll('.nav-item')].map(a => a.textContent.trim())`)
await shot('03-member-live')
// 同一个邀请不能再用
out.reuse = await evaluate(`fetch('/api/v1/invites/check', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ code: ${JSON.stringify(link.match(/invite\/([^?]+)/)[1])} }) }).then(r => r.status)`)

await send('Page.navigate', { url: origin + '/account' })
await waitFor(`!!document.querySelector('[data-test="about"]')`)
await sleep(500)
out.devices = await evaluate(`[...document.querySelectorAll('[data-test^="device-"]')].map(d => d.textContent.replace(/\s+/g, ' ').trim())`)
out.fingerprint = await evaluate(`document.querySelector('[data-test="fingerprint"]').textContent`)
await shot('04-account')

// 管理员看到成员已加入
await send('Network.clearBrowserCookies')
await login(user, pass)
await send('Page.navigate', { url: origin + '/members' })
await waitFor(`!!document.querySelector('[data-test="member-grandma"]')`)
out.adminSees = await evaluate(`document.querySelector('[data-test="member-grandma"]').textContent.replace(/\s+/g, ' ').trim()`)
out.inviteStatus = await evaluate(`[...document.querySelectorAll('[data-test^="invite-"]')].map(e => e.textContent.replace(/\s+/g, ' ').trim()).filter(t => t.includes('已'))`)
await shot('05-members')
out.console = consoleLines.slice(0, 20)
console.log(JSON.stringify(out, null, 2))
ws.close()
browser.kill()
process.exit(0)
