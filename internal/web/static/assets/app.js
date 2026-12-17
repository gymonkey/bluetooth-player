/* SoundIsle 声屿 · 前端逻辑
 * 所有状态来自服务端快照（REST + WebSocket），本页不合成音频。
 */
'use strict';

const $ = id => document.getElementById(id);

/* ---------- 图标 ---------- */
const paths = {
grid:'M4 3h5q1 0 1 1v5q0 1-1 1H4q-1 0-1-1V4q0-1 1-1Zm11 0h5q1 0 1 1v5q0 1-1 1h-5q-1 0-1-1V4q0-1 1-1ZM4 14h5q1 0 1 1v5q0 1-1 1H4q-1 0-1-1v-5q0-1 1-1Zm11 0h5q1 0 1 1v5q0 1-1 1h-5q-1 0-1-1v-5q0-1 1-1Z',
music:'M9 17.5V5l12-2v12.5M9 9l12-2M9 17.5a3.5 3 0 1 1-7 0 3.5 3 0 1 1 7 0M21 15.5a3.5 3 0 1 1-7 0 3.5 3 0 1 1 7 0',
bt:'m5 6 14 12-7 5V1l7 5L5 18',settings:'m10 2-.7 2.4-2 .99-2.47-.52-2.16 3.7 1.75 1.87v3.12l-1.75 1.87 2.16 3.7 2.47-.52 2 .99L10 22h4l.7-2.4 2-.99 2.47.52 2.16-3.7-1.75-1.87v-3.12l1.75-1.87-2.16-3.7-2.47.52-2-.99L14 2zM15.4 12a3.4 3.4 0 1 1-6.8 0 3.4 3.4 0 1 1 6.8 0',
queue:'M3 5h17M3 11h11M3 17h7m8-5v6a2.8 2.5 0 1 1-2-2.4l2 .2M18 11l3 1',
speaker:'M6 2h12q2 0 2 2v16q0 2-2 2H6q-2 0-2-2V4q0-2 2-2Zm10 12.5a4 4 0 1 1-8 0 4 4 0 1 1 8 0M11.5 6h1',swap:'M3 8h18l-4-4M21 16H3l4 4',heart:'M20.6 5.7a5.4 5.4 0 0 0-7.7 0l-.9 1-.9-1a5.45 5.45 0 0 0-7.7 7.7L12 21.5l8.6-8.1a5.5 5.5 0 0 0 0-7.7Z',
shuffle:'M3 6h2c6 0 8 12 14 12h2m-4-4 4 4-4 4M3 18h2q2 0 4-3m5-6q2-3 5-3h2m-4-4 4 4-4 4',repeat:'m15 2 4 4-4 4M19 6H7a4 4 0 0 0-4 4v3m6 9-4-4 4-4m-4 4h12a4 4 0 0 0 4-4v-3',one:'m15 2 4 4-4 4M19 6H7a4 4 0 0 0-4 4v3m6 9-4-4 4-4m-4 4h12a4 4 0 0 0 4-4v-3M11 11l1.8-1v4.5',
prev:'M4 5.5a1.5 1.5 0 0 1 3 0v13a1.5 1.5 0 0 1-3 0Zm4 7.8q-1.4-1.3 0-2.6L18 4.4q2-1.2 2 1.2v12.8q0 2.4-2 1.2Z',play:'M5.7 4.4q0-3.4 3-1.7l12.1 7.5q2.7 1.7 0 3.5L8.7 21q-3 1.9-3-1.5Z',pause:'M5 5q0-1.5 1.5-1.5h2Q10 3.5 10 5v14q0 1.5-1.5 1.5h-2Q5 20.5 5 19ZM14 5q0-1.5 1.5-1.5h2Q19 3.5 19 5v14q0 1.5-1.5 1.5h-2Q14 20.5 14 19Z',
volume:'M3 9v6h4l5 5V4L7 9ZM16 8q4 4 0 8m3-11q7 7 0 14',mute:'M3 9v6h4l5 5V4L7 9Zm13 1 6 6m0-6-6 6',folder:'M2 6a2 2 0 0 1 2-2h5l2 2h9a2 2 0 0 1 2 2v10q0 2-2 2H4q-2 0-2-2ZM2 9h20',
search:'M18 10.5a7.5 7.5 0 1 1-15 0 7.5 7.5 0 1 1 15 0ZM16 16l5 5',sort:'M3 6h11M3 12h8M3 18h5m10-13v15l-4-4m4 4 4-4',more:'M5 12h.05M12 12h.05M19 12h.05',x:'M6 6l12 12M6 18 18 6',info:'M22 12a10 10 0 1 1-20 0 10 10 0 1 1 20 0M12 11v5m0-9v.2',server:'M4 4h16a2 2 0 0 1 2 2v4q0 2-2 2H4q-2 0-2-2V6a2 2 0 0 1 2-2ZM4 12h16q2 0 2 2v4q0 2-2 2H4q-2 0-2-2v-4q0-2 2-2ZM6 8h1m-1 8h1',scan:'M4 12a8 8 0 0 1 14-5l3 3M21 4v6h-6M20 12a8 8 0 0 1-14 5l-3-3m0 6v-6h6',check:'M4 13l5 5L20 6',head:'M3 15v-3a9 9 0 0 1 18 0v3M3 14q0-2 2-2h2v9H5q-2 0-2-2Zm18 0q0-2-2-2h-2v9h2q2 0 2-2Z'};
function icon(n){return '<svg aria-hidden="true" viewBox="0 0 24 24" '+(['play','prev','pause','stop'].includes(n)?'class="fill"':'')+'><path '+(n==='next'?'transform="translate(24,0) scale(-1,1)"':n==='more'?'style="stroke-width:3.5"':'')+' d="'+paths[n==='next'?'prev':n]+'"/></svg>'}
document.querySelectorAll('[data-i]').forEach(e=>e.outerHTML=icon(e.dataset.i));

