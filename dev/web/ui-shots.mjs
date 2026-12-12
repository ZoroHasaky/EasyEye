// 用无头 Edge 给 Web 界面的各个页面截图：桌面 / 手机两种窗口、浅色 / 深色两种主题，改界面时用来逐页看效果。
// 截图保存到 dev/data/ui-shots/<页面>-<desktop|phone>-<light|dark>.png，最后打印页面上出现过的报错。
//
// 用法：
//   EASYEYE_URL=http://127.0.0.1:5173 EASYEYE_PASS=... node dev/web/ui-shots.mjs [页面...]
//   EASYEYE_URL 可以是 vite 开发服务器（在 web 目录下 EASYEYE_DEV_API=http://<服务器>:8800 pnpm dev），
//   也可以是部署好的实例。不写页面时截全部；VARIANTS=desktop-light,phone-dark 只截其中几种。
// 页面：login live single playback cameras members system account
import { spawn } from "node:child_process";
import { mkdirSync, mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";

const origin = process.env.EASYEYE_URL || "http://127.0.0.1:5173";
const user = process.env.EASYEYE_USER || "admin";
const pass = process.env.EASYEYE_PASS;
if (!pass) throw new Error("set EASYEYE_PASS");
const edge =
  process.env.EDGE ||
  "C:/Program Files (x86)/Microsoft/Edge/Application/msedge.exe";
const shots = process.env.SHOTS_DIR || "dev/data/ui-shots";
mkdirSync(shots, { recursive: true });
const port = 9341;
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

const VIEWPORTS = {
  desktop: { width: 1440, height: 900, deviceScaleFactor: 1, mobile: false },
  phone: { width: 390, height: 844, deviceScaleFactor: 2, mobile: true },
};
const wantedVariants = (
  process.env.VARIANTS || "desktop-light,desktop-dark,phone-light,phone-dark"
).split(",");
const wantedPages = process.argv.slice(2);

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
// 等某个条件成立；超时返回 false
const waitFor = async (expr, ms = 15000) => {
  const t0 = Date.now();
  while (Date.now() - t0 < ms) {
    if (await evaluate(expr).catch(() => false)) return true;
    await sleep(100);
  }
  return false;
};
// 在 Naive UI 的输入框里输入：设置值并触发 input 事件
const typeInto = (sel, value) =>
  evaluate(
    `(() => { const el = document.querySelector('${sel} input'); el.value = ${JSON.stringify(value)}; el.dispatchEvent(new Event('input', { bubbles: true })); return true })()`,
  );
const click = (sel) =>
  evaluate(
    `(() => { const el = document.querySelector('${sel}'); if (!el) return false; el.click(); return true })()`,
  );
const go = (path) => send("Page.navigate", { url: origin + path });

await send("Page.enable");
await send("Runtime.enable");

// 有画面的页面等播放器出画面（最多 12 秒），再多等一会儿让画面稳定
const playing = `(() => { const v = [...document.querySelectorAll('video')]; return v.length > 0 && v.some((x) => !x.paused && x.readyState >= 3) })()`;
const PAGES = {
  login: {
    path: "/login",
    ready: `!!document.querySelector('[data-test="username"]')`,
    anonymous: true,
  },
  live: { path: "/live", ready: playing, settle: 2500 },
  single: {
    path: (ids) => `/live?camera=${ids[0]}`,
    ready: playing,
    settle: 1500,
  },
  playback: {
    path: (ids) => `/playback/${ids[0]}`,
    ready: playing,
    settle: 1500,
  },
  cameras: {
    path: "/cameras",
    ready: `!!document.querySelector('[data-test^="row-"]')`,
    settle: 800,
  },
  members: {
    path: "/members",
    ready: `!!document.querySelector('[data-test^="member-"]')`,
    settle: 300,
  },
  system: {
    path: "/system",
    ready: `!!document.querySelector('[data-test^="sys-row-"]')`,
    settle: 300,
  },
  account: {
    path: "/account",
    ready: `!!document.querySelector('[data-test="about"]')`,
    settle: 300,
  },
};
const pages = Object.entries(PAGES).filter(
  ([name]) => !wantedPages.length || wantedPages.includes(name),
);

async function setVariant(variant) {
  const [size, theme] = variant.split("-");
  await send("Emulation.setDeviceMetricsOverride", VIEWPORTS[size]);
  await send("Emulation.setTouchEmulationEnabled", {
    enabled: size === "phone",
  });
  // 主题默认跟随系统，所以切换系统的深浅色就行
  await send("Emulation.setEmulatedMedia", {
    features: [{ name: "prefers-color-scheme", value: theme }],
  });
}
async function capture(name, page, ids, variant) {
  await setVariant(variant);
  await go(typeof page.path === "function" ? page.path(ids) : page.path);
  const ok = await waitFor(page.ready, 12000);
  await sleep(page.settle ?? 300);
  // PRE：截图前在页面里执行的表达式（例如点开一个弹出的面板）
  if (process.env.PRE) {
    await evaluate(process.env.PRE).catch((e) =>
      console.log("     PRE: " + e.message),
    );
    await sleep(400);
  }
  const { data } = await send("Page.captureScreenshot", { format: "png" });
  const file = join(
    shots,
    `${name}${process.env.SUFFIX ? "-" + process.env.SUFFIX : ""}-${variant}.png`,
  );
  writeFileSync(file, Buffer.from(data, "base64"));
  console.log(`${ok ? "ok  " : "WAIT"} ${file}`);
  // PROBE：截图后在页面里执行的表达式，打印结果（例如量一下元素的位置和大小）
  if (process.env.PROBE)
    console.log(
      "     " +
        JSON.stringify(
          await evaluate(process.env.PROBE).catch((e) => e.message),
        ),
    );
}

try {
  for (const [name, page] of pages.filter(([, p]) => p.anonymous)) {
    for (const variant of wantedVariants)
      await capture(name, page, [], variant);
  }
  const rest = pages.filter(([, p]) => !p.anonymous);
  if (rest.length) {
    await setVariant("desktop-light");
    await go("/login");
    await waitFor(`!!document.querySelector('[data-test="username"]')`);
    await typeInto('[data-test="username"]', user);
    await typeInto('[data-test="password"]', pass);
    await click('[data-test="submit"]');
    if (!(await waitFor(`location.pathname === '/live'`)))
      throw new Error("login failed");
    const ids = await evaluate(
      `fetch('/api/v1/cameras').then((r) => r.json()).then((list) => list.filter((c) => c.enabled && c.status?.online).map((c) => c.id))`,
    );
    for (const [name, page] of rest) {
      for (const variant of wantedVariants)
        await capture(name, page, ids, variant);
    }
    // 退出登录，不在“我的设备”里留下一串会话
    await evaluate(
      `fetch('/api/v1/auth/logout', { method: 'POST', headers: { 'X-CSRF-Token': document.cookie.match(/easyeye_csrf=([^;]+)/)?.[1] ?? '' } }).then((r) => r.status)`,
    );
  }
} finally {
  if (consoleLines.size)
    console.log("console:\n  " + [...consoleLines].join("\n  "));
  ws.close();
  browser.kill();
}
