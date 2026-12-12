// 易家看 Web 改版渲染图（web2）共用的脚本，只用于设计稿：主题、图标、导航、画面格子、时间轴。
// 示意数据（CAMS、DAY 等）来自 data.js。地址带 ?theme=dark 时用深色，否则用浅色。
document.documentElement.dataset.theme =
  new URLSearchParams(location.search).get('theme') === 'dark' ? 'dark' : 'light'

const ic = (name, cls = '') =>
  `<svg class="ic ${cls}" viewBox="0 0 24 24" aria-hidden="true">${EE_ICONS[name]}</svg>`

// 房子里面一只眼睛，画在主色的圆角方块上
const LOGO = `<div class="logo"><svg viewBox="0 0 64 64" width="40" height="40"><path d="M14 30.5 32 15.5l18 15V47a3.5 3.5 0 0 1-3.5 3.5h-29A3.5 3.5 0 0 1 14 47z" fill="none" stroke="#fff" stroke-width="4" stroke-linejoin="round"/><path d="M20.5 38.5Q32 27.5 43.5 38.5 32 49.5 20.5 38.5z" fill="#fff"/><circle cx="32" cy="38.5" r="4.6" fill="#3370ff"/><circle cx="33.6" cy="37" r="1.4" fill="#fff"/></svg></div>`

const navItem = ([i, t], active, alert) =>
  `<a class="nav-item${t === active ? ' on' : ''}${alert === t ? ' alert' : ''}"><span class="ind">${ic(i, 's22')}</span>${t}</a>`

// 桌面：左侧导航栏。管理只有管理员看得到。
function railHTML(active, alert) {
  const top = [['videocam', '实况'], ['history', '回放'], ['settings', '管理']]
  return `<nav class="rail">${LOGO}${top.map((n) => navItem(n, active, alert)).join('')}<span class="grow"></span>${navItem(['person', '我的'], active)}</nav>`
}

// 手机：底部标签栏，和 App 相同
function tabbarHTML(active) {
  const tabs = [['videocam', '实况'], ['history', '回放'], ['person', '我的']]
  return `<nav class="tabbar">${tabs.map((n) => navItem(n, active)).join('')}</nav>`
}

const serverPill = () =>
  `<button class="pill"><span class="dot online"></span>我的家 · 局域网${ic('expand_more', 's16 muted')}</button>`

// 实况页的标题栏：房间筛选、宫格布局（1 就是单画面）、全屏、服务器
function liveHeadHTML(layout) {
  const count = (r) => CAMS.filter((c) => c.room === r).length
  const layouts = [1, 2, 3, 4]
    .map(
      (n) =>
        `<button class="${n === layout ? 'on' : ''}"><span class="lay" style="--n:${n}">${'<i></i>'.repeat(n * n)}</span></button>`,
    )
    .join('')
  return `<header class="head">
    <h1>实况</h1>
    <div class="fpills">
      <a class="fpill on">全部 <i>${CAMS.length}</i></a>
      ${ROOMS.map((r) => `<a class="fpill">${r} <i>${count(r)}</i></a>`).join('')}
    </div>
    <span class="grow"></span>
    <div class="seg">${layouts}</div>
    <button class="rbtn">${ic('fullscreen', 's18')}</button>
    <span class="sep"></span>
    ${serverPill()}
  </header>`
}

// 车位这一台示意“在线但没有开录像”
const NOREC = new Set(['车位'])
const dotOf = (c) =>
  c.st === 'on' ? (NOREC.has(c.name) ? 'online' : 'recording') : c.st === 'connecting' ? 'waiting' : 'idle'
const stateOf = (c) =>
  ({ recording: '录像中', online: '在线', waiting: '正在连接', idle: '离线' })[dotOf(c)]

const cls = (c, base) => [base, c.ir && 'ir', c.flip && 'flip'].filter(Boolean).join(' ')

// 缩略图里的内容：有画面时是截图，离线时是图标
const thumbInner = (c) => (c.scene ? sceneImg(c) : ic('videocam_off', 's22'))

