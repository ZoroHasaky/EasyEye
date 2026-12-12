// 实况页的行为检查（改版后的界面），对已经有摄像头的实例运行，不增删数据：
// 宫格出画面 → 鼠标停在格子上才出现按钮 → 双击进单画面（主码流）→ 切流畅 → 截图 → 返回 →
// 删掉 RTCPeerConnection 后宫格改用 LL-HLS → 手机窗口是截图卡片、不拉流，点卡片进单画面。
// 用法：EASYEYE_URL=http://192.168.10.78:18802 EASYEYE_PASS=... node dev/web/live-check.mjs
// 需要至少一台在线、有子码流的摄像头。结果打印成 JSON，截图在 dev/data/live-check。
import { spawn } from "node:child_process";
import { mkdirSync, mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";

const origin = process.env.EASYEYE_URL || "http://127.0.0.1:8800";
const user = process.env.EASYEYE_USER || "admin";
const pass = process.env.EASYEYE_PASS;
if (!pass) throw new Error("set EASYEYE_PASS");
const edge =
  process.env.EDGE ||
  "C:/Program Files (x86)/Microsoft/Edge/Application/msedge.exe";
const shots = "dev/data/live-check";
mkdirSync(shots, { recursive: true });
const port = 9343;
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

const profile = mkdtempSync(join(tmpdir(), "ee-edge-"));
const browser = spawn(
  edge,
  [
    "--headless=new",
    `--remote-debugging-port=${port}`,
    `--user-data-dir=${profile}`,
    "--no-first-run",
    "--autoplay-policy=no-user-gesture-required",
    "--window-size=1440,900",
    "about:blank",
  ],
  { stdio: "ignore" },
);

async function cdpTarget() {
  for (let i = 0; i < 50; i++) {
    try {
      const list = await (
        await fetch(`http://127.0.0.1:${port}/json/list`)
      ).json();
      const page = list.find((t) => t.type === "page");
      if (page) return page.webSocketDebuggerUrl;
    } catch {}
    await sleep(200);
  }
  throw new Error("Edge did not start");
}

const ws = new WebSocket(await cdpTarget());
await new Promise((r) => ws.addEventListener("open", r, { once: true }));
let seq = 0;
const pending = new Map();
const consoleLines = new Set();
ws.addEventListener("message", (ev) => {
  const msg = JSON.parse(ev.data);
  if (msg.id && pending.has(msg.id)) {
    pending.get(msg.id)(msg);
    pending.delete(msg.id);
  } else if (
    msg.method === "Runtime.consoleAPICalled" &&
    ["error", "warning"].includes(msg.params.type)
  ) {
    consoleLines.add(
      msg.params.type +
        ": " +
        msg.params.args.map((a) => a.value ?? a.description).join(" "),
    );
  } else if (msg.method === "Runtime.exceptionThrown") {
    consoleLines.add(
      "exception: " + msg.params.exceptionDetails.exception?.description,
    );
  }
});
const send = (method, params = {}) =>
  new Promise((resolve, reject) => {
    const id = ++seq;
    pending.set(id, (m) =>
      m.error
        ? reject(new Error(`${method}: ${m.error.message}`))
        : resolve(m.result),
    );
    ws.send(JSON.stringify({ id, method, params }));
  });
const evaluate = async (expr) => {
  const r = await send("Runtime.evaluate", {
    expression: expr,
    returnByValue: true,
    awaitPromise: true,
  });
  if (r.exceptionDetails)
    throw new Error(
      r.exceptionDetails.exception?.description || r.exceptionDetails.text,
    );
  return r.result.value;
};
const shot = async (name) => {
  const { data } = await send("Page.captureScreenshot", { format: "png" });
  writeFileSync(join(shots, name + ".png"), Buffer.from(data, "base64"));
};
// 等某个条件成立，返回耗时（毫秒）；超时返回 -1
const waitFor = async (expr, ms = 15000) => {
  const t0 = Date.now();
  while (Date.now() - t0 < ms) {
    if (await evaluate(expr).catch(() => false)) return Date.now() - t0;
    await sleep(100);
  }
  return -1;
};
const typeInto = (sel, value) =>
  evaluate(
    `(() => { const el = document.querySelector('${sel} input'); el.value = ${JSON.stringify(value)}; el.dispatchEvent(new Event('input', { bubbles: true })); return true })()`,
  );
const click = (sel) =>
  evaluate(
    `(() => { const el = document.querySelector('${sel}'); if (!el) return false; el.click(); return true })()`,
  );
const go = (path) => send("Page.navigate", { url: origin + path });
// 鼠标移到元素中间（触发 :hover）
const hover = async (sel) => {
  const r = await evaluate(
    `(() => { const r = document.querySelector('${sel}').getBoundingClientRect(); return { x: r.x + r.width / 2, y: r.y + r.height / 2 } })()`,
  );
  await send("Input.dispatchMouseEvent", {
    type: "mouseMoved",
    x: r.x,
    y: r.y,
  });
};
const states = () =>
  evaluate(
    `[...document.querySelectorAll('[data-state]')].map((p) => p.dataset.state + (p.querySelector('.tag') ? '/hls' : ''))`,
  );
const allPlaying = `(() => { const p = [...document.querySelectorAll('[data-test^="tile-"]')].filter((t) => t.querySelector('img[data-test="underlay"], video')); const s = [...document.querySelectorAll('[data-test^="tile-"]')].map((t) => t.dataset.state); return s.length > 0 && s.filter((x) => x === 'playing').length >= ONLINE })()`;

const out = {};
const check = (name, ok, detail) => {
  out[name] = ok
    ? "ok"
    : `FAIL ${detail === undefined ? "" : JSON.stringify(detail)}`;
};

await send("Page.enable");
await send("Runtime.enable");
try {
  await go("/login");
  await waitFor(`!!document.querySelector('[data-test="username"]')`);
  await typeInto('[data-test="username"]', user);
  await typeInto('[data-test="password"]', pass);
  await click('[data-test="submit"]');
  check("login", (await waitFor(`location.pathname === '/live'`)) >= 0);
  await evaluate(`localStorage.setItem('easyeye.live.layout', '4'); true`);
  await go("/live");

  const cams = await evaluate(`fetch('/api/v1/cameras').then((r) => r.json())`);
  const online = cams.filter((c) => c.enabled && c.status?.online);
  const target = online.find((c) => c.subUrl) ?? online[0];
  if (!target) throw new Error("no online camera");
  const expr = allPlaying.replace("ONLINE", String(Math.min(online.length, 4)));

  // 宫格：在线的格子都出画面
  out.gridFirstFrameMs = await waitFor(expr, 20000);
  out.gridStates = await states();
  check("grid plays", out.gridFirstFrameMs >= 0, out.gridStates);
  // 按钮在鼠标停上去之前是隐藏的
  const opacity = `getComputedStyle(document.querySelector('[data-test="tile-${target.id}"] .controls')).opacity`;
  const before = await evaluate(opacity);
  await hover(`[data-test="tile-${target.id}"]`);
  await sleep(400);
  const after = await evaluate(opacity);
  check("controls on hover", before === "0" && after === "1", {
    before,
    after,
  });
  await shot("01-grid-hover");

  // 双击进单画面：主码流
  await evaluate(
    `document.querySelector('[data-test="tile-${target.id}"]').dispatchEvent(new MouseEvent('dblclick', { bubbles: true }))`,
  );
  out.singleFirstFrameMs = await waitFor(
    `document.querySelector('[data-test="single"]')?.dataset.state === 'playing'`,
    20000,
  );
  const url = await evaluate("location.search");
  check(
    "single opens",
    out.singleFirstFrameMs >= 0 && url === `?camera=${target.id}`,
    url,
  );
  out.singleVideo = await evaluate(
    `(() => { const v = document.querySelector('video'); return v.videoWidth + 'x' + v.videoHeight })()`,
  );
  out.info = await evaluate(
    `document.querySelector('[data-test="camera-info"]').innerText.replace(/\\s+/g, ' ')`,
  );
  check("info shows WebRTC", /WebRTC/.test(out.info), out.info);
  await shot("02-single-main");

  if (target.subUrl) {
    const mainWidth = await evaluate(
      `document.querySelector('video').videoWidth`,
    );
    await click('[data-test="stream-sub"]');
    out.subSwitchMs = await waitFor(
      `(() => { const v = document.querySelector('video'); return document.querySelector('[data-test="single"]').dataset.state === 'playing' && v.videoWidth > 0 && v.videoWidth < ${mainWidth} })()`,
      15000,
    );
    out.subVideo = await evaluate(
      `(() => { const v = document.querySelector('video'); return v.videoWidth + 'x' + v.videoHeight })()`,
    );
    check("switch to sub", out.subSwitchMs >= 0, out.subVideo);
  }

  // 截图：拦截下载，检查文件名和 PNG 内容
  out.screenshot = await evaluate(`(async () => {
    const origClick = HTMLAnchorElement.prototype.click
    const origURL = URL.createObjectURL
    let blob, name
    URL.createObjectURL = (b) => { blob = b; return origURL(b) }
    HTMLAnchorElement.prototype.click = function () { name = this.download }
    document.querySelector('[data-test="screenshot"]').click()
    await new Promise((r) => setTimeout(r, 800))
    HTMLAnchorElement.prototype.click = origClick
    URL.createObjectURL = origURL
    if (!blob) return 'no download'
    const b = await blob.arrayBuffer()
    const sig = [...new Uint8Array(b.slice(1, 4))].map((c) => String.fromCharCode(c)).join('')
    return name + ' ' + b.byteLength + ' bytes ' + sig
  })()`);
  check("screenshot", / PNG$/.test(out.screenshot), out.screenshot);

  // 布局选 4 回到宫格
  await click('[data-test="layout-4"]');
  check(
    "layout back to grid",
    (await waitFor(
      `location.search === '' && !!document.querySelector('[data-test^="tile-"]')`,
    )) >= 0,
  );

  // 模拟防 WebRTC 泄漏的扩展：页面加载后删掉 RTCPeerConnection，宫格改用 LL-HLS（最多 2 格，其余截图）
  await click(
    `[data-test="tile-${target.id}"] [data-test="enlarge-${target.id}"]`,
  );
  await waitFor(`!!document.querySelector('[data-test="back"]')`);
  await evaluate(
    `delete window.RTCPeerConnection; window.RTCPeerConnection = undefined; true`,
  );
  await click('[data-test="back"]');
  out.hlsMs = await waitFor(
    `[...document.querySelectorAll('[data-test^="tile-"]')].some((t) => t.dataset.state === 'playing' && t.querySelector('.tag'))`,
    30000,
  );
  await sleep(2000);
  out.hlsStates = await states();
  check("grid falls back to LL-HLS", out.hlsMs >= 0, out.hlsStates);
  await shot("03-grid-hls");

  // 手机：截图卡片，不拉流；点卡片进单画面
  await send("Emulation.setDeviceMetricsOverride", {
    width: 390,
    height: 844,
    deviceScaleFactor: 2,
    mobile: true,
  });
  await go("/live");
  await waitFor(`!!document.querySelector('[data-test^="card-"]')`);
  await sleep(1500);
  out.phoneCards = await evaluate(
    `document.querySelectorAll('[data-test^="card-"]').length`,
  );
  out.phoneVideos = await evaluate(`document.querySelectorAll('video').length`);
  check(
    "phone shows cards without streams",
    out.phoneCards > 0 && out.phoneVideos === 0,
    {
      cards: out.phoneCards,
      videos: out.phoneVideos,
    },
  );
  await shot("04-phone-cards");
  await click(`[data-test="card-${target.id}"]`);
  out.phoneSingleMs = await waitFor(
    `document.querySelector('[data-test="single"]')?.dataset.state === 'playing'`,
    20000,
  );
  check("phone card opens single view", out.phoneSingleMs >= 0);
  await shot("05-phone-single");
} finally {
  // 退出登录，不在“我的设备”里留下会话
  await evaluate(
    `fetch('/api/v1/auth/logout', { method: 'POST', headers: { 'X-CSRF-Token': document.cookie.match(/easyeye_csrf=([^;]+)/)?.[1] ?? '' } }).then((r) => r.status)`,
  ).catch(() => undefined);
  out.console = [...consoleLines].slice(0, 20);
  console.log(JSON.stringify(out, null, 2));
  ws.close();
  browser.kill();
}
process.exit(
  Object.values(out).some((v) => typeof v === "string" && v.startsWith("FAIL"))
    ? 1
    : 0,
);
