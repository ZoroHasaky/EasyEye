// “摄像头”管理页，作为添加摄像头向导的背景。页面中需要有 <div id="page"></div>。
document.getElementById('page').innerHTML = `
<header class="topbar">
  <div class="brand"><img src="../assets/logo.svg" alt=""><b>易家看</b><span>EasyEye</span></div>
  <nav class="nav">
    <a><i data-i="video"></i>实时预览</a><a><i data-i="history"></i>录像回放</a>
    <a class="on"><i data-i="cctv"></i>摄像头</a><a><i data-i="users"></i>家庭成员</a><a><i data-i="server"></i>系统</a>
  </nav>
  <div class="right"><span class="chip"><i data-i="home" class="s"></i>我的家</span><div class="row"><div class="avatar">爸</div><span>爸爸</span></div></div>
</header>
<main class="main" style="height:calc(100% - 56px)">
  <div class="page-title"><h1>摄像头</h1><span class="faint">共 8 台 · 7 台在线</span><span class="spacer"></span>
    <button class="btn ghost"><i data-i="home" class="s"></i>管理房间</button><button class="btn primary"><i data-i="plus" class="s"></i>添加摄像头</button></div>
  <div class="card"><table class="table"><thead><tr><th>摄像头</th><th>房间</th><th>状态</th><th>主码流</th><th>录像</th><th>保留</th><th>移动侦测</th><th></th></tr></thead><tbody>
  ${CAMS.map((c) => `<tr><td><div class="row"><div class="cam-item" style="padding:0"><div class="thumb${c.ir ? ' ir' : ''}${c.flip ? ' flip' : ''}">${sceneImg(c)}</div></div><b>${c.name}</b></div></td>
    <td>${c.room}</td><td>${c.st === 'on' ? '<span class="tag green">在线</span>' : c.st === 'off' ? '<span class="tag red">离线</span>' : '<span class="tag amber">连接中</span>'}</td>
    <td class="muted">${c.codec} · ${c.res}</td><td><span class="switch on"></span></td><td>30 天</td><td><span class="switch${c.name === '车位' ? '' : ' on'}"></span></td>
    <td><span class="btn text sm">编辑</span></td></tr>`).join('')}
  </tbody></table></div>
</main>`;
