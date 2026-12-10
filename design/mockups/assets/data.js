// 渲染图共用的示意数据与绘制函数。监控画面都是示意插图，不是真实拍摄；设备型号、码率等数字也是示意。
const NOW = '2026-12-10 星期四 16:05:32';
const PLAY = '2026-12-10 星期四 14:32:05';
const FINGERPRINT = '3F2A 9C1B 77E0 D41C';
const SERVER = { name: '我的家', lan: '192.168.10.20:8800', wan: 'home.example.com:8800', version: '1.0.0' };

const CAMS = [
  { id: 1, name: '入户门', room: '门口', scene: 'door', st: 'on', codec: 'H.264', res: '2560×1440', mbps: 2.0, used: '420 GB' },
  { id: 2, name: '客厅', room: '客厅', scene: 'living', st: 'on', codec: 'H.264', res: '1920×1080', mbps: 1.5, used: '318 GB' },
  { id: 3, name: '餐厅', room: '客厅', scene: 'living', flip: true, st: 'on', codec: 'H.264', res: '1920×1080', mbps: 1.2, used: '254 GB' },
  { id: 4, name: '儿童房', room: '儿童房', scene: 'kids', ir: true, st: 'on', codec: 'H.264', res: '1920×1080', mbps: 1.0, used: '212 GB' },
  { id: 5, name: '前院', room: '院子', scene: 'yard', st: 'on', codec: 'H.265', res: '3840×2160', mbps: 3.0, used: '640 GB' },
  { id: 6, name: '后院', room: '院子', scene: 'yard', flip: true, st: 'connecting', codec: 'H.264', res: '1920×1080', mbps: 1.5, used: '301 GB' },
  { id: 7, name: '车位', room: '院子', scene: 'garage', st: 'on', codec: 'H.265', res: '2560×1440', mbps: 2.0, used: '428 GB' },
  { id: 8, name: '阳台', room: '阳台', scene: null, st: 'off', last: '12:05', codec: 'H.264', res: '1920×1080', mbps: 0, used: '186 GB' },
];
const ROOMS = ['门口', '客厅', '儿童房', '院子', '阳台'];
const cam = (name) => CAMS.find((c) => c.name === name);

// 今天的录像与移动片段（单位：小时）。03:12～03:26 摄像头断线，没有录像。
const DAY = {
  now: 16 + 5.5 / 60,
  play: 14 + 32 / 60 + 5 / 3600,
  gaps: [[3.2, 3.433], [10.08, 10.12]],
  motions: [[6.92, 7.05, .5], [7.3, 7.55, .9], [7.62, 7.7, .6], [8.1, 8.16, .3], [9.4, 9.48, .4], [11.85, 12.25, .75],
    [12.6, 12.66, .3], [13.1, 13.2, .45], [13.62, 13.7, .35], [14.48, 14.63, .85], [14.9, 14.96, .35], [15.5, 15.62, .6]],
};

function sceneImg(c, base = '../') {
  return c.scene ? `<img class="scene" src="${base}assets/scenes/${c.scene}.svg" alt="">` : '';
}
function tileCls(c, extra = '') {
  return ['tile', c.ir && 'ir', c.flip && 'flip', extra].filter(Boolean).join(' ');
}
// 一个视频画面。o.ctrl 显示悬停控制条，o.label=false 不显示底部名称。
function tileHTML(c, o = {}) {
  const label = o.label === false ? '' : `<div class="label">${c.st === 'on' ? '<span class="dot rec"></span>' : ''}${c.name}<span class="spacer"></span>${o.right || ''}</div>`;
  if (c.st === 'off') {
    return `<div class="${tileCls({}, o.cls)}"><div class="state"><i data-i="cctv" class="xl"></i><div>摄像头离线</div><small>${c.last} 起无法连接，每 15 秒自动重试</small></div>${label}</div>`;
  }
  if (c.st === 'connecting') {
    return `<div class="${tileCls({}, o.cls)}"><div class="state"><div class="spinner"></div><div>正在连接…</div><small>网络较慢，已切换为兼容模式</small></div>${label}</div>`;
  }
  const ctrl = o.ctrl ? `<div class="ctrl"><span style="font-size:13px;font-weight:500;padding:0 6px">${c.name}</span><span class="spacer"></span>
    <span class="b"><i data-i="mute"></i></span><span class="b"><i data-i="snapshot"></i></span><span class="q">流畅</span><span class="b"><i data-i="fullscreen"></i></span></div>` : label;
  return `<div class="${tileCls(c, o.cls)}">${sceneImg(c, o.base)}<div class="osd">${o.time || NOW}</div>${o.rec ? '<span class="rec-badge">REC</span>' : ''}${ctrl}</div>`;
}

function fmtH(t, sec = false) {
  const tot = Math.round(t * 3600), h = Math.floor(tot / 3600), m = Math.floor(tot % 3600 / 60), s = tot % 60;
  const p = (n) => String(n).padStart(2, '0');
  return sec ? `${p(h)}:${p(m)}:${p(s)}` : `${p(h)}:${p(m)}`;
}

