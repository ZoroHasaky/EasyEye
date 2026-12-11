// M1-S8：连接正式服务端的 WebSocket（Android 方式，Bearer），打印收到的消息。
// 用法：EASYEYE_URL=http://192.168.10.78:18802 EASYEYE_PASS=... node dev/m1/ws-check.mjs [秒数]
// Node 自带的 WebSocket 不能设置请求头，这里用 ws 协议的最小实现：只处理文本帧、ping 和关闭。
import { createHash, randomBytes } from 'node:crypto'
import net from 'node:net'

const origin = new URL(process.env.EASYEYE_URL || 'http://127.0.0.1:8800')
const user = process.env.EASYEYE_USER || 'admin'
const pass = process.env.EASYEYE_PASS
if (!pass) throw new Error('set EASYEYE_PASS')
const seconds = Number(process.argv[2] || 15)

const login = await fetch(new URL('/api/v1/auth/login', origin), {
  method: 'POST', headers: { 'Content-Type': 'application/json' },
  body: JSON.stringify({ username: user, password: pass, client: 'android' }),
})
const { tokens } = await login.json()

const key = randomBytes(16).toString('base64')
const sock = net.connect(Number(origin.port || 80), origin.hostname)
sock.write([
  'GET /api/v1/ws HTTP/1.1', `Host: ${origin.host}`, 'Upgrade: websocket', 'Connection: Upgrade',
  `Sec-WebSocket-Key: ${key}`, 'Sec-WebSocket-Version: 13', `Authorization: Bearer ${tokens.accessToken}`, '', '',
].join('\r\n'))

const t0 = Date.now()
let buf = Buffer.alloc(0)
let upgraded = false
const pong = (payload) => {
  // 客户端发出的帧必须加掩码
  const mask = randomBytes(4)
  const body = Buffer.from(payload.map((b, i) => b ^ mask[i % 4]))
  sock.write(Buffer.concat([Buffer.from([0x8a, 0x80 | body.length]), mask, body]))
}
sock.on('data', (d) => {
  buf = Buffer.concat([buf, d])
  if (!upgraded) {
    const end = buf.indexOf('\r\n\r\n')
    if (end < 0) return
    const head = buf.subarray(0, end).toString()
    const accept = createHash('sha1').update(key + '258EAFA5-E914-47DA-95CA-C5AB0DC85B11').digest('base64')
    const got = head.match(/^sec-websocket-accept:\s*(\S+)/im)?.[1]
    if (!head.startsWith('HTTP/1.1 101') || got !== accept) {
      console.log('handshake failed:\n' + head + '\nwant ' + accept + ' got ' + JSON.stringify(got))
      process.exit(1)
    }
    console.log('connected')
    upgraded = true
    buf = buf.subarray(end + 4)
  }
  while (buf.length >= 2) {
    const op = buf[0] & 0x0f
    let len = buf[1] & 0x7f
    let off = 2
    if (len === 126) { len = buf.readUInt16BE(2); off = 4 } else if (len === 127) { len = Number(buf.readBigUInt64BE(2)); off = 10 }
    if (buf.length < off + len) return
    const payload = buf.subarray(off, off + len)
    buf = buf.subarray(off + len)
    const t = ((Date.now() - t0) / 1000).toFixed(1).padStart(5)
    if (op === 1) console.log(`${t}s ${payload.toString()}`)
    else if (op === 9) { console.log(`${t}s ping`); pong([...payload]) }
    else if (op === 8) { console.log(`${t}s close`); process.exit(0) }
  }
})
setTimeout(() => { sock.destroy(); process.exit(0) }, seconds * 1000)