/* ---------- 小工具 ---------- */
const esc = x => String(x ?? '').replace(/[&<>"']/g, s => ({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[s]));
const time = t => { if (!Number.isFinite(t) || t < 0) return '--:--'; return [Math.floor(t/60), Math.floor(t%60)].map(v => String(v).padStart(2,'0')).join(':'); };
const hash = s => { let h = 2166136261; for (let i = 0; i < s.length; i++) { h ^= s.charCodeAt(i); h = Math.imul(h, 16777619); } return h >>> 0; };
const button = (a,title,i='',cl='outline',value='') => '<button class="'+cl+'" data-do="'+a+'" data-id="'+esc(value)+'">'+(i?icon(i):'')+title+'</button>';
const ib = (a,label,i,id='',cl='') => '<button aria-label="'+esc(label)+'" title="'+esc(label)+'" class="ic '+cl+'" data-do="'+a+'" data-id="'+esc(id)+'">'+icon(i)+'</button>';

/* ---------- 全局状态 ---------- */
let S = null;                 // 服务端快照
let lib = [];                 // 曲库列表
let libRoot = '';
let view = 'home', filter = 'all', sort = 'default';
let popup = '';               // 当前弹窗类型
let showPos = 0;              // 本地展示进度（每 250ms 插值）
let lastVol = 65;
let wsOK = false;
let tracks = {};              // id -> track
const wave = $('wave'), dlg = $('dialog'), pop = $('pop');
let toastTimer, volTimer, searchTimer, dragPos = null;

/* ---------- API ---------- */
async function api(path, opts = {}) {
  const init = { method: opts.method || 'GET', headers: {} };
  if (opts.body !== undefined) { init.headers['Content-Type'] = 'application/json'; init.body = JSON.stringify(opts.body); }
  const res = await fetch(path, init);
  let data = null;
  try { data = await res.json(); } catch { /* 忽略 */ }
  if (!res.ok) {
    const msg = data && data.error ? data.error.message : '请求失败（' + res.status + '）';
    const err = new Error(msg);
    err.code = data && data.error ? data.error.code : 'ERROR';
    throw err;
  }
  return data;
}

/* ---------- WebSocket ---------- */
let ws = null, wsTimer = null;
function connectWS() {
  clearTimeout(wsTimer);
  const proto = location.protocol === 'https:' ? 'wss' : 'ws';
  try { ws = new WebSocket(proto + '://' + location.host + '/api/events'); } catch { return schedule(); }
  ws.onopen = () => { wsOK = true; $('wsdot').style.background = '#32ac72'; };
  ws.onclose = () => { wsOK = false; $('wsdot').style.background = '#c8563b'; schedule(); };
  ws.onerror = () => ws.close();
  ws.onmessage = e => {
    let msg; try { msg = JSON.parse(e.data); } catch { return; }
    if (msg.type === 'state' && msg.state) applyState(msg.state);
    else if (msg.type === 'notice' && msg.text) toast(msg.text);
  };
  function schedule() { wsTimer = setTimeout(connectWS, 2000); }
}

/* ---------- 状态应用 ---------- */
function applyState(next) {
  S = next;
  $('hostname').textContent = S.hostname || 'music-server';
  if (S.player && S.player.positionSec !== undefined) showPos = S.player.positionSec;
  refreshLibraryMeta();
  render();
}

function refreshLibraryMeta() {
  if (S && S.libraryTotal !== lib.length || S && S.libraryScanning) return fetchLibrary();
}

async function fetchLibrary() {
  try {
    const d = await api('/api/media?pageSize=500');
    lib = d.tracks || []; libRoot = d.root || '';
    lib.forEach(t => tracks[t.id] = t);
    renderList();
    if (popup === 'queue') showQueue();
  } catch (e) { /* 服务未就绪时静默 */ }
}

/* ---------- 渲染 ---------- */
function render() {
  renderPlayer();
  renderOutput();
  renderList();
  if (view === 'devices') renderDevicesSection();
  if (dlg.open) {
    if (popup === 'devices') $('dbody').innerHTML = devicesBody();
    if (popup === 'queue') showQueue(true);
    if (popup === 'settings') showSettings(true);
  }
}

function coverSrc(t) {
  if (!t) return placeholderCover('x');
  return '/api/media/' + encodeURIComponent(t.id) + '/cover';
}
function coverImg(t, cls) {
  return '<img ' + (cls ? 'class="' + cls + '" ' : '') + 'alt="" src="' + coverSrc(t) + '" data-fallback="' + esc(t ? t.id : 'x') + '">';
}
function placeholderCover(seed) {
  const h = hash(seed);
  const hue1 = h % 360, hue2 = (h >> 9) % 360;
  const bars = Array.from({length: 12}, (_, i) => {
    const hh = 12 + (hash(seed + i) % 34);
    return '<rect x="' + (34 + i * 13) + '" y="' + (128 - hh) + '" width="7" height="' + hh + '" rx="3.5" fill="rgba(255,255,255,.75)"/>';
  }).join('');
  const svg = '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 200 200">' +
    '<defs><linearGradient id="g" x1="0" y1="0" x2="1" y2="1">' +
    '<stop stop-color="hsl(' + hue1 + ',52%,62%)"/><stop offset="1" stop-color="hsl(' + hue2 + ',48%,38%)"/>' +
    '</linearGradient></defs><rect width="200" height="200" fill="url(#g)"/>' + bars + '</svg>';
  return 'data:image/svg+xml,' + encodeURIComponent(svg);
}
document.addEventListener('error', e => {
  const img = e.target;
  if (img.tagName === 'IMG' && img.dataset.fallback !== undefined) {
    img.src = placeholderCover(img.dataset.fallback);
    delete img.dataset.fallback;
  }
}, true);

function renderPlayer() {
  const t = S ? S.player.track : null, p = S ? S.player : null;
  if (t) {
    $('art').src = coverSrc(t);
    $('art').dataset.fallback = t.id;
    $('song').textContent = t.title;
    $('desc').textContent = t.artist + '  ·  ' + t.album;
    $('fav').classList.toggle('liked', !!t.favorite);
    $('fav').setAttribute('aria-pressed', !!t.favorite);
    $('fav').title = t.favorite ? '取消收藏' : '收藏';
  } else {
    $('art').src = placeholderCover('empty');
    delete $('art').dataset.fallback;
    $('song').textContent = '未选择曲目';
    $('desc').textContent = '从下方音乐库选择歌曲';
  }
  const dur = p ? p.durationSec : 0;
  $('total').textContent = time(dur);
  const playing = p && p.state === 'playing';
  $('signal').classList.toggle('live', playing);
  $('play').innerHTML = icon(playing ? 'pause' : 'play');
  $('play').setAttribute('aria-label', playing ? '暂停' : '播放');
  $('play').title = playing ? '暂停' : '播放';
  $('shuffle').classList.toggle('on', !!(p && p.shuffle));
  $('shuffle').setAttribute('aria-pressed', !!(p && p.shuffle));
  $('repeat').innerHTML = icon(p && p.mode === 'repeat-one' ? 'one' : 'repeat');
  $('repeat').title = repeatNames[p ? p.mode : 'order'];
  $('repeat').classList.toggle('on', !!(p && p.mode !== 'order'));
  drawWave();
}

const repeatNames = {order:'顺序播放', 'repeat-all':'列表循环', 'repeat-one':'单曲循环'};
let waveSeed = null;
function drawWave() {
  const t = S ? S.player.track : null;
  const dur = S && S.player ? Math.max(S.player.durationSec, 0) : 0;
  const seed = t ? t.id : 'none';
  if (seed !== waveSeed) {
    waveSeed = seed;
    let h = hash(seed) || 1;
    const rand = () => { h = (h * 16807) % 2147483647; return h / 2147483647; };
    let html = '';
    for (let i = 0; i < 100; i++) {
      const height = Math.round(13 + (38 + 24 * Math.sin(i * .46) + 19 * Math.sin(i * .17) + 14 * rand()) * (.32 + .68 * rand()));
      html += '<i style="height:' + height + '%"></i>';
    }
    wave.innerHTML = html;
  }
  const pos = dragPos ?? showPos;
  const ratio = dur > 0 ? Math.min(1, pos / dur) : 0;
  wave.setAttribute('aria-valuemax', Math.ceil(dur));
  wave.setAttribute('aria-valuenow', Math.floor(pos));
  wave.setAttribute('aria-valuetext', time(pos));
  const bars = wave.children;
  const filled = Math.round(ratio * bars.length);
  for (let i = 0; i < bars.length; i++) bars[i].classList.toggle('done', i < filled);
  $('elapsed').textContent = time(pos);
}

function deviceStateText(d) {
  if (!d) return '请选择蓝牙音箱';
  switch (d.state) {
    case 'pairing': return '<span class="scanning">' + icon('scan') + esc(d.message || '正在配对…') + '</span>';
    case 'connecting': return '<span class="scanning">' + icon('scan') + esc(d.message || '正在连接…') + '</span>';
    case 'waiting-output': return '<span class="scanning">' + icon('scan') + esc(d.message || '正在准备音频输出…') + '</span>';
    case 'ready': return '<span class="tag"><b class="dot"></b>已连接</span><span>·</span>蓝牙 A2DP';
    case 'disconnected': return '<span class="errtext">连接已断开，播放已暂停</span>';
    case 'error': return '<span class="errtext">' + esc(d.error || '连接失败') + '</span>';
    default: return '请选择蓝牙音箱';
  }
}

function renderOutput() {
  const d = S ? S.device : null;
  const shown = d && d.state !== 'idle';
  $('product').classList.toggle('empty', !shown);
  $('product').innerHTML = shown ? productPicture(d.name) : icon('speaker');
  $('deviceName').textContent = shown ? d.name : '未连接设备';
  $('connection').innerHTML = deviceStateText(d);
  const p = S ? S.player : null;
  if (p) {
    $('volume').value = p.volume;
    $('volume').style.setProperty('--val', p.volume + '%');
    $('level').textContent = p.volume + '%';
    $('mute').innerHTML = icon(p.muted || p.volume === 0 ? 'mute' : 'volume');
    $('mute').setAttribute('aria-label', p.muted || p.volume === 0 ? '取消静音' : '静音');
    if (p.volume > 0) lastVol = p.volume;
  }
}

function productPicture(name) {
  if (/headphone|WH-|XM\d|buds|ear/i.test(name || '')) {
    return '<svg class="headphone" viewBox="0 0 120 100"><path d="M18 68V47a42 42 0 0 1 84 0v21" stroke="#444" stroke-width="9"/><rect x="9" y="48" width="28" height="47" rx="12" fill="#303033"/><rect x="83" y="48" width="28" height="47" rx="12" fill="#303033"/></svg>';
  }
  const id = hash(name || '') % 3;
  return `<svg class="altspk" viewBox="0 0 210 120" stroke="none"><defs><linearGradient id="skin${id}" x2="0" y2="1"><stop stop-color="#545961"/><stop offset=".5" stop-color="#292e35"/><stop offset="1" stop-color="#111216"/></linearGradient><pattern id="mesh${id}" width="3" height="3" patternUnits="userSpaceOnUse"><circle cx="1.5" cy="1.5" r=".88" fill="#101014"/></pattern></defs><rect x="7" y="10" width="196" height="100" rx="${id===1?40:20}" fill="url(#skin${id})"/><rect x="9" y="13" width="192" height="94" rx="${id===1?40:20}" fill="url(#mesh${id})"/><text x="105" y="69" font-weight="900" font-size="27" text-anchor="middle" fill="${id===2?'#eeeee9':'#ed5d27'}">${['♪','JBL','BOSE'][id]}</text></svg>`;
}

let listSig = '';
function renderList(force) {
  const key = $('search').value.trim().toLowerCase();
  const cur = S && S.player.trackId;
  const playing = S && S.player.state === 'playing';
  // 状态推送很频繁；列表内容没变时跳过重建，避免封面图反复重载
  const sig = [cur, playing, filter, sort, key, lib.map(t => t.id + (t.favorite ? '!' : '')).join(','), S && S.libraryScanning].join('|');
  if (!force && sig === listSig) return;
  listSig = sig;
  let rows = lib.filter(t => (filter === 'all' || (filter === 'fav' && t.favorite)) &&
    (!key || [t.title, t.artist, t.album].some(v => (v || '').toLowerCase().includes(key))));
  if (sort !== 'default') rows = rows.slice().sort((a, b) => sort === 'duration' ? a.durationSec - b.durationSec : String(a[sort] || '').localeCompare(String(b[sort] || ''), 'zh-CN'));
  $('count').textContent = (S && S.libraryScanning ? '扫描中… ' : '') + lib.length + ' 首';
  $('tabs').innerHTML = [['all','全部音乐'],['fav','我的收藏']].map(([id,label]) => button('filter', label, '', filter === id ? 'on' : '', id)).join('');
  $('list').innerHTML = rows.map((t, n) => `<div class="listrow ${cur === t.id ? 'current' : ''}">
    <div class="num">${cur === t.id ? '<span class="indicator ' + (playing ? 'live' : '') + '"><b></b><b></b><b></b><b></b></span>' : String(n + 1).padStart(2, '0')}</div>
    <button class="cell" data-do="select" data-id="${esc(t.id)}" title="${esc(t.title)}">${coverImg(t)}<span class="ellipsis">${esc(t.title)}<small class="smallonly ellipsis">${esc(t.artist)}</small></span></button>
    <span class="ellipsis desktop">${esc(t.artist)}</span><span class="ellipsis desktop">${esc(t.album)}</span>
    <span class="duration">${time(t.durationSec)}</span>
    <div class="row actions">${ib('favorite', t.favorite ? '取消收藏' : '收藏', 'heart', t.id, 'like ' + (t.favorite ? 'liked' : ''))}${ib('more', '更多操作', 'more', t.id)}</div>
  </div>`).join('') || '<div class="emptybox">' + icon('music') + (S && S.libraryScanning ? '正在扫描音乐目录…' : key ? '没有匹配的歌曲' : filter === 'fav' ? '点击歌曲旁的爱心即可收藏' : '曲库为空，请把 MP3 放入服务器音乐目录后点「重新扫描」') + '</div>';
}

/* ---------- 蓝牙设备视图 ---------- */
function oneDevice(d, isBusy) {
  const active = S && S.device && S.device.id === d.id && S.device.state !== 'idle';
  let sub;
  if (active) {
    const st = S.device.state;
    sub = (st === 'ready') ? '已连接 · 音频输出已就绪' :
      (st === 'disconnected') ? '连接已断开' :
      (st === 'error') ? '<span class="errtext">' + esc(S.device.error || '失败') + '</span>' :
      '<span class="scanning">' + icon('scan') + esc(S.device.message || '正在连接…') + '</span>';
  } else {
    sub = d.connected ? '已连接' : d.paired ? '已配对' : '可配对';
  }
  let actions = '';
  if (!isBusy) {
    if (active && S.device.state === 'ready') actions = button('disconnect', '断开', '', 'outline', d.id);
    else if (!active || S.device.state === 'disconnected' || S.device.state === 'error') actions = button('connect', d.paired ? '连接' : '配对并连接', '', 'outline', d.id);
  }
  return `<div class="item between"><div class="row"><span class="iconbox">${icon(/headphone|WH-|XM\d/i.test(d.name)?'head':'speaker')}</span><div><strong>${esc(d.name)}</strong><small>${sub}</small></div></div>${actions}</div>`;
}

function devicesBody() {
  const btOK = S && S.services.bluetooth === 'ok';
  let html = '';
  if (!btOK) html += '<div class="offbanner">' + esc((S && S.services.bluetoothReason) || '蓝牙子系统不可用') + '<br>请确认宿主机已安装并启动 bluetoothd，且应用有权访问系统 D-Bus。</div>';
  else if (lib.length === 0 && !S.devices.length) html += '<div class="hint">点击下方「扫描设备」寻找附近的蓝牙音箱。</div>';

  const busyStates = ['pairing', 'connecting', 'waiting-output'];
  const busy = S && S.device && busyStates.includes(S.device.state);
  const activeDev = S && S.device && S.devices.find(d => d.id === S.device.id);
  if (activeDev) html += '<div class="btbox">' + oneDevice(activeDev, false) + '</div>';
  else if (!busy && btOK) html += '<div class="btbox">未连接音箱，播放已暂停</div>';

  const others = (S ? S.devices : []).filter(d => !S.device || S.device.id !== d.id || S.device.state === 'idle');
  html += '<div class="between deviceTitle">可用设备' +
    (busy ? '' : S && S.scanning ? '<span class="row accent"><span class="spin">' + icon('scan') + '</span>扫描中…</span>' : button('scan', '扫描设备', 'scan', 'inlinebtn')) + '</div>';
  html += others.map(d => oneDevice(d, false)).join('') || (S && S.scanning ? '' : '<div class="hint">暂无其他设备，试试「扫描设备」。</div>');
  return html;
}

function renderDevicesSection() {
  $('devices').innerHTML = '<div class="panel card"><h2 class="row">' + icon('bt') + '蓝牙设备</h2>' + devicesBody() + '</div>';
}

/* ---------- 弹窗 ---------- */
function modal(title, body, kind = '') {
  popup = kind;
  $('dtitle').textContent = title;
  $('dbody').innerHTML = body;
  if (!dlg.open) dlg.showModal();
}
function close() { dlg.close(); popup = ''; }

function showQueue(keep) {
  const items = (S ? S.queue : []).map(id => tracks[id]).filter(Boolean);
  const cur = S ? S.player.trackId : '';
  modal('播放队列 · ' + items.length + ' 首',
    items.map(t => '<div class="item between"><button class="row" data-do="select" data-id="' + esc(t.id) + '">' + coverImg(t) +
      '<span class="ellipsis" style="text-align:left"><strong class="ellipsis ' + (t.id === cur ? 'accent' : '') + '">' + esc(t.title) + '</strong><small>' + esc(t.artist) + ' · ' + time(t.durationSec) + '</small></span></button>' +
      (t.id === cur ? '<span class="accent">' + (S.player.state === 'playing' ? '播放中' : '当前曲目') + '</span>' : ib('remove', '移出队列', 'x', t.id)) + '</div>').join('') +
    button('stop', '停止播放', 'stop', 'outline part wide'), 'queue');
  if (!keep) { /* 首次打开 */ }
}

function showTrackDetail(t) {
  modal('歌曲信息',
    '<div class="row">' + coverImg(t) + '<div style="overflow-wrap:anywhere"><strong>' + esc(t.title) + '</strong><p>' + esc(t.artist) + '</p></div></div>' +
    '<div class="item between">专辑<span>' + esc(t.album) + '</span></div>' +
    '<div class="item between">时长<span>' + time(t.durationSec) + '</span></div>' +
    '<div class="item between">文件<span>' + esc(libRoot + '/' + t.path) + '</span></div>');
}

function showSettings() {
  const p = S ? S.player : {mode:'order', shuffle:false, autoResume:true};
  modal('播放设置',
    '<label class="item between"><div><strong>切换音箱后继续播放</strong><small>等待新设备的音频输出就绪</small></div><input type="checkbox" id="resume" class="toggle" ' + (p.autoResume ? 'checked' : '') + '></label>' +
    '<div class="item between"><strong>播放模式</strong><span class="row">' + esc(repeatNames[p.mode]) + (p.shuffle ? ' · 随机' : '') + button('repeat', '切换', 'repeat') + '</span></div>' +
    '<div class="item between">服务与主机状态' + button('about', '查看', 'info') + '</div>' +
    '<p class="hint">按空格键播放或暂停，左右方向键快退或快进 5 秒。队列、收藏与音量保存在服务器上。</p>' +
    button('close', '完成', '', 'primary wide'), 'settings');
  $('resume').onchange = e => api('/api/player/mode', {method: 'PUT', body: {autoResume: e.target.checked}}).catch(toastErr);
}

function showAbout() {
  const svc = S ? S.services : {};
  const line = (ok, label, extra) => '<div class="item between"><strong>' + label + '</strong><span class="' + (ok ? 'oktext' : 'errtext') + '">' + (ok ? '正常' : '不可用') + (extra ? ' · ' + esc(extra) : '') + '</span></div>';
  const mpvName = {running:'运行中', restarting:'重启中', failed:'启动失败', stopped:'未运行'}[svc.player] || '未知';
  modal('服务状态',
    '<div class="pref">连接服务器上的播放器，声音由服务器发送到所选蓝牙音箱。关闭本页面后播放继续。</div>' +
    '<div class="item between"><strong>主机</strong><span>' + esc(S ? S.hostname : '-') + '</span></div>' +
    line(svc.bluetooth === 'ok', '蓝牙管理 BlueZ / D-Bus', svc.bluetooth === 'ok' ? '' : (svc.bluetoothReason || '')) +
    '<div class="item between"><strong>播放引擎 mpv</strong><span class="' + (svc.player === 'running' ? 'oktext' : 'errtext') + '">' + esc(mpvName) + '</span></div>' +
    '<div class="item between"><strong>音频输出</strong><span>' + esc(svc.audioBackend || '-') + '</span></div>' +
    '<div class="item between"><strong>服务器音乐目录</strong><span style="overflow-wrap:anywhere">' + esc(libRoot || '-') + '</span></div>' +
    '<div class="item between"><strong>曲库</strong><span>' + (S ? S.libraryTotal : 0) + ' 首</span></div>' +
    '<p class="hint">状态版本 r' + (S ? S.revision : 0) + ' · 界面与服务端' + (wsOK ? '实时同步' : '未连接（重试中）') + '</p>' +
    button('close', '知道了', '', 'primary wide'));
}

/* ---------- 交互 ---------- */
function toast(t) {
  clearTimeout(toastTimer);
  const n = $('toast');
  (dlg.open ? dlg : document.body).append(n);
  n.textContent = t;
  n.classList.add('show');
  toastTimer = setTimeout(() => n.classList.remove('show'), 2450);
}
function toastErr(e) { toast(e.message || String(e)); }

function navigate(v) {
  view = v;
  $('dashboard').hidden = v !== 'home';
  $('library').hidden = v === 'devices';
  $('devices').hidden = v !== 'devices';
  $('tabs').hidden = v !== 'library';
  document.querySelectorAll('nav button').forEach(b => b.classList.toggle('active', b.dataset.do === v));
  if (v === 'home') { filter = 'all'; $('search').value = ''; }
  render();
  window.scrollTo(0, 0);
}

async function playTrack(id) {
  try {
    await api('/api/player/play', {method: 'POST', body: {trackId: id}});
  } catch (e) {
    toastErr(e);
    if (e.code === 'OUTPUT_NOT_READY') deviceModal();
  }
}

function deviceModal() { modal('切换输出设备', devicesBody(), 'devices'); }

async function scanDevices() {
  try {
    await api('/api/bluetooth/scan', {method: 'POST'});
    toast('正在扫描附近的蓝牙设备…');
  } catch (e) { toastErr(e); }
}

async function connectDevice(id) {
  try {
    await api('/api/bluetooth/devices/' + encodeURIComponent(id) + '/connect', {method: 'POST'});
    if (popup === 'devices') setTimeout(() => { if (popup === 'devices') $('dbody').innerHTML = devicesBody(); }, 400);
  } catch (e) { toastErr(e); }
}

async function disconnectDevice(id) {
  try { await api('/api/bluetooth/devices/' + encodeURIComponent(id) + '/disconnect', {method: 'POST'}); }
  catch (e) { toastErr(e); }
}

function setPlayingVolume(v) {
  $('volume').value = v;
  $('volume').style.setProperty('--val', v + '%');
  $('level').textContent = v + '%';
  clearTimeout(volTimer);
  volTimer = setTimeout(() => api('/api/player/volume', {method: 'POST', body: {volume: Math.round(v)}}).catch(toastErr), 160);
}

document.addEventListener('click', async e => {
  const b = e.target.closest('[data-do]');
  pop.hidden = true;
  if (!b) return;
  const a = b.dataset.do, id = b.dataset.id;
  const t = tracks[id];
  switch (a) {
    case 'home': case 'library': case 'devices': navigate(a); break;
    case 'settings': showSettings(); break;
    case 'about': showAbout(); break;
    case 'switch': deviceModal(); break;
    case 'close': close(); break;
    case 'scan': scanDevices(); break;
    case 'connect': connectDevice(id); break;
    case 'disconnect': disconnectDevice(id); break;
    case 'play':
      if (!S || !S.device || S.device.state !== 'ready') { deviceModal(); break; }
      api('/api/player/toggle', {method: 'POST'}).catch(toastErr);
      break;
    case 'stop': api('/api/player/stop', {method: 'POST'}).catch(toastErr); close(); toast('已停止播放'); break;
    case 'select':
      close();
      if (view === 'library') navigate('home');
      if (S && S.player.trackId === id && S.player.state !== 'stopped') api('/api/player/toggle', {method: 'POST'}).catch(toastErr);
      else playTrack(id);
      break;
    case 'next': api('/api/player/next', {method: 'POST'}).catch(toastErr); break;
    case 'prev': api('/api/player/previous', {method: 'POST'}).catch(toastErr); break;
    case 'mute': {
      const p = S.player;
      api('/api/player/mute', {method: 'POST', body: {muted: !(p.muted || p.volume === 0)}}).catch(toastErr);
      break;
    }
    case 'shuffle': {
      const on = !S.player.shuffle;
      api('/api/player/mode', {method: 'PUT', body: {mode: S.player.mode, shuffle: on}}).then(() => toast(on ? '随机播放已开启' : '随机播放已关闭')).catch(toastErr);
      break;
    }
    case 'repeat': {
      const order = ['order', 'repeat-all', 'repeat-one'];
      const next = order[(order.indexOf(S.player.mode) + 1) % order.length];
      api('/api/player/mode', {method: 'PUT', body: {mode: next, shuffle: S.player.shuffle}}).then(() => toast(repeatNames[next])).catch(toastErr);
      break;
    }
    case 'fav': case 'favorite': {
      const cur = a === 'fav' ? S.player.track : t;
      if (!cur) break;
      api('/api/media/' + encodeURIComponent(cur.id) + '/favorite', {method: 'PUT', body: {favorite: !cur.favorite}}).catch(toastErr);
      break;
    }
    case 'queue': showQueue(); break;
    case 'remove': {
      const q = S.queue.filter(x => x !== id);
      api('/api/queue', {method: 'PUT', body: {trackIds: q}}).catch(toastErr);
      break;
    }
    case 'more':
      menu(b,
        (S.player.trackId === id ? button('toggle-current', S.player.state === 'playing' ? '暂停' : '播放', S.player.state === 'playing' ? 'pause' : 'play', '', id) : button('select', '播放', 'play', '', id)) +
        (S.player.trackId !== id ? button('upnext', '下一首播放', 'queue', '', id) : button('stop', '停止播放', 'stop')) +
        button('detail', '歌曲信息', 'info', '', id));
      break;
    case 'toggle-current': api('/api/player/toggle', {method: 'POST'}).catch(toastErr); break;
    case 'upnext': {
      const q = S.queue.filter(x => x !== id);
      q.splice(q.indexOf(S.player.trackId) + 1, 0, id);
      api('/api/queue', {method: 'PUT', body: {trackIds: q}}).then(() => toast('已设为下一首')).catch(toastErr);
      break;
    }
    case 'detail': if (t) showTrackDetail(t); break;
    case 'sort':
      menu(b, [['default','默认顺序'],['title','歌曲名称'],['artist','艺术家'],['duration','时长从短到长']].map(([k,name]) => button('order', name, k === sort ? 'check' : 'sort', '', k)).join(''));
      break;
    case 'order': sort = id; renderList(); break;
    case 'filter': filter = id; renderList(); break;
    case 'rescan':
      api('/api/media/rescan', {method: 'POST'}).then(() => toast('正在重新扫描音乐目录')).catch(toastErr);
      break;
  }
});

function menu(el, html) {
  pop.innerHTML = html;
  pop.hidden = false;
  const b = el.getBoundingClientRect();
  pop.style.left = Math.max(5, b.right - pop.offsetWidth) + 'px';
  pop.style.top = (b.bottom + pop.offsetHeight + 10 > innerHeight ? b.top - pop.offsetHeight - 5 : b.bottom + 5) + 'px';
}

/* ---------- 进度条拖拽 ---------- */
let dragging = false, wasPlaying = false;
function dragPosFromEvent(e) {
  const b = wave.getBoundingClientRect();
  return Math.min(1, Math.max(0, (e.clientX - b.left) / b.width)) * (S && S.player ? Math.max(S.player.durationSec, 0) : 0);
}
wave.onpointerdown = e => {
  if (!S || !S.player.track) return;
  wave.setPointerCapture(e.pointerId);
  dragging = true;
  wasPlaying = S.player.state === 'playing';
  dragPos = dragPosFromEvent(e);
  drawWave();
};
wave.onpointermove = e => {
  if (!dragging) return;
  const b = wave.getBoundingClientRect();
  wave.style.setProperty('--hover', Math.min(100, Math.max(0, (e.clientX - b.left) / b.width * 100)) + '%');
  dragPos = dragPosFromEvent(e);
  drawWave();
};
wave.onlostpointercapture = () => {
  dragging = false;
  if (dragPos !== null && S && S.player.track) {
    api('/api/player/seek', {method: 'POST', body: {positionSec: dragPos}}).catch(toastErr);
    if (!wasPlaying) showPos = dragPos;
  }
  dragPos = null;
  drawWave();
};
wave.onkeydown = e => {
  if (['ArrowLeft', 'ArrowRight'].includes(e.key)) {
    e.preventDefault();
    api('/api/player/seek', {method: 'POST', body: {positionSec: (dragPos ?? showPos) + (e.key === 'ArrowLeft' ? -5 : 5)}}).catch(toastErr);
  }
};

/* ---------- 音量与搜索 ---------- */
$('volume').oninput = e => setPlayingVolume(+e.target.value);
$('search').oninput = () => {
  clearTimeout(searchTimer);
  searchTimer = setTimeout(renderList, 200);
};

/* ---------- 键盘 ---------- */
document.addEventListener('keydown', e => {
  if (e.key === 'Escape') pop.hidden = true;
  if (dlg.open || e.target.closest('input,button,[role=slider]') || e.altKey || e.metaKey || e.ctrlKey) return;
  if (e.code === 'Space') {
    e.preventDefault();
    if (S && S.device && S.device.state === 'ready') api('/api/player/toggle', {method: 'POST'}).catch(toastErr);
    else deviceModal();
  }
  if (e.key === 'ArrowRight' || e.key === 'ArrowLeft') {
    e.preventDefault();
    api('/api/player/seek', {method: 'POST', body: {positionSec: showPos + (e.key === 'ArrowRight' ? 5 : -5)}}).catch(toastErr);
  }
});

/* ---------- 本地进度插值 ---------- */
setInterval(() => {
  if (!S || S.player.state !== 'playing' || dragging) return;
  const dur = Math.max(S.player.durationSec, 0);
  showPos = Math.min(dur, showPos + 0.25);
  drawWave();
}, 250);

dlg.addEventListener('click', e => {
  if (e.target === dlg) {
    const r = dlg.getBoundingClientRect();
    if (e.clientX < r.left || e.clientX > r.right || e.clientY < r.top || e.clientY > r.bottom) close();
  }
});
dlg.oncancel = () => popup = '';
window.addEventListener('scroll', () => pop.hidden = true);
window.addEventListener('resize', () => pop.hidden = true);
const compact = matchMedia('(max-width:430px)');
function shortHint() { $('search').placeholder = compact.matches ? '搜索音乐' : '搜索歌曲、艺术家或专辑'; }
compact.addEventListener('change', shortHint);

/* ---------- 启动 ---------- */
shortHint();
connectWS();
fetchLibrary();
api('/api/player/status').then(applyState).catch(() => toast('无法连接服务器，正在重试…'));