// 宫格里的一格。o.hover 画出鼠标悬停时的样子（描边和右下角的操作）。
function tile2(c, o = {}) {
  let inner
  if (c.st === 'off') {
    inner = `<div class="vstate">${ic('videocam_off', 's28')}<b>摄像头离线</b><small>${c.last} 起连不上，正在自动重试</small></div>`
  } else {
    inner = sceneImg(c) + `<div class="osd">${NOW}</div>`
    if (c.st === 'connecting') inner += '<div class="vstate dim"><span class="spin"></span><b>正在连接…</b></div>'
  }
  const acts = o.hover
    ? `<span class="grow"></span><button class="obtn">${ic('photo_camera', 's18')}</button><button class="obtn">${ic('history', 's18')}</button><button class="obtn">${ic('open_in_full', 's18')}</button>`
    : ''
  return `<div class="${cls(c, 'tile')}${o.hover ? ' hover' : ''}${c.st === 'off' ? ' off' : ''}">${inner}<div class="tfoot"><span class="opill"><span class="dot ${dotOf(c)}"></span>${c.name}</span>${acts}</div></div>`
}

// 时间轴：灰色轨道，蓝色是有录像，橙色（下半条，深浅表示强度）是移动片段，红线是播放位置。
function timeline2(el, o) {
  const W = el.clientWidth
  const top = 8
  const H = o.h || 40
  const total = top + H + (o.labels === false ? 8 : 28)
  const x = (t) => ((t - o.from) / (o.to - o.from)) * W
  let s = `<svg viewBox="0 0 ${W} ${total}" width="${W}" height="${total}" style="display:block">`
  s += `<defs><clipPath id="tlc"><rect x="0" y="${top}" width="${W}" height="${H}" rx="8"/></clipPath></defs><g clip-path="url(#tlc)">`
  s += `<rect x="0" y="${top}" width="${W}" height="${H}" style="fill:var(--ee-line)"/>`
  let segs = [[o.from, Math.min(o.now, o.to)]]
  for (const [gs, ge] of o.gaps || []) {
    segs = segs.flatMap(([a, b]) =>
      ge <= a || gs >= b ? [[a, b]] : [[a, gs], [ge, b]].filter(([p, q]) => q > p),
    )
  }
  for (const [a, b] of segs) {
    if (b > a) s += `<rect x="${x(a)}" y="${top}" width="${x(b) - x(a)}" height="${H}" style="fill:var(--ee-rec-bar)"/>`
  }
  for (const [a, b, k] of o.motions || []) {
    if (b <= o.from || a >= o.to) continue
    const xa = x(Math.max(a, o.from))
    const xb = x(Math.min(b, o.to))
    s += `<rect x="${xa}" y="${top + H / 2}" width="${Math.max(3, xb - xa)}" height="${H / 2}" style="fill:var(--ee-motion)" fill-opacity="${(0.45 + 0.55 * k).toFixed(2)}"/>`
  }
  s += '</g>'
  if (o.labels !== false) {
    s += '<g class="tl-ticks">'
    for (let t = Math.ceil(o.from / o.tick - 1e-9) * o.tick; t <= o.to + 1e-9; t += o.tick) {
      const major = Math.abs(t / o.label - Math.round(t / o.label)) < 1e-6
      const px = Math.min(W - 0.5, Math.max(0.5, x(t)))
      s += `<line x1="${px}" x2="${px}" y1="${top + H + 4}" y2="${top + H + (major ? 10 : 7)}" style="stroke:var(--ee-line-strong)"/>`
      if (major) {
        const anchor = px < 16 ? 'start' : px > W - 16 ? 'end' : 'middle'
        s += `<text x="${px}" y="${top + H + 24}" text-anchor="${anchor}">${t >= 24 ? '24:00' : fmtH(t)}</text>`
      }
    }
    s += '</g>'
  }
  if (o.play != null) {
    const px = x(o.play)
    s += `<rect x="${px - 1}" y="${top - 6}" width="2" height="${H + 12}" rx="1" style="fill:var(--ee-st-recording)"/>`
    s += `<circle cx="${px}" cy="${top - 4}" r="4" style="fill:var(--ee-st-recording)"/>`
  }
  el.innerHTML = s + '</svg>'
}

// 播放位置所在的移动片段，写成“移动片段 14:28 – 14:37”
function playingMotion() {
  const m = DAY.motions.find(([a, b]) => DAY.play >= a && DAY.play <= b)
  return m ? `移动片段 ${fmtH(m[0])} – ${fmtH(m[1])}` : ''
}

// 时长：不到 1 分钟用秒
function fmtDur(hours) {
  const sec = Math.round(hours * 3600)
  return sec < 60 ? `${sec} 秒` : `${Math.round(sec / 60)} 分钟`
}
