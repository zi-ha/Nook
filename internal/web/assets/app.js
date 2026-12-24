/* Nook web UI — vanilla JS SPA, no build step. */
(() => {
  'use strict';

  // ---------------------------------------------------------------------------
  // Icons & tiny helpers
  // ---------------------------------------------------------------------------
  const ICONS = {
    home: '<path d="m3 10.5 9-7.5 9 7.5"/><path d="M5 9.5V20h14V9.5"/><path d="M9.5 20v-6h5v6"/>',
    grid: '<rect x="3" y="3" width="7" height="7" rx="1.6"/><rect x="14" y="3" width="7" height="7" rx="1.6"/><rect x="3" y="14" width="7" height="7" rx="1.6"/><rect x="14" y="14" width="7" height="7" rx="1.6"/>',
    bookmark: '<path d="M6 3.5h12a1 1 0 0 1 1 1V21l-7-4-7 4V4.5a1 1 0 0 1 1-1Z"/>',
    folder: '<path d="M3 7a2 2 0 0 1 2-2h4l2 2.5h8a2 2 0 0 1 2 2V18a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V7Z"/>',
    settings: '<path d="M4 6h9M17 6h3M4 12h3M11 12h9M4 18h7M15 18h5"/><circle cx="15" cy="6" r="2"/><circle cx="9" cy="12" r="2"/><circle cx="13" cy="18" r="2"/>',
    search: '<circle cx="11" cy="11" r="7"/><path d="m20 20-3.2-3.2"/>',
    menu: '<path d="M4 7h16M4 12h16M4 17h16"/>',
    play: '<path d="M8 4.8v14.4l11-7.2L8 4.8Z" fill="currentColor" stroke="none"/>',
    check: '<path d="m5 12.5 4.5 4.5L19 7.5"/>',
    chevronRight: '<path d="m9 5 7 7-7 7"/>',
    chevronLeft: '<path d="m15 5-7 7 7 7"/>',
    plus: '<path d="M12 5v14M5 12h14"/>',
    refresh: '<path d="M20 11a8 8 0 0 0-14.5-4.5L4 8"/><path d="M4 4v4h4"/><path d="M4 13a8 8 0 0 0 14.5 4.5L20 16"/><path d="M20 20v-4h-4"/>',
    edit: '<path d="M4 20h4l10.5-10.5a2.1 2.1 0 0 0-3-3L5 17v3Z"/><path d="m13.5 7.5 3 3"/>',
    trash: '<path d="M4 7h16M9 7V4.5h6V7M6.5 7l1 13h9l1-13M10 11v5M14 11v5"/>',
    logout: '<path d="M10 4H5v16h5M15 8l4 4-4 4M19 12H9"/>',
    x: '<path d="M6 6l12 12M18 6 6 18"/>',
    key: '<circle cx="8" cy="15" r="4"/><path d="m11 12 8-8M16 7l2.5 2.5M13.5 9.5 16 12"/>',
    copy: '<rect x="8" y="8" width="11" height="11" rx="2"/><path d="M16 8V6a2 2 0 0 0-2-2H6a2 2 0 0 0-2 2v8a2 2 0 0 0 2 2h2"/>',
    arrowLeft: '<path d="M19 12H5M11 6l-6 6 6 6"/>',
    arrowRight: '<path d="M5 12h14M13 6l6 6-6 6"/>',
    clock: '<circle cx="12" cy="12" r="9"/><path d="M12 7v5l3 2"/>',
    book: '<path d="M4 5.5A2.5 2.5 0 0 1 6.5 3H20v16H6.5A2.5 2.5 0 0 0 4 21.5V5.5Z"/><path d="M4 19a2 2 0 0 1 2-2h14"/>',
    user: '<circle cx="12" cy="8" r="4"/><path d="M4.5 20a7.5 7.5 0 0 1 15 0"/>',
    users: '<circle cx="9" cy="8" r="3.5"/><path d="M2.5 20a6.5 6.5 0 0 1 13 0"/><path d="M16 5.2a3.5 3.5 0 0 1 0 5.6M18.5 20a6.5 6.5 0 0 0-2.4-4.9"/>',
    info: '<circle cx="12" cy="12" r="9"/><path d="M12 11v6M12 7.4v.2"/>',
    alert: '<path d="M12 3.5 2.5 20h19L12 3.5Z"/><path d="M12 10v4.5M12 17.5v.2"/>',
    list: '<path d="M8 6h12M8 12h12M8 18h12M4 6h.01M4 12h.01M4 18h.01"/>',
    arrowUp: '<path d="M12 19V5M6 11l6-6 6 6"/>',
    eye: '<path d="M2.5 12S6 5.5 12 5.5 21.5 12 21.5 12 18 18.5 12 18.5 2.5 12 2.5 12Z"/><circle cx="12" cy="12" r="3"/>',
  };
  function icon(name, size = 18) {
    return `<svg width="${size}" height="${size}" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${ICONS[name] || ''}</svg>`;
  }
  const $ = (sel, root = document) => root.querySelector(sel);
  const $$ = (sel, root = document) => Array.from(root.querySelectorAll(sel));
  const ESC = { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' };
  const esc = (s) => String(s ?? '').replace(/[&<>"']/g, (c) => ESC[c]);
  const enc = (s) => encodeURIComponent(String(s ?? ''));
  const clamp = (n, lo, hi) => Math.max(lo, Math.min(hi, n));

  function fmtDate(iso) {
    if (!iso) return '';
    const d = new Date(iso);
    if (isNaN(d.getTime())) return String(iso);
    return `${d.getFullYear()}年${d.getMonth() + 1}月${d.getDate()}日`;
  }
  function relTime(iso) {
    if (!iso) return '';
    const d = new Date(iso);
    if (isNaN(d.getTime())) return '';
    const sec = Math.max(0, (Date.now() - d.getTime()) / 1000);
    if (sec < 60) return '刚刚';
    if (sec < 3600) return `${Math.floor(sec / 60)} 分钟前`;
    if (sec < 86400) return `${Math.floor(sec / 3600)} 小时前`;
    if (sec < 86400 * 7) return `${Math.floor(sec / 86400)} 天前`;
    return fmtDate(iso);
  }
  function fmtBytes(n) {
    if (n == null) return '';
    if (n < 1024) return `${n} B`;
    const units = ['KiB', 'MiB', 'GiB', 'TiB'];
    let v = n, i = -1;
    while (v >= 1024 && i < units.length - 1) { v /= 1024; i++; }
    return `${v.toFixed(1)} ${units[i]}`;
  }
  function hhmm(d = new Date()) {
    return `${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`;
  }
  function dateFromHash(iso) {
    const d = new Date(iso || 0);
    return isNaN(d.getTime()) ? 0 : d.getTime();
  }

  // ---------------------------------------------------------------------------
  // Cover size (per-user browser preference, not an admin setting)
  // ---------------------------------------------------------------------------
  const COVER_SIZE_KEY = 'nook_cover_size';
  const COVER_SIZE_DEFAULT = 162;
  const COVER_SIZE_MIN = 110;
  const COVER_SIZE_MAX = 280;
  const clampCoverSize = (v) => clamp(Math.round(Number(v) || COVER_SIZE_DEFAULT), COVER_SIZE_MIN, COVER_SIZE_MAX);

  // ---------------------------------------------------------------------------
  // State
  // ---------------------------------------------------------------------------
  const state = {
    user: null,
    server: { name: 'Nook', version: '' },
    libraries: [],
    seriesTotal: 0,
    filter: { status: 'ALL', sort: 'title' },
    adminTab: 'libraries',
    coverSize: (() => { try { return clampCoverSize(localStorage.getItem(COVER_SIZE_KEY)); } catch (e) { return COVER_SIZE_DEFAULT; } })(),
    currentHash: '',
    lastNonReaderHash: '#/',
    scrollMap: new Map(),
  };

  function applyCoverSize(value, persist = true) {
    const size = clampCoverSize(value);
    state.coverSize = size;
    document.documentElement.style.setProperty('--cover-min', size + 'px');
    if (persist) { try { localStorage.setItem(COVER_SIZE_KEY, String(size)); } catch (e) { /* ignore */ } }
    const label = $('#coverSizeLabel');
    if (label) label.textContent = size + 'px';
    const range = $('#coverSizeRange');
    if (range && Number(range.value) !== size) range.value = String(size);
    $$('[data-cover-preset]').forEach((b) => b.classList.toggle('active', Number(b.dataset.coverPreset) === size));
  }
  let routeSeq = 0;
  let reader = null;
  let modalOpen = false;
  const app = $('#app');
  const readerRoot = $('#reader-root');
  const modalRoot = $('#modal-root');

  // ---------------------------------------------------------------------------
  // API
  // ---------------------------------------------------------------------------
  class ApiError extends Error {
    constructor(status, message) { super(message); this.status = status; }
  }
  async function api(path, { method = 'GET', body, auth = true, keepalive = false } = {}) {
    const opts = { method, credentials: 'same-origin', headers: {}, keepalive };
    if (body !== undefined) {
      opts.headers['Content-Type'] = 'application/json';
      opts.body = JSON.stringify(body);
    }
    let res;
    try {
      res = await fetch(path, opts);
    } catch (e) {
      throw new ApiError(0, '网络连接失败，请检查服务器是否在线');
    }
    if (res.status === 401 && auth && state.user) {
      handleSessionExpired();
    }
    if (!res.ok) {
      let msg = `请求失败（${res.status}）`;
      try {
        const ct = res.headers.get('content-type') || '';
        if (ct.includes('json')) {
          const j = await res.json();
          msg = j.message || j.error || msg;
        } else {
          const t = await res.text();
          if (t && t.length < 200 && !t.trim().startsWith('<')) msg = t;
        }
      } catch (e) { /* ignore */ }
      throw new ApiError(res.status, msg);
    }
    if (res.status === 204) return null;
    const ct = res.headers.get('content-type') || '';
    if (ct.includes('json')) return res.json();
    return res.text();
  }
  const isAdmin = () => !!(state.user && (state.user.roles || []).includes('ADMIN'));
  const coverSeries = (id) => `/api/v1/series/${enc(id)}/thumbnail`;
  const coverBook = (id) => `/api/v1/books/${enc(id)}/thumbnail`;

  // ---------------------------------------------------------------------------
  // Toasts
  // ---------------------------------------------------------------------------
  function toast(message, type = 'success') {
    const root = $('#toast-root');
    const el = document.createElement('div');
    el.className = `toast ${type}`;
    const ic = type === 'error' ? 'alert' : type === 'info' ? 'info' : 'check';
    el.innerHTML = `${icon(ic, 17)}<span>${esc(message)}</span>`;
    root.appendChild(el);
    const remove = () => { el.classList.add('out'); setTimeout(() => el.remove(), 220); };
    setTimeout(remove, type === 'error' ? 5200 : 3600);
    el.addEventListener('click', remove);
  }

  // ---------------------------------------------------------------------------
  // Login
  // ---------------------------------------------------------------------------
  function showLogin(notice = '') {
    teardownReader();
    document.body.classList.remove('sidebar-open');
    closeModal();
    const name = state.server?.name || 'Nook';
    // Fresh install: the first visit to the web UI creates the administrator.
    const setup = !!state.server && state.server.hasAdmin === false;
    const fields = setup ? `
              <div class="field">
                <label for="loginEmail">管理员邮箱</label>
                <input id="loginEmail" name="email" type="email" autocomplete="username" placeholder="you@example.com" required autofocus>
              </div>
              <div class="field">
                <label for="loginPass">设置密码</label>
                <input id="loginPass" name="password" type="password" autocomplete="new-password" placeholder="至少 6 位" required>
              </div>
              <div class="field">
                <label for="loginPass2">确认密码</label>
                <input id="loginPass2" name="password2" type="password" autocomplete="new-password" placeholder="再输入一次密码" required>
              </div>` : `
              <div class="field">
                <label for="loginEmail">邮箱</label>
                <input id="loginEmail" name="email" type="email" autocomplete="username" placeholder="you@example.com" required autofocus>
              </div>
              <div class="field">
                <label for="loginPass">密码</label>
                <input id="loginPass" name="password" type="password" autocomplete="current-password" placeholder="输入密码" required>
              </div>`;
    app.innerHTML = `
      <div class="login-page">
        <section class="login-art">
          <div class="login-brand">
            <span class="brand-mark">K</span>
            <div><strong>${esc(name)}</strong><span>自托管漫画库</span></div>
          </div>
          <div class="login-copy">
            <p class="eyebrow" style="color:#fdba74">KOMGA PROTOCOL · AT HOME</p>
            <h1>把散落的漫画，<br>收进一座<em>随身书架</em>。</h1>
            <p>每个漫画压缩包对应一部作品里的一话，文件夹就是系列，和 Komga 的模型一致。手机上的 Komga 阅读器连上来，进度和网页端同步。</p>
            <ul class="login-features">
              <li>${icon('check', 18)}<span>原生兼容 Komga REST 协议与 OPDS，Mihon / Panels 等阅读器可直接连接</span></li>
              <li>${icon('check', 18)}<span>CBZ / ZIP / CBR 一个压缩包 = 一本书，压缩包内的子文件夹只影响页面顺序</span></li>
              <li>${icon('check', 18)}<span>多账号、独立阅读进度、API 密钥与云端同步</span></li>
            </ul>
          </div>
          <div class="login-shelf" aria-hidden="true">
            <div class="book b1">海边的旧书店</div>
            <div class="book b3">夜航船</div>
            <div class="book b2">第七卷 · 夏</div>
          </div>
          <div style="position:relative;z-index:1;font-size:12px;color:#8f8373;letter-spacing:.06em">Self-hosted · Docker ready · Go inside</div>
        </section>
        <section class="login-panel">
          <div class="login-card">
            <h2>${setup ? '欢迎使用' : '欢迎回来'}</h2>
            <p>${setup ? '第一次使用，请先创建管理员账号。' : '登录后继续你的阅读。'}</p>
            ${notice ? `<div class="form-error">${esc(notice)}</div>` : ''}
            <form id="loginForm" novalidate>
              ${fields}
              <div class="form-error" id="loginError" style="display:none"></div>
              <button class="btn btn-primary btn-lg btn-block" id="loginBtn" type="submit" style="margin-top:6px">${setup ? '创建管理员账号' : '登录'}</button>
            </form>
            <div class="login-foot">
              ${setup ? '创建后你就是管理员，可登录后在「管理」里添加资料库、扫描漫画和新建成员。' : '首次访问会引导创建管理员账号，之后可在「管理 → 用户」新增成员或修改密码。'}
            </div>
          </div>
        </section>
      </div>`;
    const form = $('#loginForm');
    form.addEventListener('submit', async (e) => {
      e.preventDefault();
      const btn = $('#loginBtn');
      const err = $('#loginError');
      const email = $('#loginEmail').value.trim();
      const password = $('#loginPass').value;
      err.style.display = 'none';
      if (!email || !password) { err.textContent = setup ? '请输入邮箱和密码' : '请输入邮箱和密码'; err.style.display = 'block'; return; }
      if (setup) {
        if (password.length < 6) { err.textContent = '密码至少需要 6 位'; err.style.display = 'block'; return; }
        if (password !== $('#loginPass2').value) { err.textContent = '两次输入的密码不一致'; err.style.display = 'block'; return; }
      }
      btn.disabled = true;
      btn.innerHTML = `<span class="spinner light"></span> ${setup ? '正在创建…' : '正在登录…'}`;
      try {
        const data = setup
          ? await api('/api/v1/auth/setup', { method: 'POST', body: { email, password }, auth: false })
          : await api('/api/v1/auth/login', { method: 'POST', body: { email, password }, auth: false });
        if (setup && state.server) state.server.hasAdmin = true;
        state.user = data.user;
        await loadLibraries();
        mountShell();
        const target = location.hash && location.hash !== '#/login' ? location.hash : '#/';
        if (location.hash === target) route(); else location.hash = target;
      } catch (ex) {
        err.textContent = ex.message || (setup ? '创建失败' : '登录失败');
        err.style.display = 'block';
        btn.disabled = false;
        btn.textContent = setup ? '创建管理员账号' : '登录';
      }
    });
  }

  function handleSessionExpired() {
    if (!state.user) return;
    state.user = null;
    showLogin('登录状态已失效，请重新登录。');
  }

  async function doLogout() {
    try { await api('/api/v1/auth/logout', { method: 'POST', auth: false }); } catch (e) { /* ignore */ }
    state.user = null;
    showLogin();
    if (location.hash && location.hash !== '#/') history.replaceState(null, '', location.pathname);
  }

  // ---------------------------------------------------------------------------
  // Shell
  // ---------------------------------------------------------------------------
  function mountShell() {
    app.innerHTML = `
      <div class="shell">
        <aside class="sidebar" id="sidebar">
          <a class="side-brand" href="#/">
            <span class="brand-mark">K</span>
            <div><strong>${esc(state.server?.name || 'Nook')}</strong><span>漫画库</span></div>
          </a>
          <div class="side-scroll">
            <a class="side-link" data-nav="home" href="#/">${icon('home')}首页</a>
            <a class="side-link" data-nav="series" href="#/series">${icon('grid')}全部系列<span class="count" id="sideSeriesCount">–</span></a>
            <a class="side-link" data-nav="readlists" href="#/readlists">${icon('bookmark')}书单</a>
            <a class="side-link hidden" data-nav="admin" id="sideAdminLink" href="#/admin">${icon('settings')}管理</a>
            <div class="side-label">资料库</div>
            <div id="sideLibs"></div>
          </div>
          <div class="side-user" id="sideUser"></div>
        </aside>
        <div class="scrim" id="scrim"></div>
        <main class="main">
          <header class="topbar">
            <button class="icon-btn menu-btn" id="menuBtn" aria-label="打开菜单">${icon('menu', 21)}</button>
            <form class="search-box" id="searchForm" role="search">
              ${icon('search', 18)}
              <input id="searchInput" type="search" placeholder="搜索系列或章节…" autocomplete="off" aria-label="搜索">
              <button type="button" class="clear-search" id="clearSearch" aria-label="清除搜索">${icon('x', 15)}</button>
            </form>
            <div class="topbar-right">
              <button class="btn btn-sm btn-primary topbar-add hidden" id="quickAddBtn">${icon('plus', 16)}<span>添加漫画</span></button>
              <div class="cover-size-wrap">
                <button class="icon-btn bordered" id="coverSizeBtn" type="button" title="调整封面显示大小（所有用户可用）" aria-label="调整封面显示大小" aria-expanded="false">${icon('grid', 18)}</button>
                <div class="cover-size-pop" id="coverSizePop" hidden>
                  <div class="csp-head"><strong>封面大小</strong><span id="coverSizeLabel">${state.coverSize}px</span></div>
                  <input type="range" id="coverSizeRange" min="${COVER_SIZE_MIN}" max="${COVER_SIZE_MAX}" step="2" value="${state.coverSize}" aria-label="封面大小">
                  <div class="csp-presets">
                    <button type="button" data-cover-preset="128">小</button>
                    <button type="button" data-cover-preset="162">中</button>
                    <button type="button" data-cover-preset="220">大</button>
                  </div>
                  <p>所有用户都可以调整，仅保存在当前浏览器。</p>
                </div>
              </div>
              <span class="role-pill" id="topRole"></span>
            </div>
          </header>
          <div class="view" id="view"></div>
        </main>
      </div>`;
    updateSidebar('home');
    $('#menuBtn').addEventListener('click', () => document.body.classList.add('sidebar-open'));
    $('#scrim').addEventListener('click', () => document.body.classList.remove('sidebar-open'));
    $('#quickAddBtn').addEventListener('click', () => openLibraryModal(null));
    applyCoverSize(state.coverSize, false);
    const coverBtn = $('#coverSizeBtn'), coverPop = $('#coverSizePop'), coverRange = $('#coverSizeRange');
    coverBtn.addEventListener('click', (e) => {
      e.stopPropagation();
      const open = coverPop.hidden;
      coverPop.hidden = !open;
      coverBtn.setAttribute('aria-expanded', String(open));
    });
    coverRange.addEventListener('input', () => applyCoverSize(coverRange.value));
    $$('[data-cover-preset]', coverPop).forEach((b) => b.addEventListener('click', () => applyCoverSize(b.dataset.coverPreset)));
    const searchForm = $('#searchForm');
    const searchInput = $('#searchInput');
    const clearBtn = $('#clearSearch');
    searchForm.addEventListener('submit', (e) => {
      e.preventDefault();
      const q = searchInput.value.trim();
      if (q) location.hash = `#/search?q=${enc(q)}`;
      else if (parseHash().name === 'search') location.hash = '#/series';
      searchInput.blur();
    });
    clearBtn.addEventListener('click', () => {
      searchInput.value = '';
      searchForm.classList.remove('has-value');
      if (parseHash().name === 'search') location.hash = '#/series';
      searchInput.focus();
    });
    searchInput.addEventListener('input', () => searchForm.classList.toggle('has-value', !!searchInput.value));
    searchInput.addEventListener('search', () => searchForm.classList.toggle('has-value', !!searchInput.value));
    $('#sidebar').addEventListener('click', (e) => {
      if (e.target.closest('a')) document.body.classList.remove('sidebar-open');
    });
  }

  function updateSidebar(kind = 'home', libId = null) {
    if (!$('#sideLibs')) return;
    const admin = isAdmin();
    const adminLink = $('#sideAdminLink');
    if (adminLink) adminLink.classList.toggle('hidden', !admin);
    const addBtn = $('#quickAddBtn');
    if (addBtn) addBtn.classList.toggle('hidden', !admin);
    const cnt = $('#sideSeriesCount');
    if (cnt) cnt.textContent = state.seriesTotal || 0;
    $$('.side-link').forEach((el) => el.classList.toggle('active', el.dataset.nav === kind));
    const libs = $('#sideLibs');
    libs.innerHTML = state.libraries.length
      ? state.libraries.map((l) => `<a class="side-lib ${kind === 'library' && libId === l.id ? 'active' : ''}" href="#/library/${enc(l.id)}"><span class="dot"></span><span>${esc(l.name)}</span></a>`).join('')
      : `<div class="side-empty">还没有资料库${admin ? '，点右上角「添加漫画」开始。' : '，请联系管理员添加。'}</div>`;
    const u = state.user;
    if (u) {
      const initial = (u.email || '?').slice(0, 1).toUpperCase();
      $('#sideUser').innerHTML = `
        <div class="avatar">${esc(initial)}</div>
        <div class="who" id="accountBtn" role="button" tabindex="0" title="账号设置与 API 密钥"><strong>${esc(u.email)}</strong><span>${admin ? '管理员' : '读者'} · 账号设置</span></div>
        <button class="icon-btn" id="logoutBtn" title="退出登录" aria-label="退出登录">${icon('logout', 18)}</button>`;
    }
    const role = $('#topRole');
    if (role) role.textContent = admin ? '管理员' : '读者';
  }

  async function loadLibraries() {
    try {
      state.libraries = await api('/api/v1/libraries');
    } catch (e) { state.libraries = []; }
    return state.libraries;
  }
  async function loadNavMeta() {
    try {
      const [libs, pg] = await Promise.all([api('/api/v1/libraries'), api('/api/v1/series?size=1')]);
      state.libraries = libs;
      state.seriesTotal = pg.totalElements || 0;
    } catch (e) { /* keep previous */ }
  }

  // ---------------------------------------------------------------------------
  // Router
  // ---------------------------------------------------------------------------
  function parseHash() {
    let raw = (location.hash || '').replace(/^#\/?/, '');
    const query = {};
    const qi = raw.indexOf('?');
    if (qi >= 0) {
      for (const [k, v] of new URLSearchParams(raw.slice(qi + 1))) query[k] = v;
      raw = raw.slice(0, qi);
    }
    const parts = raw.split('/').filter(Boolean).map((p) => {
      try { return decodeURIComponent(p); } catch (e) { return p; }
    });
    if (!parts.length) return { name: 'home', query };
    switch (parts[0]) {
      case 'series': return parts[1] ? { name: 'series', id: parts[1], query } : { name: 'all-series', query };
      case 'library': return parts[1] ? { name: 'library', id: parts[1], query } : { name: 'all-series', query };
      case 'search': return { name: 'search', query };
      case 'readlists': return { name: 'readlists', query };
      case 'readlist': return parts[1] ? { name: 'readlist', id: parts[1], query } : { name: 'readlists', query };
      case 'admin': return { name: 'admin', query };
      case 'read': return parts[1] ? { name: 'read', id: parts[1], query } : { name: 'home', query };
      default: return { name: 'notfound', query };
    }
  }

  async function route() {
    const seq = ++routeSeq;
    const r = parseHash();
    const newHash = location.hash || '#/';

    // Save scroll position of the page we are leaving (never for the reader).
    const oldName = state.currentHash ? (state.currentHash === '#/read' || state.currentHash.startsWith('#/read/') ? 'read' : 'other') : '';
    if (state.currentHash && oldName !== 'read' && state.currentHash !== newHash) {
      state.scrollMap.set(state.currentHash, window.scrollY);
    }

    const searchForm = $('#searchForm');
    const searchInput = $('#searchInput');
    if (searchForm && !(r.name === 'search' && document.activeElement === searchInput)) {
      const q = r.name === 'search' ? (r.query.q || '') : '';
      searchInput.value = q;
      searchForm.classList.toggle('has-value', !!q);
    }

    if (r.name === 'read') {
      if (!state.user) { showLogin(); return; }
      state.currentHash = newHash;
      await openReader(r.id, seq);
      return;
    }

    state.lastNonReaderHash = newHash;
    teardownReader();
    state.currentHash = newHash;

    if (!state.user) { showLogin(); return; }
    if (!$('#view')) mountShell();

    const view = $('#view');
    const kindMap = { home: 'home', 'all-series': 'series', library: 'series', search: 'series', series: 'series', readlists: 'readlists', readlist: 'readlists', admin: 'admin', notfound: '' };
    updateSidebar(kindMap[r.name] || '', r.id || null);

    try {
      switch (r.name) {
        case 'home': await renderHome(seq); break;
        case 'all-series': await renderAllSeries(seq); break;
        case 'library': await renderLibrary(r.id, seq); break;
        case 'search': await renderSearch(r.query.q || '', seq); break;
        case 'series': await renderSeries(r.id, seq); break;
        case 'readlists': await renderReadLists(seq); break;
        case 'readlist': await renderReadList(r.id, seq); break;
        case 'admin': await renderAdmin(r.query.tab === 'users' ? 'users' : 'libraries', seq); break;
        default:
          if (seq === routeSeq) view.innerHTML = pageHead('404', '走丢了', '这个页面不存在。') + emptyState('book', '没有找到内容', '可能是链接写错了，或者这部漫画已经不在书架上。', `<a class="btn btn-primary" href="#/">回到首页</a>`);
      }
      if (seq === routeSeq) {
        const saved = state.scrollMap.get(newHash);
        requestAnimationFrame(() => window.scrollTo(0, saved || 0));
      }
    } catch (e) {
      if (seq !== routeSeq) return;
      if (e instanceof ApiError && e.status === 401) return;
      view.innerHTML = renderErrorBox(e);
      const retry = $('#retryBtn');
      if (retry) retry.addEventListener('click', () => route());
    }
  }

  // ---------------------------------------------------------------------------
  // Shared view fragments
  // ---------------------------------------------------------------------------
  function pageHead(title, subtitle = '', eyebrow = '') {
    return `<div class="page-head">${eyebrow ? `<p class="eyebrow">${esc(eyebrow)}</p>` : ''}<h1>${esc(title)}</h1>${subtitle ? `<p>${esc(subtitle)}</p>` : ''}</div>`;
  }
  function loadingBlock(text = '正在加载…') {
    return `<div class="loading-block"><span class="spinner"></span><span>${esc(text)}</span></div>`;
  }
  function renderErrorBox(e) {
    const msg = e && e.message ? e.message : '未知错误';
    return `<div class="error-box"><h3>加载失败</h3><p>${esc(msg)}</p><button class="btn btn-primary" id="retryBtn">${icon('refresh', 16)} 重试</button></div>`;
  }
  function emptyState(iconName, title, text, action = '') {
    return `<div class="empty-state"><div class="emoji">${icon(iconName, 26)}</div><h3>${esc(title)}</h3><p>${text}</p>${action || ''}</div>`;
  }
  function coverBadge(s) {
    const total = s.booksCount || 0, read = s.booksReadCount || 0, prog = s.booksInProgressCount || 0;
    if (total > 0 && read >= total) return `<span class="cover-badge done">${icon('check', 12)} 已读完</span>`;
    if (prog > 0) return `<span class="cover-badge reading">在读 ${prog}</span>`;
    if (read > 0) return `<span class="cover-badge">已读 ${read}/${total}</span>`;
    return '';
  }
  function seriesCard(s) {
    return `<a class="series-card" href="#/series/${enc(s.id)}">
      <div class="series-cover">
        <img src="${coverSeries(s.id)}" alt="${esc(s.name)}" loading="lazy" decoding="async">
        ${coverBadge(s)}
      </div>
      <div class="series-name">${esc(s.name)}</div>
      <div class="series-meta"><span>共 ${s.booksCount} 话</span>${s.booksReadCount > 0 ? `<span class="sep"></span><span>已读 ${s.booksReadCount}</span>` : ''}</div>
    </a>`;
  }
  function continueCard(b) {
    const total = b.media.pagesCount || 1;
    const p = b.readProgress || { page: 1 };
    const page = clamp(p.page || 1, 1, total);
    const pct = Math.round((page / total) * 100);
    return `<a class="continue-card" href="#/read/${enc(b.id)}">
      <div class="continue-cover"><img src="${coverBook(b.id)}" alt="" loading="lazy"></div>
      <div class="continue-info">
        <div class="series">${esc(b.seriesTitle)}</div>
        <h3>${esc(b.metadata.title || b.name)}</h3>
        <div class="pbar"><i style="width:${pct}%"></i></div>
        <div class="meta"><span>第 ${page} / ${total} 页</span><span>${relTime(p.lastModified || p.readDate)}</span></div>
      </div>
      <span class="continue-play">${icon('play', 14)}</span>
    </a>`;
  }
  function chapterRow(b, opts = {}) {
    const total = b.media.pagesCount || 1;
    const p = b.readProgress;
    let cls = '', status = '未读', pct = 0, mini = '';
    if (p) {
      if (p.completed) { cls = 'is-read'; status = '<strong>已读完</strong>'; pct = 100; }
      else {
        cls = 'is-progress';
        const pg = clamp(p.page || 1, 1, total);
        pct = Math.round((pg / total) * 100);
        status = `读到第 <strong>${pg}</strong> / ${total} 页`;
        mini = `<span class="mini-bar" style="width:${pct}%"></span>`;
      }
    }
    const title = (b.metadata && b.metadata.title) || b.name;
    let num = (b.metadata && b.metadata.number) || '';
    if (/^\d+$/.test(num)) num = num.padStart(2, '0');
    const showArchive = b.name && b.name !== title;
    const subParts = [];
    if (opts.showSeries && b.seriesTitle) subParts.push(`<span>${esc(b.seriesTitle)}</span>`);
    subParts.push(`<span>${total} 页</span>`);
    if (b.size) subParts.push(`<span>${esc(b.size)}</span>`);
    if (showArchive && !opts.hideArchive) subParts.push(`<span>${esc(b.name)}</span>`);
    const contTag = opts.continueId && opts.continueId === b.id ? `<span class="continue-tag">继续</span>` : '';
    const editBtn = isAdmin() ? `<button class="icon-btn chapter-edit-btn" type="button" data-edit-book="${esc(b.id)}" title="编辑本章元数据" aria-label="编辑本章元数据">${icon('edit', 15)}</button>` : '';
    return `<div class="chapter-row ${cls}">
      <a class="chapter-hit" href="#/read/${enc(b.id)}" aria-label="阅读 ${esc(title)}"></a>
      <div class="chapter-thumb"><img src="${coverBook(b.id)}" alt="" loading="lazy" decoding="async"></div>
      <div class="chapter-main">
        <div class="chapter-title">${num ? `<span class="chapter-no">${esc(num)}</span>` : ''}<span class="ct">${esc(title)}</span>${contTag}</div>
        <div class="chapter-sub">${subParts.join('<span>·</span>')}</div>
      </div>
      <div class="chapter-status">${status}</div>
      <div class="chapter-go">${icon('chevronRight', 18)}</div>
      ${editBtn}
      ${mini}
    </div>`;
  }
  function pickContinue(books) {
    let inProg = null;
    for (const b of books) {
      if (b.readProgress && !b.readProgress.completed) {
        if (!inProg || dateFromHash(b.readProgress.readDate) > dateFromHash(inProg.readProgress.readDate)) inProg = b;
      }
    }
    if (inProg) return { book: inProg, label: '继续阅读', mode: 'progress' };
    const unread = books.find((b) => !b.readProgress);
    if (unread) return { book: unread, label: '开始阅读', mode: 'unread' };
    if (books.length) return { book: books[0], label: '从头重读', mode: 'done' };
    return null;
  }

  // ---------------------------------------------------------------------------
  // Home
  // ---------------------------------------------------------------------------
  async function renderHome(seq) {
    const view = $('#view');
    view.innerHTML = loadingBlock('正在整理书架…');
    const [inProg, libs, allPg] = await Promise.all([
      api('/api/v1/books?read_status=IN_PROGRESS&sort=readProgress.readDate,desc&size=12'),
      api('/api/v1/libraries'),
      api('/api/v1/series?size=500&sort=lastModifiedDate,desc'),
    ]);
    if (seq !== routeSeq) return;
    state.libraries = libs;
    state.seriesTotal = allPg.totalElements || 0;
    updateSidebar('home');

    const allSeries = allPg.content || [];
    const inProgress = inProg.content || [];
    const hour = new Date().getHours();
    const greet = hour < 5 ? '夜深了' : hour < 11 ? '上午好' : hour < 14 ? '中午好' : hour < 18 ? '下午好' : '晚上好';
    const headline = inProgress.length ? `${greet}，<em>继续昨天的故事</em>` : allSeries.length ? `${greet}，<em>挑一本开始读吧</em>` : `${greet}，<em>把漫画放进来吧</em>`;

    let html = `<section class="home-greeting">
      <p class="eyebrow">MY BOOKSHELF</p>
      <h1>${headline}</h1>
      <p>书架上有 ${allPg.totalElements || 0} 部系列${inProgress.length ? `，${inProgress.length} 话正在追` : ''}。</p>
    </section>`;

    if (allSeries.length === 0 && libs.length === 0) {
      html += emptyState('library' in ICONS ? 'library' : 'folder', '书架还是空的', isAdmin()
        ? '把 CBZ / ZIP / CBR 漫画放进服务器上任意可访问的目录（Docker 里已挂载的 <code>/comics</code> 也可以），然后点「添加资料库」手动选择文件夹并扫描。每个含压缩包的文件夹是一个系列，每个压缩包是一本书。'
        : '管理员还没有创建资料库。添加漫画后，这里就会出现你的书架。',
        isAdmin() ? `<button class="btn btn-primary" id="homeAddLib">${icon('plus', 16)} 添加资料库</button>` : '');
      view.innerHTML = html;
      const btn = $('#homeAddLib');
      if (btn) btn.addEventListener('click', () => openLibraryModal(null));
      return;
    }

    if (inProgress.length) {
      html += `<section class="section">
        <div class="section-head"><h2>继续阅读 <span class="count">${inProgress.length}</span></h2></div>
        <div class="continue-row">${inProgress.map(continueCard).join('')}</div>
      </section>`;
    }

    for (const lib of libs) {
      const items = allSeries.filter((s) => s.libraryId === lib.id).slice(0, 12);
      const total = allSeries.filter((s) => s.libraryId === lib.id).length;
      let body;
      if (items.length) {
        body = `<div class="series-grid">${items.map(seriesCard).join('')}</div>`;
      } else if (isAdmin()) {
        body = `<div class="empty-state" style="padding:32px 20px"><div class="emoji">${icon('refresh', 24)}</div><h3>「${esc(lib.name)}」里还没有漫画</h3><p>确认漫画文件已放入 <span class="mono">${esc(lib.root || '挂载目录')}</span>，然后扫描资料库。</p><button class="btn btn-primary btn-sm" data-home-scan="${esc(lib.id)}">${icon('refresh', 15)} 立即扫描</button></div>`;
      } else {
        body = `<div class="empty-state" style="padding:32px 20px"><h3>「${esc(lib.name)}」暂时没有内容</h3><p>等管理员扫描后，漫画就会出现在这里。</p></div>`;
      }
      html += `<section class="section">
        <div class="section-head">
          <h2>${esc(lib.name)} <span class="count">${total} 部</span></h2>
          <a class="text-link" href="#/library/${enc(lib.id)}">查看全部 ${icon('chevronRight', 15)}</a>
        </div>
        ${body}
      </section>`;
    }
    view.innerHTML = html;
    $$('[data-home-scan]', view).forEach((btn) => btn.addEventListener('click', () => scanLibrary(btn.dataset.homeScan, btn)));
  }

  // ---------------------------------------------------------------------------
  // Series browser (all series + library view)
  // ---------------------------------------------------------------------------
  function filterSeriesList(list, status) {
    if (status === 'READING') return list.filter((s) => (s.booksInProgressCount || 0) > 0);
    if (status === 'UNREAD') return list.filter((s) => (s.booksUnreadCount || 0) > 0);
    if (status === 'READ') return list.filter((s) => s.booksCount > 0 && s.booksReadCount >= s.booksCount);
    return list;
  }
  function sortSeriesList(list, sort) {
    const arr = list.slice();
    if (sort === 'updated') arr.sort((a, b) => dateFromHash(b.lastModified) - dateFromHash(a.lastModified));
    else if (sort === 'added') arr.sort((a, b) => dateFromHash(b.created) - dateFromHash(a.created));
    else arr.sort((a, b) => a.name.localeCompare(b.name, 'zh-CN', { numeric: true }));
    return arr;
  }
  function paintSeriesBrowser(all) {
    const box = $('#seriesBrowser');
    if (!box) return;
    const f = state.filter;
    const counts = {
      ALL: all.length,
      READING: all.filter((s) => (s.booksInProgressCount || 0) > 0).length,
      UNREAD: all.filter((s) => (s.booksUnreadCount || 0) > 0).length,
      READ: all.filter((s) => s.booksCount > 0 && s.booksReadCount >= s.booksCount).length,
    };
    const chips = [['ALL', '全部'], ['READING', '在读'], ['UNREAD', '未读'], ['READ', '已读']];
    const list = sortSeriesList(filterSeriesList(all, f.status), f.sort);
    box.innerHTML = `
      <div class="toolbar">
        <div class="chips" role="tablist" aria-label="筛选">
          ${chips.map(([k, label]) => `<button class="chip ${f.status === k ? 'active' : ''}" data-status="${k}" role="tab" aria-selected="${f.status === k}">${label}<span class="n">${counts[k]}</span></button>`).join('')}
        </div>
        <label class="select-wrap">排序
          <select id="sortSel" aria-label="排序方式">
            <option value="title" ${f.sort === 'title' ? 'selected' : ''}>按标题</option>
            <option value="updated" ${f.sort === 'updated' ? 'selected' : ''}>最近更新</option>
            <option value="added" ${f.sort === 'added' ? 'selected' : ''}>最近添加</option>
          </select>
        </label>
      </div>
      ${list.length
        ? `<div class="series-grid">${list.map(seriesCard).join('')}</div>`
        : emptyState('search', '这个筛选下没有漫画', f.status === 'ALL' ? '这个资料库还没有扫描到漫画。' : '换个筛选条件看看吧。', f.status !== 'ALL' ? `<button class="btn btn-outline btn-sm" id="resetFilter">查看全部</button>` : '')}`;
    $$('[data-status]', box).forEach((c) => c.addEventListener('click', () => { state.filter.status = c.dataset.status; paintSeriesBrowser(all); }));
    const sel = $('#sortSel', box);
    if (sel) sel.addEventListener('change', () => { state.filter.sort = sel.value; paintSeriesBrowser(all); });
    const reset = $('#resetFilter', box);
    if (reset) reset.addEventListener('click', () => { state.filter.status = 'ALL'; paintSeriesBrowser(all); });
  }
  function browserSkeleton(headHtml) {
    return `${headHtml}<div id="seriesBrowser">${loadingBlock('正在加载书架…')}</div>`;
  }

  async function renderAllSeries(seq) {
    const view = $('#view');
    view.innerHTML = browserSkeleton(pageHead('全部系列', '按资料库整理的所有漫画系列。', 'LIBRARY'));
    const pg = await api('/api/v1/series?size=500&sort=metadata.titleSort,asc');
    if (seq !== routeSeq) return;
    const all = pg.content || [];
    if (!all.length) {
      $('#seriesBrowser').innerHTML = emptyState('folder', '还没有任何系列', isAdmin() ? '把漫画压缩包放进资料库目录，并到管理页扫描。' : '管理员还没有扫描到漫画。', isAdmin() ? `<a class="btn btn-primary" href="#/admin">${icon('settings', 16)} 去管理资料库</a>` : '');
      return;
    }
    paintSeriesBrowser(all);
  }

  async function renderLibrary(libId, seq) {
    const view = $('#view');
    view.innerHTML = loadingBlock('正在打开资料库…');
    const [lib, pg] = await Promise.all([
      api(`/api/v1/libraries/${enc(libId)}`),
      api(`/api/v1/series?size=500&library_id=${enc(libId)}&sort=metadata.titleSort,asc`),
    ]);
    if (seq !== routeSeq) return;
    const all = pg.content || [];
    const admin = isAdmin();
    view.innerHTML = `
      <div class="lib-hero">
        <div class="lib-icon">${icon('folder', 28)}</div>
        <div class="lib-text">
          <p class="eyebrow" style="margin-bottom:4px">LIBRARY</p>
          <h1>${esc(lib.name)}</h1>
          <p>${all.length} 部系列 · 共 ${pg.totalElements || all.length} 部</p>
          ${admin && lib.root ? `<div class="path mono" title="${esc(lib.root)}">${icon('folder', 13)} ${esc(lib.root)}</div>` : ''}
        </div>
        ${admin ? `<div class="actions"><button class="btn btn-outline" id="libScanBtn">${icon('refresh', 16)} 扫描资料库</button></div>` : ''}
      </div>
      <div id="seriesBrowser"></div>`;
    if (admin) $('#libScanBtn').addEventListener('click', () => scanLibrary(lib.id, $('#libScanBtn')));
    if (!all.length) {
      $('#seriesBrowser').innerHTML = emptyState('book', '这个资料库还是空的', admin ? '确认漫画文件已经放进上面的目录，然后点击「扫描资料库」。' : '管理员扫描之后，漫画就会出现在这里。', admin ? `<button class="btn btn-primary" id="emptyScanBtn">${icon('refresh', 16)} 立即扫描</button>` : '');
      const b = $('#emptyScanBtn');
      if (b) b.addEventListener('click', () => scanLibrary(lib.id, b));
      return;
    }
    paintSeriesBrowser(all);
  }

  async function renderSearch(q, seq) {
    const view = $('#view');
    if (!q) {
      view.innerHTML = pageHead('搜索', '在顶部搜索框输入系列名或章节名，回车即可查找。', 'SEARCH') + emptyState('search', '想找哪部漫画？', '可以搜索系列标题、压缩包名，甚至章节文件夹的名称。');
      return;
    }
    view.innerHTML = browserSkeleton(pageHead(`搜索「${q}」`, '正在查找匹配的系列…', 'SEARCH'));
    const pg = await api(`/api/v1/series?size=200&deleted=false&search=${enc(q)}`);
    if (seq !== routeSeq) return;
    const all = pg.content || [];
    if (!all.length) {
      $('#seriesBrowser').innerHTML = emptyState('search', '没有找到相关漫画', `没有名称或章节包含「${esc(q)}」的系列，换个关键词试试。`, `<a class="btn btn-outline btn-sm" href="#/series">浏览全部系列</a>`);
      return;
    }
    const head = $('.page-head', view);
    if (head) head.innerHTML = `<p class="eyebrow">SEARCH</p><h1>搜索「${esc(q)}」</h1><p>找到 ${all.length} 部相关系列。</p>`;
    paintSeriesBrowser(all);
  }

  // ---------------------------------------------------------------------------
  // Series detail
  // ---------------------------------------------------------------------------
  async function renderSeries(seriesId, seq) {
    const view = $('#view');
    view.innerHTML = loadingBlock('正在翻开这部漫画…');
    const [s, booksPg, libs] = await Promise.all([
      api(`/api/v1/series/${enc(seriesId)}`),
      api(`/api/v1/series/${enc(seriesId)}/books?unpaged=true&deleted=false&media_status=READY`),
      api('/api/v1/libraries').catch(() => []),
    ]);
    if (seq !== routeSeq) return;
    state.libraries = libs;
    const books = booksPg.content || [];
    const total = books.length;
    const read = books.filter((b) => b.readProgress && b.readProgress.completed).length;
    const prog = books.filter((b) => b.readProgress && !b.readProgress.completed).length;
    const pct = total ? Math.round((read / total) * 100) : 0;
    const lib = libs.find((l) => l.id === s.libraryId);
    const cont = pickContinue(books);
    const allRead = total > 0 && read >= total;
    const statusLabel = { ONGOING: '连载中', ENDED: '已完结', HIATUS: '休刊中', ABANDONED: '已弃坑' }[s.metadata?.status] || '连载中';

    const actionBtns = [];
    if (cont) actionBtns.push(`<a class="btn btn-primary btn-lg" href="#/read/${enc(cont.book.id)}">${icon('play', 16)} ${esc(cont.label)}</a>`);
    actionBtns.push(`<button class="btn btn-outline btn-lg" id="toggleSeriesRead">${icon(allRead ? 'eye' : 'check', 16)} ${allRead ? '全部标为未读' : '全部标为已读'}</button>`);
    actionBtns.push(`<button class="btn btn-ghost btn-lg" id="addToReadListBtn">${icon('bookmark', 16)} 加入书单</button>`);
    if (isAdmin()) actionBtns.push(`<button class="btn btn-outline btn-lg" id="editSeriesMetaBtn">${icon('edit', 16)} 编辑元数据</button>`);

    const rows = books.map((b) => chapterRow(b, { continueId: cont ? cont.book.id : null })).join('');
    view.innerHTML = `
      <a class="back-link" href="#/library/${enc(s.libraryId)}">${icon('arrowLeft', 15)} ${esc(lib ? lib.name : '资料库')}</a>
      <section class="series-hero">
        <div class="series-hero-cover"><img src="${coverSeries(s.id)}" alt="${esc(s.name)}"></div>
        <div class="series-info">
          <p class="eyebrow" style="margin-bottom:2px">SERIES</p>
          <h1>${esc(s.name)}</h1>
          <div class="series-tags">
            <span class="badge accent">${esc(statusLabel)}</span>
            <span class="badge line">${total} 话</span>
            ${allRead ? `<span class="badge green">${icon('check', 12)} 全部读完</span>` : prog > 0 ? `<span class="badge amber">${prog} 话在读</span>` : ''}
          </div>
          ${s.metadata?.summary ? `<p class="series-summary">${esc(s.metadata.summary)}</p>` : ''}
          <div class="series-stats">
            <div class="stat"><b>${read}<span style="font-size:13px;color:var(--ink-3);font-weight:500"> / ${total}</span></b><span>已读完</span></div>
            <div class="stat"><b>${prog}</b><span>正在读</span></div>
            <div class="stat"><b>${Math.max(0, total - read - prog)}</b><span>未读</span></div>
          </div>
          <div class="series-progress">
            <div class="labels"><span>阅读进度</span><span>${pct}%</span></div>
            <div class="bar"><i style="width:${pct}%"></i></div>
          </div>
          <div class="series-actions">${actionBtns.join('')}</div>
        </div>
      </section>
      <section>
        <div class="chapter-section-head">
          <h2>章节 <small>${total} 话 · 按阅读顺序排列</small></h2>
        </div>
        ${total ? `<div class="chapter-list" id="chapterList">${rows}</div>` : emptyState('book', '还没有可阅读的章节', '这部系列的文件可能是空的或者还没扫描完成。')}
      </section>`;

    const toggle = $('#toggleSeriesRead');
    if (toggle) toggle.addEventListener('click', async () => {
      toggle.disabled = true;
      const original = toggle.innerHTML;
      toggle.innerHTML = `<span class="spinner"></span> 处理中…`;
      try {
        if (allRead) await api(`/api/v1/series/${enc(s.id)}/read-progress`, { method: 'DELETE' });
        else await api(`/api/v1/series/${enc(s.id)}/read-progress`, { method: 'POST' });
        toast(allRead ? '已把整部系列标为未读' : '已把整部系列标为已读');
        await loadNavMeta();
        route();
      } catch (e) {
        toast(e.message || '操作失败', 'error');
        toggle.disabled = false;
        toggle.innerHTML = original;
      }
    });
    const addBtn = $('#addToReadListBtn');
    if (addBtn) addBtn.addEventListener('click', () => openAddToReadList(s, books));
    const editMetaBtn = $('#editSeriesMetaBtn');
    if (editMetaBtn) editMetaBtn.addEventListener('click', () => openSeriesMetadataModal(s.id));
  }

  // ---------------------------------------------------------------------------
  // Admin
  // ---------------------------------------------------------------------------
  async function renderAdmin(tab, seq) {
    state.adminTab = tab;
    const view = $('#view');
    view.innerHTML = loadingBlock('正在加载管理面板…');
    if (!isAdmin()) {
      view.innerHTML = emptyState('alert', '需要管理员权限', '当前账号没有管理资料库和用户的权限。', `<a class="btn btn-primary" href="#/">回到首页</a>`);
      return;
    }
    const [libs, users] = await Promise.all([
      api('/api/v1/libraries'),
      tab === 'users' ? api('/api/v2/users') : Promise.resolve([]),
    ]);
    if (seq !== routeSeq) return;
    state.libraries = libs;
    updateSidebar('admin');

    const head = `<div class="page-head">
      <p class="eyebrow">ADMINISTRATION</p>
      <h1>管理</h1>
      <p>维护资料库目录与账号。资料库扫描只读取文件，不会改动你的漫画压缩包。</p>
    </div>
    <div class="tabs" role="tablist">
      <a class="tab ${tab === 'libraries' ? 'active' : ''}" href="#/admin">${icon('folder', 16)} 资料库</a>
      <a class="tab ${tab === 'users' ? 'active' : ''}" href="#/admin?tab=users">${icon('users', 16)} 用户</a>
    </div>`;

    let body = '';
    if (tab === 'libraries') {
      const rows = libs.map((l) => `
        <div class="lib-row">
          <div class="folder">${icon('folder', 21)}</div>
          <div class="info">
            <strong>${esc(l.name)}</strong>
            <div class="path mono">${esc(l.root || '（仅管理员可见）')}</div>
            <div class="scanmeta">${l.lastScanAt ? `上次扫描：${relTime(l.lastScanAt)}` : '尚未扫描'} · 支持 CBZ / ZIP / CBR；每个子文件夹是一个系列，每个压缩包是一本书</div>
          </div>
          <div class="actions">
            <button class="btn btn-sm btn-primary" data-scan-lib="${esc(l.id)}">${icon('refresh', 15)} 扫描</button>
            <button class="btn btn-sm btn-outline" data-refresh-lib="${esc(l.id)}" title="重新读取所有压缩包里的 ComicInfo.xml 元数据">${icon('book', 14)} 刷新元数据</button>
            <button class="btn btn-sm btn-outline" data-analyze-lib="${esc(l.id)}" title="强制重新解析所有压缩包的页面与尺寸">${icon('search', 14)} 重新分析</button>
            <button class="btn btn-sm btn-ghost" data-empty-trash="${esc(l.id)}" title="永久清除已丢失章节的残留记录及进度">${icon('trash', 14)} 清空回收站</button>
            <button class="btn btn-sm btn-outline" data-edit-lib="${esc(l.id)}">${icon('edit', 14)} 编辑</button>
            <button class="btn btn-sm btn-danger-ghost" data-del-lib="${esc(l.id)}">${icon('trash', 14)}</button>
          </div>
        </div>`).join('');
      body = `
        <div class="note-box">${icon('info', 19)}<div><strong>目录怎么组织？</strong><br>与 Komga 一致：<span class="mono">资料库目录 / 系列名 / 第1话.cbz</span>。每个直接包含压缩包的文件夹是一个系列，每个压缩包是一本书（内部所有图片按完整路径自然排序，子文件夹不会再被拆成单独的书）。Docker 部署时请在「浏览…」里选择容器内目录，例如提前挂载好的 <span class="mono">/comics</span>。</div></div>
        <div class="panel">
          <div class="panel-head">
            <div><h2>资料库</h2><p>${libs.length} 个目录，挂载到哪里就扫描到哪里。</p></div>
            <button class="btn btn-primary" id="adminAddLib">${icon('plus', 16)} 添加资料库</button>
          </div>
          ${libs.length ? rows : emptyState('folder', '还没有资料库', '添加一个目录并扫描，把漫画放进去就能开始阅读。', `<button class="btn btn-primary" id="adminAddLib2">${icon('plus', 16)} 添加资料库</button>`)}
        </div>`;
    } else {
      const me = state.user;
      const rows = users.map((u) => {
        const admin = (u.roles || []).includes('ADMIN');
        const self = u.id === me.id;
        const initial = (u.email || '?').slice(0, 1).toUpperCase();
        return `<div class="user-row">
          <div class="avatar">${esc(initial)}</div>
          <div class="uinfo">
            <strong>${esc(u.email)} ${self ? '<span class="badge line" style="margin-left:4px">我</span>' : ''}</strong>
            <span>${admin ? '管理员' : '读者'} · 创建于 ${fmtDate(u.createdDate || u.created)}</span>
          </div>
          <div class="actions">
            <button class="btn btn-sm btn-outline" data-reset-pw="${esc(u.id)}" data-email="${esc(u.email)}">${icon('key', 14)} 重置密码</button>
            ${self ? '' : `<button class="btn btn-sm btn-ghost" data-toggle-role="${esc(u.id)}" data-admin="${admin ? '1' : '0'}">${admin ? '设为读者' : '设为管理员'}</button><button class="btn btn-sm btn-danger-ghost" data-del-user="${esc(u.id)}" data-email="${esc(u.email)}">${icon('trash', 14)}</button>`}
          </div>
        </div>`;
      }).join('');
      body = `
        <div class="panel">
          <div class="panel-head">
            <div><h2>用户</h2><p>每个账号有独立的阅读进度和 API 密钥；管理员可以管理资料库。</p></div>
            <button class="btn btn-primary" id="adminAddUser">${icon('plus', 16)} 新建用户</button>
          </div>
          ${rows || emptyState('users', '还没有用户', '新建一个账号吧。')}
        </div>`;
    }
    view.innerHTML = head + body;

    if (tab === 'libraries') {
      const open = () => openLibraryModal(null);
      ['#adminAddLib', '#adminAddLib2'].forEach((sel) => { const b = $(sel); if (b) b.addEventListener('click', open); });
      $$('[data-scan-lib]', view).forEach((b) => b.addEventListener('click', () => scanLibrary(b.dataset.scanLib, b)));
      $$('[data-edit-lib]', view).forEach((b) => b.addEventListener('click', () => openLibraryModal(libs.find((l) => l.id === b.dataset.editLib))));
      $$('[data-refresh-lib]', view).forEach((b) => b.addEventListener('click', () => maintenanceAction(`/api/v1/libraries/${enc(b.dataset.refreshLib)}/metadata/refresh`, b, '已重新读取 ComicInfo 元数据（已锁定字段保持不变）')));
      $$('[data-analyze-lib]', view).forEach((b) => b.addEventListener('click', () => maintenanceAction(`/api/v1/libraries/${enc(b.dataset.analyzeLib)}/analyze`, b, '深度分析完成：页面与尺寸已重新解析')));
      $$('[data-empty-trash]', view).forEach((b) => b.addEventListener('click', () => {
        openConfirm({
          title: '清空回收站？',
          message: '将<strong>永久删除</strong>所有已从磁盘消失的章节记录及其阅读进度，并移除没有任何章节的系列。磁盘上的漫画文件不会受影响，此操作不可恢复。',
          confirmText: '清空回收站', danger: true,
          onConfirm: async () => {
            await api(`/api/v1/libraries/${enc(b.dataset.emptyTrash)}/empty-trash`, { method: 'POST' });
            toast('回收站已清空');
            await loadNavMeta();
            route();
          },
        });
      }));
      $$('[data-del-lib]', view).forEach((b) => b.addEventListener('click', () => {
        const l = libs.find((x) => x.id === b.dataset.delLib);
        if (!l) return;
        openConfirm({
          title: `删除资料库「${l.name}」？`,
          message: '只会从漫画库中移除这个资料库及其阅读记录，<strong>不会删除磁盘上的任何漫画文件</strong>。',
          confirmText: '删除资料库', danger: true,
          onConfirm: async () => {
            await api(`/api/v1/libraries/${enc(l.id)}`, { method: 'DELETE' });
            toast('资料库已移除，磁盘文件不受影响');
            await loadNavMeta();
            route();
          },
        });
      }));
    } else {
      const add = $('#adminAddUser');
      if (add) add.addEventListener('click', openUserModal);
      $$('[data-reset-pw]', view).forEach((b) => b.addEventListener('click', () => openResetPasswordModal(b.dataset.resetPw, b.dataset.email)));
      $$('[data-toggle-role]', view).forEach((b) => b.addEventListener('click', async () => {
        const isAdm = b.dataset.admin === '1';
        b.disabled = true;
        try {
          await api(`/api/v2/users/${enc(b.dataset.toggleRole)}`, { method: 'PATCH', body: { roles: isAdm ? ['USER'] : ['ADMIN'] } });
          toast(isAdm ? '已设为普通读者' : '已设为管理员');
          route();
        } catch (e) { toast(e.message || '修改失败', 'error'); b.disabled = false; }
      }));
      $$('[data-del-user]', view).forEach((b) => b.addEventListener('click', () => {
        openConfirm({
          title: '删除用户？',
          message: `将删除账号 <strong>${esc(b.dataset.email)}</strong> 及其阅读进度和 API 密钥。此操作不可恢复。`,
          confirmText: '删除用户', danger: true,
          onConfirm: async () => {
            await api(`/api/v2/users/${enc(b.dataset.delUser)}`, { method: 'DELETE' });
            toast('用户已删除');
            route();
          },
        });
      }));
    }
  }

  async function scanLibrary(libId, btn) {
    const original = btn ? btn.innerHTML : '';
    if (btn) { btn.disabled = true; btn.innerHTML = `<span class="spinner"></span> 扫描中…`; }
    try {
      const res = await api(`/api/v1/libraries/${enc(libId)}/scan`, { method: 'POST' });
      const extra = [];
      if (res.newSeries) extra.push(`新增 ${res.newSeries} 部`);
      if (res.removed) extra.push(`移除 ${res.removed} 话`);
      if (res.warnings && res.warnings.length) extra.push(`${res.warnings.length} 个文件无法读取`);
      toast(`扫描完成：${res.series} 部系列 / ${res.books} 话${extra.length ? `（${extra.join('，')}）` : ''}`);
      await loadNavMeta();
      route();
    } catch (e) {
      toast(e.message || '扫描失败', 'error');
      if (btn) { btn.disabled = false; btn.innerHTML = original; }
    }
  }

  // ---------------------------------------------------------------------------
  // Read lists
  // ---------------------------------------------------------------------------
  async function renderReadLists(seq) {
    const view = $('#view');
    view.innerHTML = loadingBlock('正在加载书单…');
    const pg = await api('/api/v1/readlists?size=200&deleted=false');
    if (seq !== routeSeq) return;
    const lists = pg.content || [];
    let html = `<div class="page-head page-head-row"><div><p class="eyebrow">READ LISTS</p><h1>书单</h1><p>把想读的章节排成队，按顺序追更，进度同样会同步。</p></div><button class="btn btn-primary" id="newListBtn">${icon('plus', 16)} 新建书单</button></div>`;
    if (!lists.length) {
      html += emptyState('bookmark', '还没有书单', '新建一个书单，之后可以在系列页面把整部漫画加进来；也可以从系列页面的「加入书单」直接创建。', `<button class="btn btn-primary" id="newListBtn2">${icon('plus', 16)} 新建书单</button>`);
    } else {
      html += `<div class="series-grid">${lists.map((rl) => `
        <a class="series-card" href="#/readlist/${enc(rl.id)}">
          <div class="series-cover" style="display:flex;align-items:center;justify-content:center;background:linear-gradient(150deg,#2a241e,#4a2c17);color:#fde68a">
            <div style="text-align:center;padding:16px">${icon('bookmark', 34)}<div style="font-family:var(--font-serif);font-size:17px;margin-top:10px;line-height:1.35">${esc(rl.name)}</div></div>
            <span class="cover-badge">${(rl.bookIds || []).length} 话</span>
          </div>
          <div class="series-name">${esc(rl.name)}</div>
          <div class="series-meta"><span>${relTime(rl.lastModifiedDate)}更新</span></div>
        </a>`).join('')}</div>`;
    }
    view.innerHTML = html;
    const openNew = () => openNewReadListModal();
    ['#newListBtn', '#newListBtn2'].forEach((sel) => { const b = $(sel); if (b) b.addEventListener('click', openNew); });
  }

  async function renderReadList(id, seq) {
    const view = $('#view');
    view.innerHTML = loadingBlock('正在打开书单…');
    const [rl, pg] = await Promise.all([
      api(`/api/v1/readlists/${enc(id)}`),
      api(`/api/v1/readlists/${enc(id)}/books?unpaged=true`),
    ]);
    if (seq !== routeSeq) return;
    const books = pg.content || [];
    const total = books.length;
    const read = books.filter((b) => b.readProgress && b.readProgress.completed).length;
    const prog = books.filter((b) => b.readProgress && !b.readProgress.completed).length;
    const cont = pickContinue(books);
    const allRead = total > 0 && read >= total;
    view.innerHTML = `
      <a class="back-link" href="#/readlists">${icon('arrowLeft', 15)} 全部书单</a>
      <section class="series-hero" style="grid-template-columns:1fr">
        <div class="series-info">
          <p class="eyebrow" style="margin-bottom:2px">READ LIST</p>
          <h1>${esc(rl.name)}</h1>
          ${rl.summary ? `<p class="series-summary">${esc(rl.summary)}</p>` : ''}
          <div class="series-tags">
            <span class="badge accent">${icon('bookmark', 12)} 书单</span>
            <span class="badge line">${total} 话</span>
            ${read ? `<span class="badge green">已读 ${read}</span>` : ''}
            ${prog ? `<span class="badge amber">在读 ${prog}</span>` : ''}
          </div>
          <div class="series-actions">
            ${cont ? `<a class="btn btn-primary btn-lg" href="#/read/${enc(cont.book.id)}">${icon('play', 16)} ${esc(cont.label)}</a>` : ''}
            ${total ? `<button class="btn btn-outline btn-lg" id="toggleListRead">${icon(allRead ? 'eye' : 'check', 16)} ${allRead ? '全部标为未读' : '全部标为已读'}</button>` : ''}
            <button class="btn btn-danger-ghost btn-lg" id="deleteListBtn">${icon('trash', 16)} 删除书单</button>
          </div>
        </div>
      </section>
      ${total ? `<div class="chapter-list">${books.map((b) => chapterRow(b, { continueId: cont ? cont.book.id : null, showSeries: true, hideArchive: true })).join('')}</div>` : emptyState('bookmark', '书单还是空的', '到任意系列的详情页，点击「加入书单」把章节收进来。', `<a class="btn btn-primary" href="#/series">去逛逛系列</a>`)}`;

    const toggle = $('#toggleListRead');
    if (toggle) toggle.addEventListener('click', async () => {
      toggle.disabled = true;
      const original = toggle.innerHTML;
      toggle.innerHTML = `<span class="spinner"></span> 处理中…`;
      try {
        if (allRead) {
          await Promise.all(books.filter((b) => b.readProgress).map((b) => api(`/api/v1/books/${enc(b.id)}/read-progress`, { method: 'DELETE' })));
          toast('已把书单里的章节标为未读');
        } else {
          await Promise.all(books.filter((b) => !(b.readProgress && b.readProgress.completed)).map((b) => api(`/api/v1/books/${enc(b.id)}/read-progress`, { method: 'PATCH', body: { completed: true } })));
          toast('已把书单里的章节全部标为已读');
        }
        route();
      } catch (e) {
        toast(e.message || '操作失败', 'error');
        toggle.disabled = false; toggle.innerHTML = original;
      }
    });
    const del = $('#deleteListBtn');
    if (del) del.addEventListener('click', () => {
      openConfirm({
        title: `删除书单「${rl.name}」？`,
        message: '只会删除书单本身，漫画和阅读进度不受影响。',
        confirmText: '删除书单', danger: true,
        onConfirm: async () => {
          await api(`/api/v1/readlists/${enc(rl.id)}`, { method: 'DELETE' });
          toast('书单已删除');
          location.hash = '#/readlists';
        },
      });
    });
  }

  function openNewReadListModal() {
    openModal(`
      <div class="modal-head"><div><h3>新建书单</h3><p>给书单起个名字，之后可以随时加入或移除章节。</p></div><button class="icon-btn" data-close-modal aria-label="关闭">${icon('x')}</button></div>
      <form id="newListForm" class="modal-body">
        <div class="field"><label for="rlName">书单名称</label><input id="rlName" required maxlength="80" placeholder="例如：周末一口气看完"></div>
        <div class="field"><label for="rlSummary">简介（可选）</label><textarea id="rlSummary" maxlength="300" placeholder="这个书单准备收些什么？"></textarea></div>
        <div class="form-error" id="rlErr" style="display:none"></div>
        <div class="modal-foot"><button type="button" class="btn btn-ghost" data-close-modal>取消</button><button type="submit" class="btn btn-primary">创建书单</button></div>
      </form>`);
    $('#newListForm').addEventListener('submit', async (e) => {
      e.preventDefault();
      const name = $('#rlName').value.trim();
      if (!name) return;
      try {
        const rl = await api('/api/v1/readlists', { method: 'POST', body: { name, summary: $('#rlSummary').value.trim(), ordered: true, bookIds: [] } });
        closeModal();
        toast('书单已创建');
        location.hash = `#/readlist/${enc(rl.id)}`;
      } catch (ex) {
        const err = $('#rlErr'); err.textContent = ex.message || '创建失败'; err.style.display = 'block';
      }
    });
  }

  async function openAddToReadList(series, books) {
    if (!books.length) { toast('这部系列还没有章节', 'info'); return; }
    let lists = [];
    try {
      const pg = await api('/api/v1/readlists?size=200&deleted=false');
      lists = pg.content || [];
    } catch (e) { toast(e.message || '加载书单失败', 'error'); return; }
    const ids = books.map((b) => b.id);
    openModal(`
      <div class="modal-head"><div><h3>加入书单</h3><p>把《${esc(series.name)}》的 ${books.length} 话加入书单。</p></div><button class="icon-btn" data-close-modal aria-label="关闭">${icon('x')}</button></div>
      <form id="addListForm" class="modal-body">
        ${lists.length ? `<div class="field"><label>选择已有书单</label><div style="display:flex;flex-direction:column;gap:6px">${lists.map((rl) => `<label style="display:flex;align-items:center;gap:9px;padding:9px 11px;border:1px solid var(--line);border-radius:10px;cursor:pointer;background:var(--surface)"><input type="checkbox" value="${esc(rl.id)}" ${(rl.bookIds || []).some((x) => ids.includes(x)) ? 'checked' : ''} style="width:16px;height:16px;accent-color:var(--accent)"><span style="flex:1;font-size:13.5px;font-weight:600">${esc(rl.name)}</span><span class="dim" style="font-size:12px">${(rl.bookIds || []).length} 话</span></label>`).join('')}</div></div>` : '<p class="dim" style="font-size:13px;margin:0 0 12px">还没有书单，在下面新建一个吧。</p>'}
        <div class="field"><label for="newRlName">或新建书单</label><input id="newRlName" maxlength="80" placeholder="输入书单名称（可选）"></div>
        <div class="form-error" id="addRlErr" style="display:none"></div>
        <div class="modal-foot"><button type="button" class="btn btn-ghost" data-close-modal>取消</button><button type="submit" class="btn btn-primary">${icon('bookmark', 15)} 加入书单</button></div>
      </form>`);
    $('#addListForm').addEventListener('submit', async (e) => {
      e.preventDefault();
      const err = $('#addRlErr'); err.style.display = 'none';
      const checked = $$('#addListForm input[type=checkbox]:checked').map((c) => c.value);
      const newName = $('#newRlName').value.trim();
      if (!checked.length && !newName) { err.textContent = '请选择一个已有书单，或填写新书单名称'; err.style.display = 'block'; return; }
      try {
        for (const rid of checked) {
          const rl = lists.find((x) => x.id === rid);
          if (!rl) continue;
          const merged = Array.from(new Set([...(rl.bookIds || []), ...ids]));
          await api(`/api/v1/readlists/${enc(rid)}`, { method: 'PATCH', body: { bookIds: merged } });
        }
        if (newName) await api('/api/v1/readlists', { method: 'POST', body: { name: newName, summary: '', ordered: true, bookIds: ids } });
        closeModal();
        toast('已加入书单');
      } catch (ex) { err.textContent = ex.message || '操作失败'; err.style.display = 'block'; }
    });
  }

  // ---------------------------------------------------------------------------
  // Modal system
  // ---------------------------------------------------------------------------
  function openModal(html, { wide = false } = {}) {
    modalOpen = true;
    modalRoot.innerHTML = `<div class="modal-backdrop" data-backdrop><div class="modal ${wide ? 'wide' : ''}" role="dialog" aria-modal="true">${html}</div></div>`;
    document.body.classList.add('modal-open');
    const backdrop = $('[data-backdrop]', modalRoot);
    backdrop.addEventListener('mousedown', (e) => { if (e.target === backdrop) closeModal(); });
    $$('[data-close-modal]', modalRoot).forEach((b) => b.addEventListener('click', closeModal));
    const first = $('input:not([type=hidden]), textarea, select', modalRoot);
    if (first) setTimeout(() => first.focus(), 30);
  }
  function closeModal() {
    modalOpen = false;
    modalRoot.innerHTML = '';
    document.body.classList.remove('modal-open');
  }
  function openConfirm({ title, message, confirmText = '确定', cancelText = '取消', danger = false, onConfirm }) {
    openModal(`
      <div class="modal-head"><div><h3>${esc(title)}</h3></div><button class="icon-btn" data-close-modal aria-label="关闭">${icon('x')}</button></div>
      <div class="modal-body">
        <p style="margin:0;color:var(--ink-2);font-size:14px;line-height:1.75">${message}</p>
        <div class="form-error" id="confirmErr" style="display:none;margin-top:12px"></div>
        <div class="modal-foot"><button class="btn btn-ghost" type="button" data-close-modal>${esc(cancelText)}</button><button class="btn ${danger ? 'btn-danger' : 'btn-primary'}" id="confirmOk" type="button">${esc(confirmText)}</button></div>
      </div>`);
    const btn = $('#confirmOk');
    btn.addEventListener('click', async () => {
      btn.disabled = true;
      const original = btn.textContent;
      btn.innerHTML = `<span class="spinner light"></span> 处理中…`;
      try {
        await onConfirm();
        closeModal();
      } catch (e) {
        const err = $('#confirmErr'); if (err) { err.textContent = e.message || '操作失败'; err.style.display = 'block'; }
        btn.disabled = false; btn.textContent = original;
      }
    });
  }

  function openLibraryModal(lib) {
    const isEdit = !!lib;
    openModal(`
      <div class="modal-head"><div><h3>${isEdit ? '编辑资料库' : '添加资料库'}</h3><p>${isEdit ? '修改名称或目录路径。修改路径后请重新扫描。' : '指定服务器上的一个漫画目录，创建后立即扫描。'}</p></div><button class="icon-btn" data-close-modal aria-label="关闭">${icon('x')}</button></div>
      <form id="libForm" class="modal-body">
        <div class="field"><label for="libName">资料库名称</label><input id="libName" required maxlength="60" value="${esc(lib?.name || '')}" placeholder="例如：我的漫画"></div>
        <div class="field"><label for="libRoot">漫画文件夹路径</label>
          <div class="path-pick-row">
            <input id="libRoot" required value="${esc(lib?.root || '')}" placeholder="/comics" class="mono">
            <button type="button" class="btn btn-outline" id="libBrowseBtn">${icon('folder', 15)} 浏览…</button>
          </div>
          <div class="hint">服务器上的绝对路径。Docker 部署时请填容器内路径，默认挂载点为 <span class="mono">/comics</span>；也可以点「浏览…」直接选文件夹。</div>
          <div class="dir-picker" id="libPicker" hidden>
            <div class="dir-picker-bar">
              <span class="dir-picker-path mono" id="libPickerPath">/</span>
              <div class="dir-picker-actions">
                <button type="button" class="btn btn-sm btn-ghost" id="libPickerUp">${icon('arrowLeft', 14)} 上一级</button>
                <button type="button" class="btn btn-sm btn-primary" id="libPickerChoose">选择此文件夹</button>
              </div>
            </div>
            <div class="dir-picker-list" id="libPickerList"></div>
          </div>
        </div>
        <div class="form-error" id="libErr" style="display:none"></div>
        <div class="modal-foot"><button type="button" class="btn btn-ghost" data-close-modal>取消</button><button type="submit" class="btn btn-primary" id="libSubmit">${isEdit ? '保存修改' : icon('refresh', 15) + ' 创建并扫描'}</button></div>
      </form>`);
    const picker = $('#libPicker'), pickerList = $('#libPickerList'), pickerPathEl = $('#libPickerPath');
    const pickerUp = $('#libPickerUp'), pickerChoose = $('#libPickerChoose');
    let currentDir = '', lastParent = '';
    const isDriveRoot = (p) => /^[A-Za-z]:[\\/]?$/.test(p || '');
    function renderPickerDirs(data) {
      currentDir = data.path || '';
      lastParent = data.parent || '';
      pickerPathEl.textContent = currentDir || '选择磁盘';
      pickerUp.disabled = !(lastParent || isDriveRoot(currentDir));
      pickerChoose.disabled = !currentDir;
      pickerList.innerHTML = '';
      if (!data.directories || !data.directories.length) {
        pickerList.innerHTML = `<div class="dir-picker-empty">${currentDir ? '这个文件夹里没有子文件夹' : '没有可用的文件夹'}</div>`;
        return;
      }
      data.directories.forEach((d) => {
        const b = document.createElement('button');
        b.type = 'button'; b.className = 'dir-item';
        b.innerHTML = `${icon('folder', 16)}<span>${esc(d.name)}</span>${icon('chevronRight', 14)}`;
        b.addEventListener('click', () => loadPicker(d.path, false));
        pickerList.appendChild(b);
      });
    }
    async function loadPicker(path, fallbackToRoot) {
      pickerList.innerHTML = `<div class="dir-picker-empty"><span class="spinner"></span> 读取中…</div>`;
      pickerUp.disabled = true; pickerChoose.disabled = true;
      try {
        const data = await api(`/api/v1/filesystem?path=${encodeURIComponent(path || '')}`);
        renderPickerDirs(data);
      } catch (ex) {
        if (fallbackToRoot && path) { loadPicker('', false); return; }
        currentDir = ''; lastParent = '';
        pickerPathEl.textContent = path || '';
        pickerList.innerHTML = `<div class="dir-picker-empty">${esc(ex.message || '无法读取目录')}</div>`;
      }
    }
    $('#libBrowseBtn').addEventListener('click', () => {
      picker.hidden = !picker.hidden;
      if (!picker.hidden) loadPicker($('#libRoot').value.trim(), true);
    });
    pickerUp.addEventListener('click', () => {
      if (!currentDir) return;
      loadPicker(isDriveRoot(currentDir) ? '' : lastParent, false);
    });
    pickerChoose.addEventListener('click', () => {
      if (!currentDir) return;
      $('#libRoot').value = currentDir;
      picker.hidden = true;
    });
    $('#libForm').addEventListener('submit', async (e) => {
      e.preventDefault();
      const err = $('#libErr'); err.style.display = 'none';
      const name = $('#libName').value.trim();
      const root = $('#libRoot').value.trim();
      if (!name || !root) { err.textContent = '请填写名称和路径'; err.style.display = 'block'; return; }
      const btn = $('#libSubmit'); btn.disabled = true;
      const original = btn.innerHTML;
      btn.innerHTML = `<span class="spinner light"></span> 处理中…`;
      try {
        if (isEdit) {
          await api(`/api/v1/libraries/${enc(lib.id)}`, { method: 'PATCH', body: { name, root } });
          closeModal();
          toast('资料库已更新');
          await loadNavMeta();
          route();
        } else {
          const created = await api('/api/v1/libraries', { method: 'POST', body: { name, root } });
          closeModal();
          toast('资料库已创建，开始扫描…', 'info');
          await loadLibraries();
          let msg = '资料库已就绪';
          try {
            const res = await api(`/api/v1/libraries/${enc(created.id)}/scan`, { method: 'POST' });
            msg = `扫描完成：${res.series} 部系列 / ${res.books} 话`;
          } catch (se) { msg = '资料库已创建，但扫描失败：' + (se.message || ''); toast(msg, 'error'); msg = ''; }
          if (msg) toast(msg);
          await loadNavMeta();
          if (parseHash().name === 'admin') route(); else location.hash = '#/admin';
        }
      } catch (ex) {
        err.textContent = ex.message || '操作失败'; err.style.display = 'block';
        btn.disabled = false; btn.innerHTML = original;
      }
    });
  }

  async function maintenanceAction(path, btn, okMessage) {
    const original = btn ? btn.innerHTML : '';
    if (btn) { btn.disabled = true; btn.innerHTML = `<span class="spinner"></span> 处理中…`; }
    try {
      await api(path, { method: 'POST' });
      toast(okMessage);
      if (btn) { btn.disabled = false; btn.innerHTML = original; }
      await loadNavMeta();
    } catch (e) {
      toast(e.message || '操作失败', 'error');
      if (btn) { btn.disabled = false; btn.innerHTML = original; }
    }
  }

  const csvList = (v) => String(v || '').split(/[,，]/).map((x) => x.trim()).filter(Boolean);
  const formatAuthors = (list) => (list || []).map((a) => a.role ? `${a.name}:${a.role}` : a.name).join(', ');
  const parseAuthors = (v) => csvList(v).map((part) => {
    const i = part.indexOf(':');
    if (i < 0) return { name: part, role: '' };
    return { name: part.slice(0, i).trim(), role: part.slice(i + 1).trim() };
  }).filter((a) => a.name);

  function openSeriesMetadataModal(seriesId) {
    return (async () => {
      let s;
      try { s = await api(`/api/v1/series/${enc(seriesId)}`); } catch (e) { toast(e.message || '加载失败', 'error'); return; }
      const m = s.metadata || {};
      const statusOpts = [['ONGOING', '连载中'], ['ENDED', '已完结'], ['HIATUS', '休刊中'], ['ABANDONED', '已弃坑']];
      const dirOpts = [['LEFT_TO_RIGHT', '从左到右'], ['RIGHT_TO_LEFT', '从右到左（日漫）'], ['WEBTOON', '条漫（纵向）'], ['VERTICAL', '纵向']];
      openModal(`
        <div class="modal-head"><div><h3>编辑系列元数据</h3><p>修改会标记为已锁定，重新扫描或刷新 ComicInfo 时不会被覆盖。</p></div><button class="icon-btn" data-close-modal aria-label="关闭">${icon('x')}</button></div>
        <form id="seriesMetaForm" class="modal-body">
          <div class="meta-grid">
            <div class="field"><label for="smTitle">系列标题</label><input id="smTitle" maxlength="200" value="${esc(m.title || s.name || '')}"></div>
            <div class="field"><label for="smTitleSort">排序标题</label><input id="smTitleSort" maxlength="200" value="${esc(m.titleSort || '')}"><div class="hint">留空则按标题自动生成。</div></div>
            <div class="field"><label for="smStatus">连载状态</label><select id="smStatus">${statusOpts.map(([v, t]) => `<option value="${v}" ${(m.status || 'ONGOING') === v ? 'selected' : ''}>${t}</option>`).join('')}</select></div>
            <div class="field"><label for="smDir">阅读方向</label><select id="smDir">${dirOpts.map(([v, t]) => `<option value="${v}" ${(m.readingDirection || 'LEFT_TO_RIGHT') === v ? 'selected' : ''}>${t}</option>`).join('')}</select></div>
            <div class="field"><label for="smPublisher">出版社</label><input id="smPublisher" maxlength="120" value="${esc(m.publisher || '')}"></div>
            <div class="field"><label for="smLanguage">语言</label><input id="smLanguage" maxlength="40" placeholder="例如 zh / ja / en" value="${esc(m.language || '')}"></div>
            <div class="field"><label for="smAge">年龄分级</label><input id="smAge" type="number" min="0" max="99" placeholder="可选" value="${m.ageRating ?? ''}"></div>
            <div class="field"><label for="smGenres">题材（逗号分隔）</label><input id="smGenres" value="${esc((m.genres || []).join(', '))}" placeholder="冒险, 奇幻"></div>
            <div class="field full"><label for="smTags">标签（逗号分隔）</label><input id="smTags" value="${esc((m.tags || []).join(', '))}" placeholder="少年, 热血"></div>
            <div class="field full"><label for="smSummary">简介</label><textarea id="smSummary" maxlength="4000" placeholder="这部漫画讲了什么…">${esc(m.summary || '')}</textarea></div>
          </div>
          <div class="form-error" id="smErr" style="display:none"></div>
          <div class="modal-foot meta-actions-row">
            <button type="button" class="btn btn-ghost" id="smRefreshComicInfo">${icon('refresh', 15)} 从 ComicInfo 刷新</button>
            <div style="display:flex;gap:8px">
              <button type="button" class="btn btn-ghost" data-close-modal>取消</button>
              <button type="submit" class="btn btn-primary" id="smSave">保存修改</button>
            </div>
          </div>
        </form>`, { wide: true });
      const err = $('#smErr');
      $('#smRefreshComicInfo').addEventListener('click', async (e) => {
        const btn = e.currentTarget; btn.disabled = true; const orig = btn.innerHTML; btn.innerHTML = `<span class="spinner"></span> 刷新中…`;
        try {
          await api(`/api/v1/series/${enc(seriesId)}/metadata/refresh`, { method: 'POST' });
          toast('已从 ComicInfo 刷新（已锁定字段保持不变）');
          closeModal(); await loadNavMeta(); route();
        } catch (ex) { err.textContent = ex.message || '刷新失败'; err.style.display = 'block'; btn.disabled = false; btn.innerHTML = orig; }
      });
      $('#seriesMetaForm').addEventListener('submit', async (e) => {
        e.preventDefault();
        err.style.display = 'none';
        const patch = {};
        const val = (id) => $(id).value.trim();
        const title = val('#smTitle'), titleSort = val('#smTitleSort'), summary = val('#smSummary');
        const publisher = val('#smPublisher'), language = val('#smLanguage'), genres = csvList($('#smGenres').value), tags = csvList($('#smTags').value);
        const status = $('#smStatus').value, dir = $('#smDir').value;
        const ageRaw = $('#smAge').value.trim();
        const age = ageRaw === '' ? null : Number(ageRaw);
        if (age !== null && (!Number.isFinite(age) || age < 0)) { err.textContent = '年龄分级必须是非负数字'; err.style.display = 'block'; return; }
        if (title !== (m.title || s.name || '')) { patch.title = title; patch.titleLock = true; }
        if (titleSort !== (m.titleSort || '')) { patch.titleSort = titleSort || title.toLowerCase(); patch.titleSortLock = true; }
        if (status !== (m.status || 'ONGOING')) { patch.status = status; patch.statusLock = true; }
        if (dir !== (m.readingDirection || 'LEFT_TO_RIGHT')) { patch.readingDirection = dir; patch.readingDirectionLock = true; }
        if (publisher !== (m.publisher || '')) { patch.publisher = publisher; patch.publisherLock = true; }
        if (language !== (m.language || '')) { patch.language = language; patch.languageLock = true; }
        if (age !== (m.ageRating ?? null)) { patch.ageRating = age === null ? 0 : age; patch.ageRatingLock = true; }
        if (JSON.stringify(genres) !== JSON.stringify(m.genres || [])) { patch.genres = genres; patch.genresLock = true; }
        if (JSON.stringify(tags) !== JSON.stringify(m.tags || [])) { patch.tags = tags; patch.tagsLock = true; }
        if (summary !== (m.summary || '')) { patch.summary = summary; patch.summaryLock = true; }
        if (!Object.keys(patch).length) { closeModal(); return; }
        const btn = $('#smSave'); btn.disabled = true; const orig = btn.innerHTML; btn.innerHTML = `<span class="spinner light"></span> 保存中…`;
        try {
          await api(`/api/v1/series/${enc(seriesId)}/metadata`, { method: 'PATCH', body: patch });
          closeModal(); toast('系列元数据已更新');
          await loadNavMeta(); route();
        } catch (ex) { err.textContent = ex.message || '保存失败'; err.style.display = 'block'; btn.disabled = false; btn.innerHTML = orig; }
      });
    })();
  }

  function openBookMetadataModal(bookId) {
    return (async () => {
      let b;
      try { b = await api(`/api/v1/books/${enc(bookId)}`); } catch (e) { toast(e.message || '加载失败', 'error'); return; }
      const m = b.metadata || {};
      openModal(`
        <div class="modal-head"><div><h3>编辑章节元数据</h3><p>${esc(b.seriesTitle || '')} · ${esc(b.name || '')}（${b.media?.pagesCount || 0} 页）</p></div><button class="icon-btn" data-close-modal aria-label="关闭">${icon('x')}</button></div>
        <form id="bookMetaForm" class="modal-body">
          <div class="meta-grid">
            <div class="field full"><label for="bmTitle">章节标题</label><input id="bmTitle" maxlength="300" value="${esc(m.title || b.name || '')}"></div>
            <div class="field"><label for="bmNumber">章节号</label><input id="bmNumber" maxlength="40" value="${esc(m.number ?? '')}" placeholder="1"></div>
            <div class="field"><label for="bmNumberSort">排序号</label><input id="bmNumberSort" type="number" step="any" value="${m.numberSort ?? 0}"><div class="hint">决定章节目录与“下一话”的先后顺序。</div></div>
            <div class="field"><label for="bmPublisher">出版社</label><input id="bmPublisher" maxlength="120" value="${esc(m.publisher || '')}"></div>
            <div class="field"><label for="bmLanguage">语言</label><input id="bmLanguage" maxlength="40" placeholder="例如 zh / ja / en" value="${esc(m.language || '')}"></div>
            <div class="field"><label for="bmRelease">出版日期</label><input id="bmRelease" type="date" value="${esc((m.releaseDate || '').slice(0, 10))}"></div>
            <div class="field"><label for="bmAge">年龄分级</label><input id="bmAge" type="number" min="0" max="99" placeholder="可选" value="${m.ageRating ?? ''}"></div>
            <div class="field full"><label for="bmAuthors">作者（逗号分隔，格式 姓名:角色）</label><input id="bmAuthors" value="${esc(formatAuthors(m.authors))}" placeholder="尾田荣一郎:writer, 集英社:editor"></div>
            <div class="field full"><label for="bmTags">标签 / 题材（逗号分隔）</label><input id="bmTags" value="${esc((m.tags || []).join(', '))}" placeholder="冒险, 少年"></div>
            <div class="field full"><label for="bmSummary">简介</label><textarea id="bmSummary" maxlength="4000" placeholder="这一话的简介…">${esc(m.summary || '')}</textarea></div>
          </div>
          <div class="form-error" id="bmErr" style="display:none"></div>
          <div class="modal-foot meta-actions-row">
            <button type="button" class="btn btn-ghost" id="bmRefreshComicInfo">${icon('refresh', 15)} 从 ComicInfo 刷新</button>
            <div style="display:flex;gap:8px">
              <button type="button" class="btn btn-ghost" data-close-modal>取消</button>
              <button type="submit" class="btn btn-primary" id="bmSave">保存修改</button>
            </div>
          </div>
        </form>`, { wide: true });
      const err = $('#bmErr');
      $('#bmRefreshComicInfo').addEventListener('click', async (e) => {
        const btn = e.currentTarget; btn.disabled = true; const orig = btn.innerHTML; btn.innerHTML = `<span class="spinner"></span> 刷新中…`;
        try {
          await api(`/api/v1/books/${enc(bookId)}/metadata/refresh`, { method: 'POST' });
          toast('已从 ComicInfo 刷新（已锁定字段保持不变）');
          closeModal(); route();
        } catch (ex) { err.textContent = ex.message || '刷新失败'; err.style.display = 'block'; btn.disabled = false; btn.innerHTML = orig; }
      });
      $('#bookMetaForm').addEventListener('submit', async (e) => {
        e.preventDefault();
        err.style.display = 'none';
        const val = (id) => $(id).value.trim();
        const patch = {};
        const title = val('#bmTitle'), number = val('#bmNumber'), numberSort = Number($('#bmNumberSort').value);
        const summary = val('#bmSummary'), publisher = val('#bmPublisher'), language = val('#bmLanguage');
        const releaseDate = $('#bmRelease').value.trim();
        const authors = parseAuthors($('#bmAuthors').value);
        const tags = csvList($('#bmTags').value);
        const ageRaw = $('#bmAge').value.trim();
        const age = ageRaw === '' ? null : Number(ageRaw);
        if (!Number.isFinite(numberSort)) { err.textContent = '排序号必须是数字'; err.style.display = 'block'; return; }
        if (age !== null && (!Number.isFinite(age) || age < 0)) { err.textContent = '年龄分级必须是非负数字'; err.style.display = 'block'; return; }
        if (title !== (m.title || b.name || '')) { patch.title = title; patch.titleLock = true; }
        if (number !== (m.number ?? '')) { patch.number = number; patch.numberLock = true; }
        if (numberSort !== (m.numberSort ?? 0)) { patch.numberSort = numberSort; patch.numberSortLock = true; }
        if (JSON.stringify(authors) !== JSON.stringify(m.authors || [])) { patch.authors = authors; patch.authorsLock = true; }
        if (JSON.stringify(tags) !== JSON.stringify(m.tags || [])) { patch.tags = tags; patch.tagsLock = true; }
        if (summary !== (m.summary || '')) { patch.summary = summary; patch.summaryLock = true; }
        if (publisher !== (m.publisher || '')) { patch.publisher = publisher; patch.publisherLock = true; }
        if (language !== (m.language || '')) { patch.language = language; patch.languageLock = true; }
        if (releaseDate !== ((m.releaseDate || '').slice(0, 10))) { patch.releaseDate = releaseDate; patch.releaseDateLock = true; }
        if (age !== (m.ageRating ?? null)) { patch.ageRating = age === null ? 0 : age; patch.ageRatingLock = true; }
        if (!Object.keys(patch).length) { closeModal(); return; }
        const btn = $('#bmSave'); btn.disabled = true; const orig = btn.innerHTML; btn.innerHTML = `<span class="spinner light"></span> 保存中…`;
        try {
          await api(`/api/v1/books/${enc(bookId)}/metadata`, { method: 'PATCH', body: patch });
          closeModal(); toast('章节元数据已更新');
          await loadNavMeta(); route();
        } catch (ex) { err.textContent = ex.message || '保存失败'; err.style.display = 'block'; btn.disabled = false; btn.innerHTML = orig; }
      });
    })();
  }

  function openUserModal() {
    openModal(`
      <div class="modal-head"><div><h3>新建用户</h3><p>新账号可以登录网页端，也可以用 Basic Auth 连接手机阅读器。</p></div><button class="icon-btn" data-close-modal aria-label="关闭">${icon('x')}</button></div>
      <form id="userForm" class="modal-body">
        <div class="field"><label for="uEmail">邮箱</label><input id="uEmail" type="email" required placeholder="reader@example.com" autocomplete="off"></div>
        <div class="field"><label for="uPass">初始密码</label><input id="uPass" type="text" required minlength="6" placeholder="至少 6 位" autocomplete="off" class="mono"><div class="hint">请把邮箱和密码告诉对方，登录后可以自行修改。</div></div>
        <div class="field"><label>角色</label><div class="role-select">
          <label class="role-opt"><input type="radio" name="uRole" value="USER" checked><span>${icon('user', 15)} 读者</span></label>
          <label class="role-opt"><input type="radio" name="uRole" value="ADMIN"><span>${icon('settings', 15)} 管理员</span></label>
        </div></div>
        <div class="form-error" id="userErr" style="display:none"></div>
        <div class="modal-foot"><button type="button" class="btn btn-ghost" data-close-modal>取消</button><button type="submit" class="btn btn-primary">创建用户</button></div>
      </form>`);
    $('#userForm').addEventListener('submit', async (e) => {
      e.preventDefault();
      const err = $('#userErr'); err.style.display = 'none';
      const email = $('#uEmail').value.trim(), password = $('#uPass').value;
      const role = ($('#userForm input[name=uRole]:checked') || {}).value || 'USER';
      try {
        await api('/api/v2/users', { method: 'POST', body: { email, password, roles: [role] } });
        closeModal();
        toast('用户已创建');
        route();
      } catch (ex) { err.textContent = ex.message || '创建失败'; err.style.display = 'block'; }
    });
  }

  function openResetPasswordModal(userId, email) {
    openModal(`
      <div class="modal-head"><div><h3>重置密码</h3><p>为 ${esc(email)} 设置一个新密码，原有登录会话会失效。</p></div><button class="icon-btn" data-close-modal aria-label="关闭">${icon('x')}</button></div>
      <form id="resetPwForm" class="modal-body">
        <div class="field"><label for="rpPass">新密码</label><input id="rpPass" type="text" required minlength="6" placeholder="至少 6 位" autocomplete="off" class="mono"></div>
        <div class="form-error" id="rpErr" style="display:none"></div>
        <div class="modal-foot"><button type="button" class="btn btn-ghost" data-close-modal>取消</button><button type="submit" class="btn btn-primary">重置密码</button></div>
      </form>`);
    $('#resetPwForm').addEventListener('submit', async (e) => {
      e.preventDefault();
      const err = $('#rpErr'); err.style.display = 'none';
      try {
        await api(`/api/v2/users/${enc(userId)}/password`, { method: 'PATCH', body: { password: $('#rpPass').value } });
        closeModal();
        toast('密码已重置');
      } catch (ex) { err.textContent = ex.message || '重置失败'; err.style.display = 'block'; }
    });
  }

  // ---------------------------------------------------------------------------
  // Account modal
  // ---------------------------------------------------------------------------
  function openAccountModal() {
    const u = state.user;
    openModal(`
      <div class="modal-head"><div><h3>账号设置</h3><p>${esc(u.email)} · ${isAdmin() ? '管理员' : '读者'}</p></div><button class="icon-btn" data-close-modal aria-label="关闭">${icon('x')}</button></div>
      <div class="modal-body">
        <div class="modal-section" style="border-top:0;margin-top:0;padding-top:0">
          <h4>${icon('key', 16)} API 密钥</h4>
          <p>给手机阅读器或脚本使用的访问凭证。请求时加上请求头 <span class="mono">X-API-Key: kmg_…</span>；Mihon 的 Komga 扩展也可以直接用邮箱和密码（Basic Auth）连接。密钥只在创建时完整显示一次。</p>
          <div id="keyReveal"></div>
          <div style="display:flex;gap:8px;margin-bottom:12px">
            <input id="keyComment" maxlength="60" placeholder="备注，例如：我的手机 Mihon" style="flex:1;height:38px;border-radius:10px;border:1px solid var(--line-2);padding:0 11px;background:var(--surface);outline:none">
            <button class="btn btn-dark btn-sm" id="createKeyBtn" style="height:38px">${icon('plus', 15)} 生成密钥</button>
          </div>
          <div id="keysBox"><div class="dim" style="font-size:12.5px">正在加载…</div></div>
        </div>
        <div class="modal-section">
          <h4>${icon('user', 16)} 修改密码</h4>
          <p>修改后，当前设备保持登录，其他设备上的会话会失效。</p>
          <form id="pwForm">
            <div class="field"><label for="pwCur">当前密码</label><input id="pwCur" type="password" autocomplete="current-password" required></div>
            <div class="field"><label for="pwNew">新密码</label><input id="pwNew" type="password" autocomplete="new-password" minlength="6" required placeholder="至少 6 位"></div>
            <div class="field"><label for="pwNew2">确认新密码</label><input id="pwNew2" type="password" autocomplete="new-password" minlength="6" required></div>
            <div class="form-error" id="pwErr" style="display:none"></div>
            <button type="submit" class="btn btn-primary btn-sm">${icon('check', 15)} 保存新密码</button>
          </form>
        </div>
      </div>`, { wide: true });

    async function loadKeys() {
      const box = $('#keysBox');
      if (!box) return;
      try {
        const keys = await api('/api/v2/users/me/api-keys');
        if (!keys.length) {
          box.innerHTML = `<p class="dim" style="font-size:12.5px;margin:0 0 4px">还没有 API 密钥。</p>`;
          return;
        }
        box.innerHTML = keys.map((k) => `<div class="key-row"><div class="kinfo"><strong>${esc(k.comment || 'API Key')}</strong><span>${esc(k.prefix || '')} · 创建于 ${fmtDate(k.createdDate)}${k.lastUsedAt ? ` · 最近使用 ${relTime(k.lastUsedAt)}` : ' · 尚未使用'}</span></div><button class="btn btn-sm btn-danger-ghost" data-revoke-key="${esc(k.id)}">撤销</button></div>`).join('');
        $$('[data-revoke-key]', box).forEach((b) => b.addEventListener('click', async () => {
          b.disabled = true;
          try { await api(`/api/v2/users/me/api-keys/${enc(b.dataset.revokeKey)}`, { method: 'DELETE' }); toast('密钥已撤销'); loadKeys(); }
          catch (e) { toast(e.message || '撤销失败', 'error'); b.disabled = false; }
        }));
      } catch (e) { box.innerHTML = `<p class="form-error">${esc(e.message || '加载失败')}</p>`; }
    }
    loadKeys();

    $('#createKeyBtn').addEventListener('click', async () => {
      const btn = $('#createKeyBtn'); btn.disabled = true;
      try {
        const k = await api('/api/v2/users/me/api-keys', { method: 'POST', body: { comment: $('#keyComment').value.trim() || 'API Key' } });
        $('#keyComment').value = '';
        const reveal = $('#keyReveal');
        reveal.innerHTML = `<div class="key-reveal"><code id="newKeyValue">${esc(k.key)}</code><button type="button" id="copyKeyBtn">${icon('copy', 14)} 复制</button></div><p class="hint" style="margin:0 0 12px;color:var(--ink-3);font-size:12px">请立即复制保存，关闭本窗口后将无法再次查看完整密钥。</p>`;
        $('#copyKeyBtn').addEventListener('click', async () => {
          const text = $('#newKeyValue').textContent;
          try {
            if (navigator.clipboard && window.isSecureContext) await navigator.clipboard.writeText(text);
            else {
              const ta = document.createElement('textarea'); ta.value = text; document.body.appendChild(ta); ta.select(); document.execCommand('copy'); ta.remove();
            }
            toast('密钥已复制到剪贴板');
          } catch (e) { toast('复制失败，请手动选择复制', 'error'); }
        });
        loadKeys();
      } catch (e) { toast(e.message || '生成失败', 'error'); }
      btn.disabled = false;
    });

    $('#pwForm').addEventListener('submit', async (e) => {
      e.preventDefault();
      const err = $('#pwErr'); err.style.display = 'none';
      const cur = $('#pwCur').value, np = $('#pwNew').value, np2 = $('#pwNew2').value;
      if (np.length < 6) { err.textContent = '新密码至少 6 位'; err.style.display = 'block'; return; }
      if (np !== np2) { err.textContent = '两次输入的新密码不一致'; err.style.display = 'block'; return; }
      try {
        await api('/api/v1/auth/password', { method: 'POST', body: { currentPassword: cur, newPassword: np } });
        $('#pwCur').value = ''; $('#pwNew').value = ''; $('#pwNew2').value = '';
        toast('密码已更新');
      } catch (ex) { err.textContent = ex.message || '修改失败'; err.style.display = 'block'; }
    });
  }

  // ---------------------------------------------------------------------------
  // Reader
  // ---------------------------------------------------------------------------
  const READER_DEFAULTS = { mode: 'vertical', rtl: false, width: 'normal' };
  function loadReaderPrefs() {
    try {
      const raw = JSON.parse(localStorage.getItem('kl_reader_prefs') || '{}');
      return { ...READER_DEFAULTS, ...raw };
    } catch (e) { return { ...READER_DEFAULTS }; }
  }
  function saveReaderPrefs(r) {
    try { localStorage.setItem('kl_reader_prefs', JSON.stringify({ mode: r.mode, rtl: r.rtl, width: r.width })); } catch (e) { /* ignore */ }
  }
  const WIDTH_MAP = { narrow: '700px', normal: '920px', wide: '1180px', full: '100%' };

  function teardownReader() {
    if (!reader) return;
    const r = reader;
    flushBeforeClose(r);
    if (r.saveTimer) clearTimeout(r.saveTimer);
    reader = null;
    readerRoot.innerHTML = '';
    document.body.classList.remove('reader-open');
  }

  function flushBeforeClose(r) {
    if (!r || !r.dirty || !r.pages || !r.pages.length) return;
    clearTimeout(r.saveTimer);
    const page = r.current, total = r.pages.length;
    r.dirty = false;
    try {
      fetch(`/api/v1/books/${enc(r.book.id)}/read-progress`, {
        method: 'PATCH', credentials: 'same-origin', keepalive: true,
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ page, completed: page >= total }),
      }).catch(() => {});
    } catch (e) { /* ignore */ }
  }

  function closeReader() {
    const target = state.lastNonReaderHash && !state.lastNonReaderHash.startsWith('#/read/') ? state.lastNonReaderHash : (reader?.book?.seriesId ? `#/series/${enc(reader.book.seriesId)}` : '#/');
    if (location.hash === target || location.hash === '') location.hash = target;
    else location.replace(target);
  }

  // Komga's EPUB reader gets its table of contents from the WebPub manifest
  // (`toc`). Nook exposes the same for archives, so the reader reads chapters
  // from the manifest first and only falls back to the legacy endpoint.
  function chaptersFromToc(toc, totalPages) {
    if (!Array.isArray(toc)) return [];
    const raw = [];
    const walk = (items) => {
      for (const it of items || []) {
        const m = String((it && it.href) || '').match(/\/pages\/(\d+)/);
        if (it && it.title && m) raw.push({ title: String(it.title), startPage: Number(m[1]) });
        if (it && Array.isArray(it.children) && it.children.length) walk(it.children);
      }
    };
    walk(toc);
    raw.sort((a, b) => a.startPage - b.startPage);
    const uniq = [];
    for (const c of raw) {
      if (!uniq.length || uniq[uniq.length - 1].startPage !== c.startPage) uniq.push(c);
    }
    if (uniq.length < 2) return [];
    const total = Math.max(1, Number(totalPages) || 1);
    return uniq.map((c, i) => {
      const start = clamp(c.startPage, 1, total);
      const end = i + 1 < uniq.length ? clamp(uniq[i + 1].startPage, start + 1, total + 1) : total + 1;
      return { index: i, title: c.title, startPage: start, pageCount: Math.max(1, end - start) };
    });
  }

  async function openReader(bookId, seq) {
    teardownReader();
    document.body.classList.add('reader-open');
    readerRoot.innerHTML = `<div class="reader"><div class="loading-block" style="margin:auto;color:#cfc3b2"><span class="spinner light"></span><span style="color:#cfc3b2">正在打开章节…</span></div></div>`;
    let book, books, pages, chapters;
    try {
      book = await api(`/api/v1/books/${enc(bookId)}`);
      const [bp, pg, mf] = await Promise.all([
        api(`/api/v1/series/${enc(book.seriesId)}/books?unpaged=true&deleted=false&media_status=READY`),
        api(`/api/v1/books/${enc(bookId)}/pages`),
        api(`/api/v1/books/${enc(bookId)}/manifest`).catch(() => null),
      ]);
      books = bp.content || [];
      pages = pg || [];
      chapters = chaptersFromToc(mf && mf.toc, pages.length);
      if (!chapters.length) {
        const ch = await api(`/api/v1/books/${enc(bookId)}/chapters`).catch(() => []);
        chapters = Array.isArray(ch) ? ch : [];
      }
    } catch (e) {
      if (seq !== routeSeq) return;
      readerRoot.innerHTML = `<div class="reader"><div style="margin:auto;text-align:center;padding:28px;max-width:420px">
        <div style="width:56px;height:56px;border-radius:16px;background:rgba(239,68,68,.15);color:#fca5a5;display:grid;place-items:center;margin:0 auto 16px">${icon('alert', 26)}</div>
        <h2 style="font-family:var(--font-serif);margin:0 0 8px;color:#f7f0e3">无法打开章节</h2>
        <p style="color:#b9ad9c;margin:0 0 20px;font-size:14px">${esc(e.message || '章节不存在或文件已丢失')}</p>
        <button class="btn btn-primary" id="readerErrBack">返回书架</button></div></div>`;
      const back = $('#readerErrBack');
      if (back) back.addEventListener('click', () => { if (location.hash === state.lastNonReaderHash) route(); else location.replace(state.lastNonReaderHash || '#/'); });
      return;
    }
    if (seq !== routeSeq) return;
    if (!pages.length) { readerRoot.innerHTML = ''; document.body.classList.remove('reader-open'); toast('这一话没有可显示的页面', 'error'); closeReader(); return; }

    const prefs = loadReaderPrefs();
    const p = book.readProgress;
    let initial = 1;
    if (p && !p.completed && p.page >= 1) initial = clamp(p.page, 1, pages.length);
    const curIdx = books.findIndex((b) => b.id === book.id);
    const prevBook = curIdx > 0 ? books[curIdx - 1] : null;
    const nextBook = curIdx >= 0 && curIdx < books.length - 1 ? books[curIdx + 1] : null;

    const chapterTitle = (book.metadata && book.metadata.title) || book.name;
    const r = {
      seq, book, books, pages, chapters, current: initial, mode: prefs.mode, rtl: !!prefs.rtl, width: WIDTH_MAP[prefs.width] ? prefs.width : 'normal',
      dirty: false, saving: false, pendingFlush: false, saveTimer: null, prevBook, nextBook, chapterTitle, chromeHidden: false,
    };
    reader = r;

    const imgHtml = pages.map((pg, i) => {
      const ratio = pg.width && pg.height ? `style="--ratio:${pg.width}/${pg.height}" data-ratio="1"` : '';
      return `<img class="page" data-index="${i + 1}" src="/api/v1/books/${enc(book.id)}/pages/${i + 1}" alt="第 ${i + 1} 页" loading="${i < 3 ? 'eager' : 'lazy'}" decoding="async" draggable="false" ${ratio}>`;
    }).join('');

    const endCard = `
      <div class="end-card">
        <p>${r.nextBook ? '这一话读完啦，接下来：' + esc((r.nextBook.metadata && r.nextBook.metadata.title) || r.nextBook.name) : '已经是这部系列最后一话了。'}</p>
        <div class="end-actions">
          ${r.prevBook ? `<a class="btn btn-outline" href="#/read/${enc(r.prevBook.id)}">${icon('chevronLeft', 16)} 上一话</a>` : `<button class="btn btn-outline" disabled>${icon('chevronLeft', 16)} 上一话</button>`}
          <a class="btn btn-outline" href="#/series/${enc(book.seriesId)}">返回系列</a>
          ${r.nextBook ? `<a class="btn btn-primary" href="#/read/${enc(r.nextBook.id)}">下一话 ${icon('chevronRight', 16)}</a>` : `<button class="btn btn-primary" disabled>已是最新</button>`}
        </div>
      </div>`;

    const volumeItems = books.map((b, i) => {
      const active = b.id === book.id;
      const done = b.readProgress && b.readProgress.completed;
      const prog = b.readProgress && !b.readProgress.completed;
      return `<a class="rc-item ${active ? 'active' : ''}" href="#/read/${enc(b.id)}" data-rc-id="${esc(b.id)}">
        <span class="rc-no">${String(i + 1).padStart(2, '0')}</span>
        <span class="rc-title">${esc((b.metadata && b.metadata.title) || b.name)}</span>
        <span class="rc-state">${active ? '当前' : done ? '已读' : prog ? '在读' : ''}</span>
      </a>`;
    }).join('');
    const insideChapterItems = chapters.length > 1 ? chapters.map((c, i) => `
      <button type="button" class="rc-item rc-chapter-item" data-ch-index="${c.index ?? i}" data-start-page="${c.startPage}" data-pages="${c.pageCount}">
        <span class="rc-no">${String(i + 1).padStart(2, '0')}</span>
        <span class="rc-title">${esc(c.title)}</span>
        <span class="rc-state">${c.pageCount} 页</span>
      </button>`).join('') : '';

    readerRoot.innerHTML = `
      <div class="reader" id="readerEl">
        <header class="reader-bar">
          <button class="icon-btn" id="readerBack" aria-label="返回">${icon('arrowLeft', 21)}</button>
          <div class="reader-title"><strong>${esc(book.seriesTitle)}</strong><span id="readerSubTitle">${esc(chapterTitle)}</span></div>
          <div class="right">
            <span class="sync-state" id="syncState" title="阅读进度会自动同步到账号"><span class="dot"></span>已同步</span>
            <button class="icon-btn" id="readerChaptersBtn" aria-label="章节目录" title="章节目录">${icon('list', 21)}</button>
            <button class="icon-btn" id="readerSettingsBtn" aria-label="阅读设置" title="阅读设置">${icon('settings', 21)}</button>
          </div>
        </header>
        <div class="reader-body" id="readerBody">
          <div class="reader-pages" id="readerPages">${imgHtml}<div class="reader-end">${endCard}</div></div>
          <div class="reader-tapzones" id="tapzones"><div class="zone left" data-zone="left"></div><div class="zone mid" data-zone="mid"></div><div class="zone right" data-zone="right"></div></div>
        </div>
        <footer class="reader-footer" id="readerFooter">
          <button class="icon-btn" id="prevPageBtn" aria-label="上一页">${icon('chevronLeft', 21)}</button>
          <div class="reader-progress"><div class="bar"><i id="progressFill" style="width:0%"></i></div><span class="label" id="pageLabel">${initial} / ${pages.length}</span></div>
          <button class="icon-btn" id="nextPageBtn" aria-label="下一页">${icon('chevronRight', 21)}</button>
        </footer>
        <div class="reader-overlay" id="readerOverlay"></div>
        <aside class="reader-sheet" id="readerSheet" aria-label="阅读设置">
          <div class="group"><h4>阅读模式</h4><div class="seg" data-setting="mode">
            <button type="button" data-value="vertical">纵向滚动</button><button type="button" data-value="paged">单页翻页</button>
          </div></div>
          <div class="group"><h4>翻页方向（单页模式）</h4><div class="seg" data-setting="rtl">
            <button type="button" data-value="0">左 → 右</button><button type="button" data-value="1">右 → 左（日漫）</button>
          </div></div>
          <div class="group"><h4>页面宽度（纵向模式）</h4><div class="seg" data-setting="width">
            <button type="button" data-value="narrow">适中</button><button type="button" data-value="normal">宽</button><button type="button" data-value="wide">更宽</button><button type="button" data-value="full">铺满</button>
          </div></div>
          <div class="group"><p class="tip">轻点屏幕中间可隐藏/显示工具栏。进度会在翻页后自动同步，手机与网页共享阅读位置。</p></div>
        </aside>
        <aside class="reader-chapters" id="readerChapters" aria-label="章节目录">
          <div class="rc-head"><strong>目录</strong><button class="icon-btn" id="rcCloseBtn" aria-label="关闭目录" style="color:#f3ecdf">${icon('x', 20)}</button></div>
          <div class="rc-scroll">
            ${insideChapterItems ? `<div class="rc-section-label">本卷章节</div><div class="rc-list">${insideChapterItems}</div>` : ''}
            <div class="rc-section-label">系列卷目</div>
            <div class="rc-list">${volumeItems}</div>
          </div>
        </aside>
        <div class="reader-hint" id="readerHint"></div>
      </div>`;

    const el = {
      root: $('#readerEl'), body: $('#readerBody'), pagesEl: $('#readerPages'),
      overlay: $('#readerOverlay'), sheet: $('#readerSheet'), chapters: $('#readerChapters'),
      sync: $('#syncState'), progressFill: $('#progressFill'), pageLabel: $('#pageLabel'),
      hint: $('#readerHint'), prevBtn: $('#prevPageBtn'), nextBtn: $('#nextPageBtn'),
    };
    r.el = el;

    // ---- helpers bound to this reader instance ----
    const pageImgs = () => $$('img.page', el.pagesEl);

    function setSync(stateName) {
      if (!el.sync) return;
      el.sync.className = `sync-state ${stateName}`;
      if (stateName === 'saving') el.sync.innerHTML = `<span class="dot"></span>同步中`;
      else if (stateName === 'ok') el.sync.innerHTML = `<span class="dot"></span>已同步 ${hhmm()}`;
      else if (stateName === 'err') el.sync.innerHTML = `${icon('alert', 13)} 同步失败 · 重试`;
      else el.sync.innerHTML = `<span class="dot"></span>已同步`;
    }
    r.setSync = setSync;

    function chapterAt(page) {
      if (!r.chapters || r.chapters.length < 2) return null;
      for (const c of r.chapters) {
        if (page >= c.startPage && page < c.startPage + c.pageCount) return c;
      }
      return r.chapters[r.chapters.length - 1] || null;
    }

    function updateChapterUI() {
      const c = chapterAt(r.current);
      const sub = $('#readerSubTitle', el.root);
      if (sub) sub.textContent = c ? `${chapterTitle} · ${c.title}` : chapterTitle;
      $$('.rc-chapter-item', el.chapters).forEach((btn, i) => {
        const on = !!c && Number(btn.dataset.chIndex) === (c.index ?? i);
        btn.classList.toggle('active', on);
        const st = $('.rc-state', btn);
        if (st) st.textContent = on ? '当前' : `${btn.dataset.pages} 页`;
      });
    }

    function updateProgressUI() {
      const total = pages.length;
      el.pageLabel.textContent = `${r.current} / ${total}`;
      el.progressFill.style.width = `${Math.round((r.current / total) * 100)}%`;
      el.prevBtn.disabled = r.current <= 1;
      el.nextBtn.disabled = r.current >= total;
      el.prevBtn.style.opacity = r.current <= 1 ? '.3' : '';
      el.nextBtn.style.opacity = r.current >= total ? '.3' : '';
      updateChapterUI();
    }

    function scheduleSave(delay = 650) {
      r.dirty = true;
      setSync('saving');
      if (r.saveTimer) clearTimeout(r.saveTimer);
      r.saveTimer = setTimeout(() => { flushReaderProgress(); }, delay);
    }

    async function flushReaderProgress() {
      if (!reader || reader !== r) return;
      if (r.saving) { r.pendingFlush = true; return; }
      if (!r.dirty) return;
      if (r.saveTimer) { clearTimeout(r.saveTimer); r.saveTimer = null; }
      const page = r.current, total = pages.length, completed = page >= total;
      r.dirty = false; r.saving = true;
      try {
        const res = await fetch(`/api/v1/books/${enc(r.book.id)}/read-progress`, {
          method: 'PATCH', credentials: 'same-origin', headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ page, completed }),
        });
        if (!res.ok) throw new Error('HTTP ' + res.status);
        r.book.readProgress = { ...(r.book.readProgress || {}), page, completed, readDate: new Date().toISOString(), lastModified: new Date().toISOString() };
        if (reader === r) setSync('ok');
      } catch (e) {
        r.dirty = true;
        if (reader === r) setSync('err');
      } finally {
        r.saving = false;
        if (reader === r && r.dirty && r.pendingFlush) { r.pendingFlush = false; flushReaderProgress(); }
      }
    }
    r.flush = flushReaderProgress;

    function setCurrent(n, { fromUser = false } = {}) {
      n = clamp(n, 1, pages.length);
      if (n === r.current) return;
      r.current = n;
      updateProgressUI();
      if (r.mode === 'paged') activatePagedImage();
      if (fromUser) scheduleSave();
    }

    function activatePagedImage() {
      pageImgs().forEach((img, i) => {
        const on = i + 1 === r.current;
        img.classList.toggle('active', on);
        if (on) img.loading = 'eager';
      });
      // Preload neighbours.
      for (const k of [r.current - 1, r.current + 1]) {
        if (k >= 1 && k <= pages.length) { const im = new Image(); im.src = `/api/v1/books/${enc(r.book.id)}/pages/${k}`; }
      }
    }

    function scrollToPage(n, smooth = false) {
      const img = pageImgs()[n - 1];
      if (!img) return;
      const offset = img.getBoundingClientRect().top - el.body.getBoundingClientRect().top + el.body.scrollTop - 48;
      el.body.scrollTo({ top: Math.max(0, offset), behavior: smooth ? 'smooth' : 'auto' });
    }

    function onVerticalScroll() {
      if (!reader || reader !== r || r.mode !== 'vertical') return;
      if (r.scrollRaf) return;
      r.scrollRaf = requestAnimationFrame(() => {
        r.scrollRaf = null;
        if (reader !== r || r.mode !== 'vertical') return;
        const bodyRect = el.body.getBoundingClientRect();
        const center = bodyRect.top + el.body.clientHeight / 2;
        let idx = 1;
        for (let i = 0; i < pageImgs().length; i++) {
          const rect = pageImgs()[i].getBoundingClientRect();
          if (rect.top <= center + 2) idx = i + 1; else break;
        }
        // Snap to last page when the reader reaches the very bottom.
        if (el.body.scrollTop + el.body.clientHeight >= el.body.scrollHeight - 4) idx = pages.length;
        if (idx !== r.current) {
          r.current = idx;
          updateProgressUI();
          scheduleSave();
        }
      });
    }

    function goPage(n, opts = {}) {
      n = clamp(n, 1, pages.length);
      if (n === r.current) {
        if (r.mode === 'paged') showHint(n === 1 ? '已经是第一页' : n === pages.length ? '已经是最后一页，可在目录切换章节' : '');
        return;
      }
      if (r.mode === 'vertical') {
        setCurrent(n, { fromUser: false });
        scrollToPage(n, true);
        // If snapping put us on a different page after smooth scrolling, the scroll handler reconciles it.
        scheduleSave(800);
      } else {
        setCurrent(n, { fromUser: true });
      }
    }
    r.goPage = goPage;

    const hintTimer = { id: null };
    function showHint(text) {
      if (!text) return;
      el.hint.textContent = text;
      el.hint.classList.add('show');
      if (hintTimer.id) clearTimeout(hintTimer.id);
      hintTimer.id = setTimeout(() => el.hint.classList.remove('show'), 2200);
    }

    function setChromeHidden(hidden) {
      r.chromeHidden = hidden;
      el.root.classList.toggle('chrome-hidden', hidden);
    }

    function closePanels() {
      el.sheet.classList.remove('open');
      el.chapters.classList.remove('open');
      el.overlay.classList.remove('show');
    }
    function openSheet() {
      const isOpen = el.sheet.classList.contains('open');
      closePanels();
      if (!isOpen) { el.sheet.classList.add('open'); el.overlay.classList.add('show'); }
    }
    function openChapters() {
      const isOpen = el.chapters.classList.contains('open');
      closePanels();
      if (!isOpen) {
        el.chapters.classList.add('open'); el.overlay.classList.add('show');
        const active = $('.rc-item.active', el.chapters);
        if (active) active.scrollIntoView({ block: 'center' });
      }
    }
    r.closePanels = closePanels;

    function updateSheetState() {
      $$('.seg', el.sheet).forEach((seg) => {
        const key = seg.dataset.setting;
        const val = key === 'mode' ? r.mode : key === 'rtl' ? (r.rtl ? '1' : '0') : r.width;
        $$('button', seg).forEach((b) => b.classList.toggle('active', b.dataset.value === val));
      });
    }

    function applyMode({ scroll = true } = {}) {
      const paged = r.mode === 'paged';
      el.body.classList.toggle('paged', paged);
      el.pagesEl.style.setProperty('--page-max', WIDTH_MAP[r.width] || WIDTH_MAP.normal);
      if (paged) {
        el.body.scrollTop = 0;
        activatePagedImage();
      } else {
        pageImgs().forEach((img) => img.classList.remove('active'));
        el.body.scrollTop = 0;
        if (scroll) requestAnimationFrame(() => scrollToPage(r.current, false));
      }
      updateProgressUI();
      updateSheetState();
    }

    // ---- bind DOM events ----
    el.body.onscroll = onVerticalScroll;
    el.prevBtn.addEventListener('click', () => goPage(r.current - 1));
    el.nextBtn.addEventListener('click', () => goPage(r.current + 1));
    $('#readerBack').addEventListener('click', closeReader);
    $('#readerSettingsBtn').addEventListener('click', openSheet);
    $('#readerChaptersBtn').addEventListener('click', openChapters);
    $('#rcCloseBtn').addEventListener('click', closePanels);
    el.overlay.addEventListener('click', closePanels);
    el.sync.addEventListener('click', () => { if (el.sync.classList.contains('err')) { r.dirty = true; flushReaderProgress(); } });

    // Settings sheet segmented controls
    $$('.seg', el.sheet).forEach((seg) => {
      seg.addEventListener('click', (e) => {
        const b = e.target.closest('button[data-value]');
        if (!b) return;
        const key = seg.dataset.setting;
        if (key === 'mode') { r.mode = b.dataset.value; applyMode(); }
        else if (key === 'rtl') { r.rtl = b.dataset.value === '1'; updateSheetState(); showHint(r.rtl ? '翻页方向：从右到左' : '翻页方向：从左到右'); }
        else if (key === 'width') { r.width = b.dataset.value; el.pagesEl.style.setProperty('--page-max', WIDTH_MAP[r.width] || WIDTH_MAP.normal); updateSheetState(); if (r.mode === 'vertical') requestAnimationFrame(() => scrollToPage(r.current, false)); }
        saveReaderPrefs(r);
      });
    });

    // Tap zones (paged mode)
    $$('.zone', $('#tapzones')).forEach((z) => {
      z.addEventListener('click', () => {
        if (r.mode !== 'paged') return;
        const side = z.dataset.zone;
        if (side === 'mid') { setChromeHidden(!r.chromeHidden); return; }
        const goNext = side === 'left' ? r.rtl : !r.rtl;
        goPage(r.current + (goNext ? 1 : -1));
      });
    });

    // Swipe in paged mode
    let touch = null;
    el.body.addEventListener('touchstart', (e) => {
      if (r.mode !== 'paged' || e.touches.length !== 1) { touch = null; return; }
      touch = { x: e.touches[0].clientX, y: e.touches[0].clientY, t: Date.now() };
    }, { passive: true });
    el.body.addEventListener('touchend', (e) => {
      if (!touch || r.mode !== 'paged' || !e.changedTouches.length) { touch = null; return; }
      const dx = e.changedTouches[0].clientX - touch.x, dy = e.changedTouches[0].clientY - touch.y, dt = Date.now() - touch.t;
      touch = null;
      if (dt > 650 || Math.abs(dx) < 46 || Math.abs(dx) < Math.abs(dy) * 1.4) return;
      const swipedLeft = dx < 0;
      const goNext = r.rtl ? !swipedLeft : swipedLeft;
      goPage(r.current + (goNext ? 1 : -1));
    }, { passive: true });

    // Chapter drawer: clicking a chapter inside the current volume jumps to
    // its first page; clicking the current volume just closes the drawer.
    $$('.rc-chapter-item', el.chapters).forEach((btn) => {
      btn.addEventListener('click', (e) => {
        e.preventDefault();
        e.stopPropagation();
        const start = clamp(Number(btn.dataset.startPage) || 1, 1, pages.length);
        goPage(start);
        closePanels();
      });
    });
    $$('.rc-item:not(.rc-chapter-item)', el.chapters).forEach((a) => {
      a.addEventListener('click', (e) => {
        if (a.classList.contains('active')) { e.preventDefault(); closePanels(); }
      });
    });

    // Image load/error classes
    pageImgs().forEach((img) => {
      img.addEventListener('load', () => img.classList.add('loaded'));
      img.addEventListener('error', () => { img.classList.add('loaded', 'err'); img.alt = '这一页加载失败，请检查压缩包或重试'; });
    });

    // Keyboard for this reader (handler installed once globally, dispatches to active reader).
    r.handleKey = (e) => {
      if (e.key === 'Escape') {
        if (el.sheet.classList.contains('open') || el.chapters.classList.contains('open')) { closePanels(); e.preventDefault(); }
        else closeReader();
        return;
      }
      if (el.sheet.classList.contains('open') || el.chapters.classList.contains('open')) return;
      if (e.key === 'ArrowLeft') {
        e.preventDefault();
        if (r.mode === 'paged') goPage(r.current + (r.rtl ? 1 : -1)); else goPage(r.current - 1);
      } else if (e.key === 'ArrowRight') {
        e.preventDefault();
        if (r.mode === 'paged') goPage(r.current + (r.rtl ? -1 : 1)); else goPage(r.current + 1);
      } else if (e.key === 'ArrowDown' || e.key === 'PageDown') {
        if (r.mode === 'vertical') { e.preventDefault(); goPage(r.current + 1); }
      } else if (e.key === 'ArrowUp' || e.key === 'PageUp') {
        if (r.mode === 'vertical') { e.preventDefault(); goPage(r.current - 1); }
      } else if (e.key === ' ' || e.key === 'Spacebar') {
        e.preventDefault();
        goPage(r.current + 1);
      } else if (e.key === 'f' || e.key === 'F') {
        setChromeHidden(!r.chromeHidden);
      }
    };

    // Initial paint
    updateProgressUI();
    updateSheetState();
    applyMode();
    if (r.mode === 'vertical') {
      // Wait two frames so layout (aspect ratios, fonts) settles before restoring saved page.
      requestAnimationFrame(() => requestAnimationFrame(() => {
        if (reader !== r) return;
        const target = (r.book.readProgress && !r.book.readProgress.completed) ? r.current : initial;
        scrollToPage(target, false);
        updateProgressUI();
      }));
    } else {
      activatePagedImage();
    }
    setTimeout(() => { if (reader === r && !r.chromeHidden) showHint(r.mode === 'paged' ? '轻点两侧翻页 · 轻点中间隐藏工具栏' : '上下滚动阅读 · 进度自动同步'); }, 500);
  }

  // Global keyboard handler for reader.
  window.addEventListener('keydown', (e) => {
    if (modalOpen) {
      if (e.key === 'Escape') { closeModal(); e.preventDefault(); }
      return;
    }
    if (!reader) return;
    if (e.target && e.target.matches && e.target.matches('input, textarea, select')) return;
    if (reader.handleKey) reader.handleKey(e);
  });

  // Leave-behind safety: try to persist the last page if the tab is closed.
  window.addEventListener('pagehide', () => { if (reader) flushBeforeClose(reader); });
  document.addEventListener('visibilitychange', () => { if (document.visibilityState === 'hidden' && reader) flushBeforeClose(reader); });

  // Global delegated clicks for sidebar account/logout and cover-size popover.
  document.addEventListener('click', (e) => {
    if (e.target.closest('#accountBtn')) { openAccountModal(); return; }
    if (e.target.closest('#logoutBtn')) { doLogout(); return; }
    const pop = $('#coverSizePop');
    if (pop && !pop.hidden && !e.target.closest('.cover-size-wrap')) {
      pop.hidden = true;
      const btn = $('#coverSizeBtn');
      if (btn) btn.setAttribute('aria-expanded', 'false');
    }
  });
  document.addEventListener('keydown', (e) => {
    if ((e.key === 'Enter' || e.key === ' ') && e.target && e.target.id === 'accountBtn') { e.preventDefault(); openAccountModal(); }
  });

  // ---------------------------------------------------------------------------
  // Boot
  // ---------------------------------------------------------------------------
  document.addEventListener('click', (e) => {
    const editBtn = e.target.closest && e.target.closest('[data-edit-book]');
    if (!editBtn) return;
    e.preventDefault();
    e.stopPropagation();
    openBookMetadataModal(editBtn.dataset.editBook);
  });

  async function boot() {
    applyCoverSize(state.coverSize, false);
    try {
      state.server = await api('/api/v1/server/info', { auth: false });
      document.title = `${state.server.name || 'Nook'} · 漫画库`;
    } catch (e) { /* default branding */ }
    if (state.server && state.server.hasAdmin === false) { showLogin(); return; }
    try {
      state.user = await api('/api/v2/users/me', { auth: false });
      await loadLibraries();
      mountShell();
      if (location.hash === '#/login') history.replaceState(null, '', location.pathname);
      route();
    } catch (e) {
      showLogin();
    }
  }

  window.addEventListener('hashchange', route);
  boot();
})();
