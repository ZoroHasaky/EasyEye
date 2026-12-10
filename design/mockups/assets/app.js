// Android 渲染图共用的系统栏和底部导航。
function statusBar(dark) {
  return `<div class="statusbar${dark ? ' dark' : ''}"><span>16:05</span><span class="icons"><i data-i="wifi"></i><i data-i="signal"></i><i data-i="battery"></i></span></div>`;
}
function navBar(active) {
  const items = [['video', '实况'], ['history', '回放'], ['user', '我的']];
  return `<nav class="navbar">${items.map(([i, t]) => `<a class="${t === active ? 'on' : ''}"><span class="pill"><i data-i="${i}"></i></span>${t}</a>`).join('')}</nav><div class="gesture"></div>`;
}
function gestureBar(dark) {
  return `<div class="gesture${dark ? ' dark' : ''}"></div>`;
}
// 页面里写 <div data-slot="status|nav|gesture" data-arg="..."></div>，加载时替换。
document.querySelectorAll('[data-slot]').forEach((el) => {
  const a = el.dataset.arg;
  el.outerHTML = el.dataset.slot === 'status' ? statusBar(a === 'dark')
    : el.dataset.slot === 'nav' ? navBar(a) : gestureBar(a === 'dark');
});