// 时间轴：浅色条 = 有录像，橙色块 = 移动片段（颜色越深强度越大），竖线 = 当前播放位置。
function drawTimeline(el, o) {
  const W = el.clientWidth, H = o.h || 74;
  const x = (t) => ((t - o.from) / (o.to - o.from)) * W;
  const css = getComputedStyle(document.body), v = (n) => css.getPropertyValue(n).trim();
  const barY = o.barY ?? 26, barH = o.barH ?? 24;
  let s = `<svg viewBox="0 0 ${W} ${H}" height="${H}">`;
  s += `<rect x="0" y="${barY}" width="${W}" height="${barH}" rx="5" fill="${v('--panel-3')}"/>`;
  let segs = [[o.from, Math.min(o.now, o.to)]];
  for (const [gs, ge] of o.gaps || []) {
    segs = segs.flatMap(([a, b]) => (ge <= a || gs >= b) ? [[a, b]] : [[a, gs], [ge, b]].filter(([p, q]) => q > p));
  }
  for (const [a, b] of segs) if (b > a) s += `<rect x="${x(a)}" y="${barY}" width="${x(b) - x(a)}" height="${barH}" fill="${v('--rec-bar')}"/>`;
  for (const [a, b, k] of o.motions || []) {
    if (b <= o.from || a >= o.to) continue;
    const xa = x(Math.max(a, o.from)), xb = x(Math.min(b, o.to));
    s += `<rect x="${xa}" y="${barY}" width="${Math.max(2.5, xb - xa)}" height="${barH}" fill="${v('--motion')}" fill-opacity="${(0.4 + 0.6 * k).toFixed(2)}"/>`;
  }
  if (o.labels !== false) {
    for (let t = Math.ceil(o.from / o.tick - 1e-9) * o.tick; t <= o.to + 1e-9; t += o.tick) {
      const major = Math.abs(t / o.label - Math.round(t / o.label)) < 1e-6, px = x(t);
      s += `<line x1="${px}" x2="${px}" y1="${barY + barH + 3}" y2="${barY + barH + (major ? 9 : 6)}" stroke="${v('--line-2')}"/>`;
      if (major) {
        const anchor = px < 16 ? 'start' : px > W - 16 ? 'end' : 'middle';
        s += `<text x="${px}" y="${barY + barH + 23}" fill="${v('--text-3')}" font-size="11.5" text-anchor="${anchor}" style="font-family:var(--mono)">${o.fmt ? o.fmt(t) : fmtH(t % 24)}</text>`;
      }
    }
  }
  if (o.play != null) {
    const px = x(o.play), c = o.playColor || v('--text'), bw = 66;
    s += `<line x1="${px}" x2="${px}" y1="${barY - 4}" y2="${barY + barH + 4}" stroke="${c}" stroke-width="2"/>`;
    if (o.bubble !== false) {
      s += `<rect x="${px - bw / 2}" y="0" width="${bw}" height="19" rx="5" fill="${c}"/>`;
      s += `<text x="${px}" y="13.5" fill="${v('--bg')}" font-size="11.5" font-weight="600" text-anchor="middle" style="font-family:var(--mono)">${fmtH(o.play, true)}</text>`;
    }
  }
  el.innerHTML = s + '</svg>';
}

// Web 顶栏。active 为当前页面的导航名称。
function topbarHTML(active) {
  const nav = [['video', '实时预览'], ['history', '录像回放'], ['cctv', '摄像头'], ['users', '家庭成员'], ['server', '系统']]
    .map(([i, t]) => `<a class="${t === active ? 'on' : ''}"><i data-i="${i}"></i>${t}</a>`).join('');
  return `<header class="topbar"><div class="brand"><img src="../assets/logo.svg" alt=""><b>易家看</b><span>EasyEye</span></div>
    <nav class="nav">${nav}</nav>
    <div class="right"><span class="chip"><i data-i="home" class="s"></i>我的家</span><div class="row"><div class="avatar">爸</div><span>爸爸</span><i data-i="down" class="s"></i></div></div></header>`;
}

// 示意二维码：有定位块的随机图案，不可扫描。
function qrSVG(px, seed = 7) {
  let a = seed;
  const rnd = () => { a |= 0; a = a + 0x6D2B79F5 | 0; let t = Math.imul(a ^ a >>> 15, 1 | a); t = t + Math.imul(t ^ t >>> 7, 61 | t) ^ t; return ((t ^ t >>> 14) >>> 0) / 4294967296; };
  const n = 29, N = n + 4, fg = '#111418';
  const inFinder = (i, j) => (i < 8 && j < 8) || (i < 8 && j >= n - 8) || (i >= n - 8 && j < 8);
  let s = `<svg viewBox="0 0 ${N} ${N}" width="${px}" height="${px}" shape-rendering="crispEdges"><rect width="${N}" height="${N}" rx="1.2" fill="#fff"/>`;
  for (let i = 0; i < n; i++) for (let j = 0; j < n; j++) if (!inFinder(i, j) && rnd() < 0.46) s += `<rect x="${j + 2}" y="${i + 2}" width="1" height="1" fill="${fg}"/>`;
  const finder = (x, y) => `<rect x="${x}" y="${y}" width="7" height="7" fill="${fg}"/><rect x="${x + 1}" y="${y + 1}" width="5" height="5" fill="#fff"/><rect x="${x + 2}" y="${y + 2}" width="3" height="3" fill="${fg}"/>`;
  return s + finder(2, 2) + finder(n - 5, 2) + finder(2, n - 5) + '</svg>';
}

// 2026 年 12 月日历（12 月 1 日是星期二）。1～10 日有录像，10 日选中。
function calendarHTML() {
  let s = ['一', '二', '三', '四', '五', '六', '日'].map((w) => `<div class="w">${w}</div>`).join('');
  s += '<div class="d x has">30</div>';
  for (let d = 1; d <= 31; d++) s += `<div class="d${d <= 10 ? ' has' : ''}${d === 10 ? ' sel' : ''}${d > 10 ? ' x' : ''}">${d}</div>`;
  for (let d = 1; d <= 3; d++) s += `<div class="d x">${d}</div>`;
  return s;
}
