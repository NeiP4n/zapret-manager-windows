'use strict';
// Zapret Manager for Windows — panel core: API, navigation, jobs, dialogs, small UI helpers.

const APPEARANCE_MUTATIONS = new Set([
  'ui_theme_set', 'ui_appearance_set', 'ui_background_set', 'ui_background_url_set', 'style_preset_save', 'style_preset_apply', 'style_preset_delete',
  'skin_upload', 'skin_remove', 'skin_steam_import', 'skin_steam_cdn', 'backup_restore'
]);

const SIMPLE_PAGE_LABELS = {
  simple: 'Главная', dash: 'Главная', zapret: 'Защита сайтов', vpn: 'VPN и маршруты', hosts: 'Фильтрация сайтов',
  appearance: 'Оформление', system: 'Система', zapret2: 'Дополнительная защита', byetube: 'Доступ к видеосервисам',
  steer: 'Маршруты через VPN', forkozz: 'Маршруты через VPN · альтернативный', mixomo: 'Другой VPN-движок',
  awg: 'Amnezia / WARP', doh: 'Защита DNS-запросов', tgproxy: 'Прокси Telegram',
};

const SIMPLE_PAGE_INTROS = {
  zapret: 'Включайте защиту, если сайт блокирует провайдер. Если он не открылся, попробуйте другой способ обхода.',
  zapret2: 'Дополнительный способ обхода. Включайте его, если обычная защита не помогла.',
  byetube: 'Дополнительный способ доступа к видеосайтам через локальный прокси.',
  vpn: 'Включите VPN, выберите сервер и укажите, куда направлять остальной трафик. Сайты и программы настраиваются на главной схеме.',
  steer: 'Выберите, какие сайты направлять через VPN-серверы. Маршрут определяет, куда пойдёт их интернет-трафик.',
  forkozz: 'Альтернативный список маршрутов через VPN. Используйте его, если основной список вам не подходит.',
  mixomo: 'Подключение к другому VPN-движку. Не включайте его одновременно с управляемым VPN без необходимости.',
  awg: 'AmneziaWG и WARP — дополнительные способы защищённого подключения к интернету.',
  hosts: 'Включайте готовые наборы, чтобы блокировать выбранные сайты на этом компьютере.',
  doh: 'DNS находит адрес сайта. Защищённый DNS шифрует этот запрос при отправке провайдеру.',
  tgproxy: 'Прокси помогает подключить Telegram через отдельный сетевой маршрут.',
  appearance: 'Настройте тему, цвета и форму карточек. Изменения можно сразу увидеть в предварительном просмотре.',
  system: 'Настройки программы и компьютера.',
};

const ZM = {
  pages: {}, order: [], cur: null, timer: null, theme: ZMTheme.initial, palette: {}, serverTheme: ZMTheme.server, themeRevision: 0, themePoll: 0, themePollApplied: 0, themeSet: false, appearanceRevision: null, dash: null, uiMode: 'advanced',
  jobDialogTail: Promise.resolve(),
  activeJobCount: 0, polling: false,

  page(id, def) { this.pages[id] = def; this.order.push(id); },

  async api(cmd, args) {
    args = args || {};
    if (APPEARANCE_MUTATIONS.has(cmd)) {
      if (this.appearanceRevision === null) {
        const current = await this.api('status');
        this.appearanceRevision = String(current.appearance_revision ?? '');
      }
      args = { ...args, expectedRevision: String(args.expectedRevision ?? args.expected_revision ?? this.appearanceRevision) };
    }
    let r;
    try {
      r = await fetch('/api/' + cmd, { method: 'POST', headers: { 'X-ZM': '1', 'Content-Type': 'application/json' }, body: JSON.stringify(args || {}) });
    } catch (e) { throw new Error('Служба Zapret Manager не отвечает'); }
    const j = await r.json().catch(() => ({ error: 'Неверный ответ сервера' }));
    if (j && j.auth) { document.getElementById('page').innerHTML = '<div class="zm-card"><h3>Нет доступа</h3><p>Откройте панель ярлыком «Zapret Manager».</p></div>'; throw new Error(j.error); }
    if (j && j.conflict) {
      this.adoptAppearance(j.conflict);
      const e = new Error(j.error || 'Conflict: настройки изменены в другой вкладке');
      e.conflict = j.conflict;
      throw e;
    }
    if (j && j.error) throw new Error(j.error);
    if (j && j.appearance) this.adoptAppearance(j.appearance);
    return j;
  },

  async setUIMode(mode) {
    const r = await this.api('ui_mode_set', { mode });
    this.uiMode = r.ui_mode;
    await this.pollDash();
    const target = this.uiMode === 'simple' ? 'simple' : 'dash';
    if (this.cur !== target) {
      history.replaceState(null, '', '#' + target);
      await this.go(target);
    }
    return r;
  },

  // call: API + toast on error; returns null on failure. Starts a job dialog if the API returned one.
  // opts.mode picks how a returned job is presented (see jobDialog): 'auto'
  // (default; closes after success), 'modal' (waits for «Закрыть»), and
  // 'quiet' (no window unless the job fails). opts.busy is a control (a toggle)
  // to hold disabled for the duration of the call.
  async call(cmd, args, opts) {
    opts = opts || {};
    const busyEl = opts.busy || null;
    let busyTog = null;
    if (busyEl) {
      busyEl.disabled = true;
      busyTog = busyEl.closest('.tog');
      if (busyTog) busyTog.classList.add('busy');
    }
    try {
      const r = await this.api(cmd, args);
      if (r && r.job) {
        const mode = opts.mode || 'auto';
        this.activeJobCount++;
        let terminal;
        try { terminal = await this.queuedJobDialog(r.job, opts.title || 'Выполняется операция', mode); }
        finally { this.activeJobCount = Math.max(0, this.activeJobCount - 1); }
        await this.pollDash();
        if (terminal && terminal.failed) {
          if (opts.onFailure) {
            try { if (await opts.onFailure(terminal)) return { job: r.job, recovered: true }; }
            catch (e) { this.toast(e.message || String(e), 'err'); }
          }
          if (!terminal.conflict) this.toast(terminal.error || 'Операция завершилась с ошибкой', 'err');
          return null;
        }
      }
      else if (opts.ok) this.toast(opts.ok, 'ok');
      if (opts.reload !== false) this.refresh();
      return r;
    } catch (e) { this.toast(e.message, 'err'); return null; }
    finally {
      if (busyEl) { busyEl.disabled = false; if (busyTog) busyTog.classList.remove('busy'); }
    }
  },

  toast(msg, kind) {
    const now = Date.now();
    const key = `${kind || ''}\n${String(msg)}`;
    this.recentToasts ||= new Map();
    const last = this.recentToasts.get(key) || 0;
    if (now - last < 5000) return;
    this.recentToasts.set(key, now);
    setTimeout(() => { if (this.recentToasts.get(key) === now) this.recentToasts.delete(key); }, 5100);
    const t = document.createElement('div');
    t.className = 'toast ' + (kind || '');
    t.textContent = msg;
    document.getElementById('toasts').appendChild(t);
    setTimeout(() => t.remove(), kind === 'err' ? 9000 : 3500);
  },

  modal(html) {
    const m = document.getElementById('modal');
    m.innerHTML = '<div class="zm-dialog">' + html + '</div>';
    m.hidden = false;
    return m.firstChild;
  },
  closeModal() { const m = document.getElementById('modal'); m.hidden = true; m.innerHTML = ''; },

  confirm(title, text, okLabel, danger) {
    return new Promise(res => {
      const d = this.modal(`<h3>${esc(title)}</h3><p class="muted">${text || ''}</p>
        <div class="zm-actions"><button class="btn" data-x="no">Отмена</button><button class="btn ${danger ? 'dng' : 'pri'}" data-x="yes">${esc(okLabel || 'Продолжить')}</button></div>`);
      d.addEventListener('click', e => { const x = e.target.dataset.x; if (x) { this.closeModal(); res(x === 'yes'); } });
    });
  },

  prompt(title, text, value, multiline) {
    return new Promise(res => {
      const d = this.modal(`<h3>${esc(title)}</h3><p class="muted">${text || ''}</p>
        ${multiline ? `<textarea class="mono" id="pv">${esc(value || '')}</textarea>` : `<input type="text" id="pv" style="width:100%" value="${esc(value || '')}">`}
        <div class="zm-actions"><button class="btn" data-x="no">Отмена</button><button class="btn pri" data-x="yes">OK</button></div>`);
      const inp = d.querySelector('#pv'); inp.focus();
      d.addEventListener('click', e => { const x = e.target.dataset.x; if (x) { const v = inp.value; this.closeModal(); res(x === 'yes' ? v : null); } });
    });
  },

  // A job may be accepted with HTTP 200 yet later reject a stale revision.
  // The terminal Conflict is authoritative, so refresh every affected control.
  processAppearanceJobConflict(job, state) {
    if (!state || !state.conflict) return;
    const c = state.conflict;
    const key = job + ':' + String(c.revision ?? '');
    if (this.lastAppearanceConflict === key) return;
    this.lastAppearanceConflict = key;
    this.adoptAppearance(c);
    this.pollDash();
    this.refresh();
    this.toast('Conflict: оформление изменено в другой вкладке. Данные обновлены.', 'err');
  },

  // jobDialog tails a background job. The mode picks how much window the
  // user gets — a window is a cost, not a default:
  //  - 'modal' (default): the window is shown and waits for «Закрыть».
  //  - 'auto': the window is shown while the job runs and closes itself on
  //    success — nobody should have to click «Закрыть» just to dismiss the
  //    word «Готово». On failure (or a follow-up action) it stays open.
  //  - 'quiet': no window while the job runs; it opens if the job fails.
  //  - 'silent': no window; the caller handles failure and reports state.
  // A job that ends with a follow-up action (state.action, e.g.
  // "defender:zapret") gets that action as a button right in this dialog —
  // the error text in the log names the button, so it must exist in the same
  // window (in 1.2.1 it only existed in the install card behind the dialog).
  // Pressing it starts the follow-up job and the dialog tails the new job
  // without closing.
  jobDialog(job, title, mode) {
    if (mode === 'quiet' || mode === 'silent') {
      return new Promise(res => {
        const poll = async () => {
          let st = null;
          try { st = await this.api('job_status', { job }); } catch (e) { /* service hiccup — keep polling */ }
          if (st && !st.running) {
            this.processAppearanceJobConflict(job, st);
            if ((st.failed || st.action) && mode === 'quiet') { this.jobDialog(job, title, 'modal').then(() => res(st)); }
            else res(st);
            return;
          }
          setTimeout(poll, 700);
        };
        poll();
      });
    }
    return new Promise(res => {
      const d = this.modal(`<h3><span class="spin" id="jspin"></span> <span id="jtitle">${esc(title)}</span></h3><pre class="log" id="jlog"></pre>
        <div class="zm-actions"><button class="btn pri" data-x="defallow" style="display:none">Разрешить в Защитнике и повторить</button><button class="btn dng" data-x="cancel">Прервать</button><button class="btn pri" data-x="close" disabled>Закрыть</button></div>`);
      const log = d.querySelector('#jlog');
      const spinEl = d.querySelector('#jspin');
      const titleEl = d.querySelector('#jtitle');
      const defBtn = d.querySelector('[data-x=defallow]');
      const cancelBtn = d.querySelector('[data-x=cancel]');
      const closeBtn = d.querySelector('[data-x=close]');
      let cur = job, from = 0, done = false, action = '', terminal = null;
      const follow = (jobName, jobTitle) => {
        cur = jobName; from = 0; done = false; action = ''; terminal = null;
        if (jobTitle) titleEl.textContent = jobTitle;
        spinEl.style.display = '';
        defBtn.style.display = 'none';
        cancelBtn.disabled = false;
        closeBtn.disabled = true;
        tick();
      };
      d.addEventListener('click', async e => {
        const x = e.target.dataset.x;
        if (x === 'cancel' && !done) { await this.api('jobs_cancel', { job: cur }).catch(() => {}); }
        if (x === 'close' && done) { this.closeModal(); res(terminal); }
        if (x === 'defallow' && done && action) {
          const z2 = action === 'defender:zapret2';
          defBtn.disabled = true;
          try {
            const r = await this.api(z2 ? 'z2_action' : 'zapret_action', { action: 'defender_allow' });
            if (r && r.job) {
              log.insertAdjacentHTML('beforeend', '\n');
              follow(r.job, z2 ? 'Исключение Защитника и установка Zapret2' : 'Исключение Защитника и установка Zapret');
            } else {
              defBtn.disabled = false;
            }
          } catch (err) {
            log.insertAdjacentHTML('beforeend', `<span class="e">${esc(err.message)}</span>\n`);
            log.scrollTop = log.scrollHeight;
            defBtn.disabled = false;
          }
        }
      });
      const tick = async () => {
        let r;
        try { r = await this.api('log_tail', { job: cur, from }); } catch (e) { log.insertAdjacentHTML('beforeend', `<span class="e">${esc(e.message)}</span>\n`); }
        if (r) {
          for (const l of r.lines || []) log.insertAdjacentHTML('beforeend', fmtLog(l) + '\n');
          from += (r.lines || []).length;
          log.scrollTop = log.scrollHeight;
          if (!r.state.running) {
            terminal = r.state;
            this.processAppearanceJobConflict(cur, terminal);
            done = true;
            action = r.state.action || '';
            spinEl.style.display = 'none';
            cancelBtn.disabled = true;
            closeBtn.disabled = false; closeBtn.focus();
            if (action.startsWith('defender:')) defBtn.style.display = '';
            log.insertAdjacentHTML('beforeend', r.state.interrupted ? `<span class="e">Прервано перезапуском службы</span>` : r.state.failed ? `<span class="e">Операция завершилась с ошибкой</span>` : `<span class="k">Готово</span>`);
            log.scrollTop = log.scrollHeight;
            if (mode === 'auto' && !r.state.failed && !action) {
              // Success needs no ceremony: a short beat so «Готово» registers,
              // then the window goes away by itself.
              setTimeout(() => {
                const m = document.getElementById('modal');
                if (m && m.contains(d)) { this.closeModal(); res(terminal); }
              }, 900);
            }
            return;
          }
        }
        setTimeout(tick, 600);
      };
      tick();
    });
  },

  queuedJobDialog(job, title, mode) {
    const show = () => this.jobDialog(job, title, mode);
    const pending = this.jobDialogTail.then(show, show);
    this.jobDialogTail = pending.catch(() => {});
    return pending;
  },

  nav() {
    if (this.uiMode === 'simple') {
      const primary = [['Главная', 'simple'], ['Защита сайтов', 'zapret'], ['VPN и маршруты', 'vpn'], ['Сеть', 'hosts']];
      const primaryIDs = new Set(primary.map(([, id]) => id).concat('system', 'dash', 'appearance'));
      const nav = document.getElementById('nav');
      const focused = nav.contains(document.activeElement) ? document.activeElement.getAttribute('href') : null;
      const linkHTML = ([label, id]) => {
        const p = this.pages[id], st = p.dot ? p.dot(this.dash) : '';
        return `<a href="#${id}" class="${this.cur === id ? 'on' : ''}">${esc(label)}${st ? `<span class="dot ${st}"></span>` : ''}</a>`;
      };
      const mainLinks = primary.filter(([, id]) => this.pages[id]).map(linkHTML).join('');
      const extra = this.order.filter(id => !primaryIDs.has(id) && this.pages[id]).map(id => [SIMPLE_PAGE_LABELS[id] || this.pages[id].title, id]);
      const wasOpen = nav.querySelector('.zm-nav-more')?.open;
      const extraOpen = (wasOpen || extra.some(([, id]) => id === this.cur)) ? ' open' : '';
      const currentSidebar = document.documentElement.getAttribute('data-sidebar') || (this.dash && this.dash.theme_palette && this.dash.theme_palette.sidebar_position) || this.palette.sidebar_position;
      const horizontal = ['top','bottom'].includes(currentSidebar);
      const extraHTML = !extra.length ? '' : horizontal ? extra.map(linkHTML).join('') : `<details class="zm-nav-more"${extraOpen}><summary>Дополнительно</summary>${extra.map(linkHTML).join('')}</details>`;
      const systemHTML = this.pages.system ? linkHTML(['Система', 'system']) : '';
      const markup = mainLinks + extraHTML + systemHTML;
      if (nav.innerHTML !== markup) nav.innerHTML = markup;
      if (focused) { const link = Array.from(nav.querySelectorAll('a')).find(a => a.getAttribute('href') === focused); if (link) link.focus({ preventScroll: true }); }
      const appearanceLink = document.getElementById('appearanceLink');
      if (appearanceLink) appearanceLink.classList.toggle('on', this.cur === 'appearance');
      return;
    }
    const groups = [
      ['', ['dash']], ['Обход блокировок', ['zapret', 'zapret2', 'bytetube']],
      ['VPN и маршрутизация', ['vpn', 'steer', 'forkozz', 'mixomo', 'awg']],
      ['Сеть', ['hosts', 'doh', 'tgproxy']], ['', ['system']],
    ];
    let h = '';
    for (const [g, ids] of groups) {
      if (g) h += `<div class="grp">${g}</div>`;
      for (const id of ids) {
        const p = this.pages[id];
        if (!p) continue;
        const st = p.dot ? p.dot(this.dash) : '';
        h += `<a href="#${id}" class="${this.cur === id ? 'on' : ''}">${esc(p.title)}${st ? `<span class="dot ${st}"></span>` : ''}</a>`;
      }
    }
    const nav = document.getElementById('nav');
    const focused = nav.contains(document.activeElement) ? document.activeElement.getAttribute('href') : null;
    if (nav.innerHTML !== h) nav.innerHTML = h;
    if (focused) {
      const link = Array.from(nav.querySelectorAll('a')).find(a => a.getAttribute('href') === focused);
      if (link) link.focus({ preventScroll: true });
    }
    const appearanceLink = document.getElementById('appearanceLink');
    if (appearanceLink) appearanceLink.classList.toggle('on', this.cur === 'appearance');
  },

  async go(id) {
    if (this.uiMode === 'simple' && id === 'dash') id = 'simple';
    else if (this.uiMode !== 'simple' && id === 'simple') id = 'dash';
    if (!this.pages[id]) id = 'dash';
    this.cur = id;
    const side = document.getElementById('side');
    const burger = document.getElementById('burger');
    if (side.classList.contains('open') && side.contains(document.activeElement)) burger.focus();
    side.classList.remove('open');
    burger.setAttribute('aria-expanded', 'false');
    document.getElementById('title').textContent = this.uiMode === 'simple' ? (SIMPLE_PAGE_LABELS[id] || this.pages[id].title) : this.pages[id].title;
    this.nav();
    const el = document.getElementById('page');
    el.classList.remove('zm-page-enter');
    el.innerHTML = '<div class="empty"><span class="spin"></span></div>';
    el.dataset.page = id;
    await this.render();
    if (this.cur === id) {
      el.classList.add('zm-page-enter');
      setTimeout(() => el.classList.remove('zm-page-enter'), 260);
    }
  },

  async render() {
    const id = this.cur, el = document.getElementById('page');
    document.body.classList.toggle('zm-simple-mode', this.uiMode === 'simple');
    try {
      const html = await this.pages[id].render(el);
      if (this.cur !== id) return;
      if (typeof html === 'string') {
        const intro = this.uiMode === 'simple' && SIMPLE_PAGE_INTROS[id] ? `<aside class="zm-simple-page-intro">${esc(SIMPLE_PAGE_INTROS[id])}</aside>` : '';
        el.innerHTML = intro + html;
      }
      if (this.pages[id].mounted) this.pages[id].mounted(el);
    } catch (e) {
      el.innerHTML = `<div class="zm-card"><h3>Ошибка</h3><p>${esc(e.message)}</p></div>`;
    }
  },

  // refresh re-renders the current page keeping scroll position and editor contents untouched.
  async refresh() {
    const p = this.pages[this.cur];
    if (p && p.noAutoRefresh) { if (p.update) await p.update(); return; }
    const y = window.scrollY;
    await this.render();
    window.scrollTo(0, y);
  },

  async pollDash() {
    if (this.polling) return;
    if (document.hidden && this.activeJobCount === 0 && !(this.dash && this.dash.jobs && this.dash.jobs.length)) return;
    this.polling = true;
    const revision = this.themeRevision;
    const themePoll = ++this.themePoll;
    try {
      this.dash = await this.api('status');
      if (typeof ZMAppIcon !== 'undefined') ZMAppIcon.apply(this.dash.app_icon);
      this.uiMode = this.dash.ui_mode || 'advanced';
      this.nav();
      const jobs = (this.dash.jobs || []).map(j => `<span class="badge warn"><span class="spin"></span>${esc(j.label)}</span>`).join('');
      document.getElementById('topJobs').innerHTML = jobs;
      const ver = document.getElementById('ver');
      if (this.self && this.self.newer) ver.innerHTML = `<button class="btn sm pri" data-selfupd="1" title="Обновить Zapret Manager">↑ ${esc(this.self.latest)}</button>`;
      else ver.textContent = 'v' + this.dash.sys.version + (this.dash.sys.dev ? ' · dev' : '');
      if (!this.selfChecked) { this.selfChecked = true; this.api('self_check').then(r => { this.self = r; this.nav(); if (r.newer) { this.pollDash(); if (this.cur === 'dash') this.refresh(); } }).catch(() => {}); }
      // Ignore stale/out-of-order status requests and requests overlapping a write.
      if (!this.themeSet && revision === this.themeRevision && themePoll > this.themePollApplied && ZMTheme.valid(this.dash.theme)) {
        this.themePollApplied = themePoll;
        if (this.dash.appearance_revision === undefined || this.dash.appearance_revision === null || this.dash.appearance_revision === '') {
          // Older service responses (and offline fixture data) have no revision.
          // Preserve theme polling without weakening revision checks for writes.
          if (!this.appearanceDraftDirty && (this.serverTheme !== this.dash.theme || this.theme !== this.dash.theme || JSON.stringify(this.palette) !== JSON.stringify(this.dash.theme_palette || {}))) {
            this.serverTheme = this.dash.theme;
            this.applyTheme(this.serverTheme);
            this.palette = this.dash.theme_palette || {};
            this.applyPalette(this.palette);
            this.themeCommitted();
          }
        } else {
          this.adoptAppearance({ revision: this.dash.appearance_revision, theme: this.dash.theme, palette: this.dash.theme_palette || {} });
        }
      }
      const p = this.pages[this.cur];
      if (p && p.live) p.live(this.dash);
    } catch (e) { /* shown elsewhere */ }
    finally { this.polling = false; }
  },

  adoptAppearance(snapshot) {
    if (!snapshot) return;
    if (typeof snapshot.palette === 'string') { try { snapshot = { ...snapshot, palette: JSON.parse(snapshot.palette) }; } catch (e) {} }
    const v = String(snapshot.revision ?? '');
    if (!/^\d+$/.test(v)) return;
    if (this.appearanceRevision !== null && /^\d+$/.test(this.appearanceRevision) &&
        BigInt(v) < BigInt(this.appearanceRevision)) return;
    this.appearanceRevision = v;
    if (ZMTheme.valid(snapshot.theme)) {
      this.serverTheme = snapshot.theme;
      if (!this.themeSet && !this.appearanceDraftDirty && this.theme !== snapshot.theme) {
        this.applyTheme(snapshot.theme);
        this.themeCommitted();
      }
    }
    if (!this.themeSet && !this.appearanceDraftDirty && snapshot.palette && JSON.stringify(this.palette) !== JSON.stringify(snapshot.palette)) {
      this.palette = snapshot.palette;
      this.applyPalette(this.palette);
    }
  },

  syncThemeControls() {
    for (const id of ['themeBtn', 'skin']) {
      const el = document.getElementById(id);
      if (el) {
        el.value = this.theme;
        el.disabled = this.themeSet;
      }
    }
  },

  applyTheme(t) {
    this.theme = ZMTheme.valid(t) ? t : 'dark';
    ZMTheme.paint(this.theme);
    ZMTheme.save(this.theme);
    this.syncThemeControls();
    const p = this.pages[this.cur];
    if (p && p.themeChanged) p.themeChanged();
  },

  applyPalette(palette) {
    palette = palette && typeof palette === 'object' ? palette : {};
    const root = document.documentElement;
    const vars = { background: '--bg', panel: '--panel', sidebar: '--side', text: '--text', muted: '--muted', accent: '--accent', border: '--line' };
    Object.values(vars).forEach(v => root.style.removeProperty(v));
    for (const [key, css] of Object.entries(vars)) {
      const value = palette[key];
      if (/^#[0-9a-f]{6}$/i.test(value || '')) root.style.setProperty(css, value);
    }
    const transparency = Math.max(0, Math.min(80, Number(palette.panel_transparency ?? 0)));
    const surfaceMix = `${100 - transparency}%`;
    root.style.setProperty('--panel-surface', `color-mix(in srgb, var(--panel) ${surfaceMix}, transparent)`);
    root.style.setProperty('--side-surface', `color-mix(in srgb, var(--side) ${surfaceMix}, transparent)`);
    root.style.setProperty('--inset-surface', `color-mix(in srgb, var(--bg) ${surfaceMix}, transparent)`);
    if (Number.isInteger(palette.radius) && palette.radius >= 0 && palette.radius <= 24) root.style.setProperty('--r', `${palette.radius}px`);
    else root.style.removeProperty('--r');
    const backgrounds = { flat: 'none', glow: 'radial-gradient(ellipse at 18% 0%, color-mix(in srgb, var(--accent) 12%, transparent), transparent 58%)', gradient: 'linear-gradient(145deg, color-mix(in srgb, var(--bg) 94%, var(--accent)), var(--bg) 58%)' };
    root.style.setProperty('--page-bg-image', backgrounds[palette.backdrop] || 'none');
    const fonts = { system: '"Segoe UI Variable Text", "Segoe UI", -apple-system, "Noto Sans", Arial, sans-serif', serif: '"Iowan Old Style", "Palatino Linotype", "Noto Serif", Georgia, serif', mono: '"Cascadia Mono", Consolas, monospace' };
    root.style.setProperty('--font', fonts[palette.font] || fonts.system);
    root.style.setProperty('--accent-bg', 'color-mix(in srgb, var(--accent) 16%, transparent)');
    root.style.setProperty('--accent-2', 'color-mix(in srgb, var(--accent) 82%, var(--text))');
    const accent = (palette.accent || '').replace('#', '');
    const rgb = accent.length === 6 ? [0, 2, 4].map(i => parseInt(accent.slice(i, i + 2), 16)) : null;
    const lightness = rgb ? (0.2126 * rgb[0] + 0.7152 * rgb[1] + 0.0722 * rgb[2]) / 255 : 0.5;
    root.style.setProperty('--on-accent', lightness > 0.62 ? '#211e1b' : '#fffaf4');
    root.style.setProperty('--focus', 'var(--accent)');
    root.style.setProperty('--control-line', 'var(--line)');
    root.style.setProperty('--control-hover', 'color-mix(in srgb, var(--text) 32%, transparent)');
    root.style.setProperty('--hover', 'color-mix(in srgb, var(--text) 6%, transparent)');
    root.style.setProperty('--active', 'color-mix(in srgb, var(--panel-surface) 88%, var(--text))');
    root.style.setProperty('--code', 'var(--panel-surface)');
    const sidebar = ['left','right','top','bottom'].includes(palette.sidebar_position) ? palette.sidebar_position : 'left';
    const previousSidebar = root.getAttribute('data-sidebar');
    const sidebarChanged = previousSidebar !== sidebar;
    root.setAttribute('data-sidebar', sidebar);
    if (sidebarChanged && previousSidebar) {
      document.body.classList.remove('zm-layout-transition');
      void document.body.offsetWidth;
      document.body.classList.add('zm-layout-transition');
      clearTimeout(this.layoutMotionTimer);
      this.layoutMotionTimer = setTimeout(() => document.body.classList.remove('zm-layout-transition'), 360);
    }
    if (sidebarChanged && this.pages) this.nav();
    root.setAttribute('data-glass', palette.glass ? 'true' : 'false');
    root.style.setProperty('--media-opacity', `${Math.max(0, Math.min(100, Number(palette.media_opacity ?? 35))) / 100}`);
    const mediaLayer = document.getElementById('zm-bg-media');
    const mediaToken = `${palette.media || ''}:${this.appearanceRevision || '0'}`;
    if (mediaLayer && mediaLayer.dataset.media !== mediaToken) {
      mediaLayer.dataset.media = mediaToken;
      if (!palette.media) mediaLayer.innerHTML = '';
      else if (['mp4','webm'].includes(palette.media)) mediaLayer.innerHTML = `<video autoplay muted loop playsinline src="/appearance-background?v=${encodeURIComponent(this.appearanceRevision || '0')}"></video>`;
      else mediaLayer.innerHTML = `<img alt="" src="/appearance-background?v=${encodeURIComponent(this.appearanceRevision || '0')}">`;
    }
    if (mediaLayer) mediaLayer.hidden = !palette.media || palette.backdrop !== 'media';
    const p = this.pages[this.cur];
    if (p && p.appearanceChanged) p.appearanceChanged();
  },

  themeCommitted() {
    const p = this.pages[this.cur];
    if (p && p.themeCommitted) p.themeCommitted();
  },

  async selectTheme(t) {
    if (!ZMTheme.valid(t) || this.themeSet) {
      this.syncThemeControls();
      return false;
    }
    const previous = this.theme;
    this.themeSet = true;
    this.themeRevision++;
    try {
      this.applyTheme(t);
      await this.api('ui_theme_set', { theme: t });
      this.serverTheme = t;
      this.themeCommitted();
      this.toast('Тема: ' + { dark: 'Тёмная', light: 'Светлая', auto: 'Системная', ultrakill: 'ULTRAKILL' }[t]);
      return true;
    } catch (e) {
      this.applyTheme(e.conflict && ZMTheme.valid(e.conflict.theme) ? e.conflict.theme : previous);
      this.toast('Не удалось сохранить тему: ' + e.message, 'err');
      return false;
    } finally {
      this.themeSet = false;
      this.themeRevision++;
      this.syncThemeControls();
    }
  },

  start() {
    const side = document.getElementById('side');
    const burger = document.getElementById('burger');
    this.syncThemeControls();
    burger.onclick = () => {
      const open = side.classList.toggle('open');
      burger.setAttribute('aria-expanded', String(open));
      if (open) (side.querySelector('#nav a.on') || side.querySelector('#nav a')).focus();
    };
    document.addEventListener('keydown', e => {
      if (e.key === 'Escape' && side.classList.contains('open') && document.getElementById('modal').hidden) {
        side.classList.remove('open');
        burger.setAttribute('aria-expanded', 'false');
        burger.focus();
      }
    });
    document.addEventListener('visibilitychange', () => {
      if (!document.hidden) {
        this.pollDash();
        const page = this.pages[this.cur];
        if (page && page.update) page.update();
      }
    });
    document.addEventListener('click', e => {
      const summary = e.target.closest('.zm-nav-more > summary');
      if (summary) { e.preventDefault(); const box = summary.parentElement; box.open = !box.open; return; }
      const b = e.target.closest('[data-act]');
      if (b && !b.disabled) { e.preventDefault(); const p = this.pages[this.cur]; const fn = p && p.act && p.act[b.dataset.act]; if (fn) fn.call(p, b, e); }
      if (e.target.closest('[data-fixconf]')) { e.preventDefault(); fixConflicts(); return; }
      if (e.target.closest('[data-selfupd]')) { e.preventDefault(); updateSelf(); return; }
      const u = e.target.closest('[data-upd]'); if (u) { e.preventDefault(); updateComponent(u.dataset.upd); return; }
      const s = e.target.closest('.secret'); if (s) s.classList.toggle('open');
      const c = e.target.closest('[data-copy]'); if (c) copy(c.dataset.copy);
    });
    document.addEventListener('change', e => {
      const b = e.target.closest('[data-chg]');
      if (b) { const p = this.pages[this.cur]; const fn = p && p.act && p.act[b.dataset.chg]; if (fn) fn.call(p, b, e); }
    });
    document.addEventListener('input', e => {
      if (!e.target.matches('[data-live="appearance"]')) return;
      const p = this.pages[this.cur]; if (p && p.act && p.act.preview) p.act.preview.call(p, e.target, e);
    });
    window.addEventListener('hashchange', () => this.go(location.hash.slice(1)));
    this.pollDash().then(() => {
      if (this.dash && this.dash.onboarding_pending) { UIModeOnboarding.open(); return; }
      this.go(location.hash.slice(1) || 'dash');
    });
    this.timer = setInterval(() => this.pollDash(), 5000);
  },
};

// ---------- helpers ----------
function esc(s) { return String(s == null ? '' : s).replace(/[&<>"']/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' })[c]); }
function fmtLog(l) {
  const s = esc(l);
  if (/^==>/.test(l)) return `<span class="h">${s}</span>`;
  if (/^(ОШИБКА|!!)/.test(l)) return `<span class="e">${s}</span>`;
  if (/✓/.test(l)) return `<span class="k">${s}</span>`;
  return s;
}
function badge(kind, text) { return `<span class="badge ${kind}"><span class="dot"></span>${esc(text)}</span>`; }
function stBadge(installed, running, txt) {
  if (!installed) return badge('off', (txt && txt.ni) || 'не установлен');
  return running ? badge('ok', (txt && txt.on) || 'работает') : badge('bad', (txt && txt.off) || 'остановлен');
}
function card(title, body, right, cls) {
  return `<div class="zm-card ${cls || ''}"><h3>${title}${right ? `<span class="r">${right}</span>` : ''}</h3>${body}</div>`;
}
function btn(act, label, cls, data) {
  let d = '';
  for (const k in (data || {})) d += ` data-${k}="${esc(data[k])}"`;
  return `<button class="btn ${cls || ''}" data-act="${act}"${d}>${label}</button>`;
}
function tog(id, title, sub, on, chg, data) {
  let d = '';
  for (const k in (data || {})) d += ` data-${k}="${esc(data[k])}"`;
  return `<div class="tog"><div class="t"><b>${title}</b>${sub ? `<small>${sub}</small>` : ''}</div>
    <label class="switch"><input type="checkbox" id="${id}" ${on ? 'checked' : ''} data-chg="${chg}"${d}><i></i></label></div>`;
}
function row(label, val) { return `<div class="zm-row"><span class="lbl">${label}</span><span>${val}</span></div>`; }
function sel(id, opts, cur, chg) {
  return `<select id="${id}" ${chg ? `data-chg="${chg}"` : ''}>${opts.map(o => {
    const [v, t] = Array.isArray(o) ? o : [o, o];
    return `<option value="${esc(v)}" ${String(v) === String(cur) ? 'selected' : ''}>${esc(t)}</option>`;
  }).join('')}</select>`;
}
function val(id) { const e = document.getElementById(id); return e ? (e.type === 'checkbox' ? e.checked : e.value) : ''; }
function field(label, inner) { return `<label class="field"><span>${label}</span>${inner}</label>`; }
function dur(s) {
  s = +s || 0;
  const d = Math.floor(s / 86400), h = Math.floor(s % 86400 / 3600), m = Math.floor(s % 3600 / 60);
  return d ? `${d} д ${h} ч` : h ? `${h} ч ${m} мин` : `${m} мин`;
}
function bytes(n) { n = +n || 0; const u = ['Б', 'КБ', 'МБ', 'ГБ', 'ТБ']; let i = 0; while (n >= 1024 && i < 4) { n /= 1024; i++; } return n.toFixed(i ? 1 : 0) + ' ' + u[i]; }
function when(ts) { return ts ? new Date(ts * 1000).toLocaleString('ru-RU', { day: '2-digit', month: '2-digit', hour: '2-digit', minute: '2-digit' }) : '—'; }
function copy(t) {
  (navigator.clipboard ? navigator.clipboard.writeText(t) : Promise.reject()).then(() => ZM.toast('Скопировано', 'ok')).catch(() => {
    const a = document.createElement('textarea'); a.value = t; document.body.appendChild(a); a.select();
    try { document.execCommand('copy'); ZM.toast('Скопировано', 'ok'); } catch (e) { ZM.toast('Не удалось скопировать — выделите вручную', 'err'); }
    a.remove();
  });
}
function notice(kind, html) { return `<div class="notice ${kind}">${html}</div>`; }
function procInfo(p) {
  if (!p || !p.managed) return '';
  let s = p.running ? `PID ${p.pid}, работает ${dur(p.uptime)}` : 'не запущен';
  if (p.restarts) s += `, перезапусков: ${p.restarts}`;
  if (p.last_error && !p.running) s += ` — ${esc(p.last_error)}`;
  return `<span class="muted">${s}</span>`;
}
// tabs: keeps the selected tab per page
function tabs(page, list, cur) {
  return `<div class="tabs">${list.map(([id, t]) => `<button data-act="tab" data-tab="${id}" class="${cur === id ? 'on' : ''}">${t}</button>`).join('')}</div>`;
}
async function logViewer(name) {
  const r = await ZM.api('proc_log', { name });
  ZM.modal(`<h3>Журнал: ${esc(name)}</h3><pre class="log">${(r.lines || []).map(fmtLog).join('\n') || 'пусто'}</pre>
    <div class="zm-actions"><button class="btn pri" onclick="ZM.closeModal()">Закрыть</button></div>`);
}

// ---------- foreign zapret / GoodbyeDPI ----------
function conflictsBlock(list) {
  if (!list || !list.length) return '';
  return `<div class="notice bad"><b>Найден другой zapret — он перехватывает тот же трафик через WinDivert, и обход работать не будет.</b>
    <ul style="margin:6px 0 8px 18px;padding:0">${list.map(c => `<li>${esc(c.text)}${c.pids ? ` <span class="muted">(PID ${c.pids.join(', ')})</span>` : ''}</li>`).join('')}</ul>
    <button class="btn pri" data-fixconf="1">Отключить сторонний zapret</button>
    <span class="hint">Службы переводятся в ручной запуск (не удаляются), процессы останавливаются.</span></div>`;
}
// defBlock: установка заблокирована Защитником Windows (флаг defender_blocked
// в статусе). Кнопка — подтверждение пользователя: служба добавит папку
// программы в исключения Защитника и повторит установку. Сам антивирус
// не отключается.
function defBlock(act) {
  return `<div class="notice bad"><b>Защитник Windows заблокировал установку.</b><br>
    Файлы winws приняты за вирус или нежелательное ПО (ошибка 225) — это известное ложное срабатывание, из-за него архив не распаковывается. Антивирус отключать не нужно: нажмите кнопку — служба добавит папку программы в исключения Защитника и повторит установку.
    <div class="zm-actions" style="margin-top:8px">${btn(act, 'Разрешить в Защитнике и повторить', 'pri')}</div></div>`;
}
async function fixConflicts() {
  if (!await ZM.confirm('Отключить сторонний zapret?', 'Службы другого zapret / GoodbyeDPI будут остановлены и выключены из автозапуска, их процессы завершены. Вернуть можно в «Службах» Windows.', 'Отключить')) return false;
  const r = await ZM.call('conflicts_fix', {}, { reload: true });
  if (r) { ZM.toast((r.done || []).join('; ') || 'Готово', 'ok'); ZM.pollDash(); return true; }
  return false;
}
// beforeZapret: if a foreign zapret is running, offer to disable it before starting ours.
async function beforeZapret() {
  let list = [];
  try { list = (await ZM.api('conflicts')).items || []; } catch (e) {}
  if (!list.length) return true;
  const ok = await ZM.confirm('Обнаружен другой zapret', `${list.map(c => esc(c.text)).join('<br>')}<br><br>Пока он работает, наш Zapret не сможет обходить блокировки. Отключить его?`, 'Отключить и продолжить');
  if (!ok) return true;
  const r = await ZM.call('conflicts_fix', {}, { reload: false });
  return !!r;
}

// ---------- updates ----------
function selfBanner() {
  const s = ZM.self;
  if (!s) return '';
  if (s.failed) return `<div class="notice warn" style="display:flex;align-items:center;gap:12px;flex-wrap:wrap">
    <span>Обновление до версии <b>${esc(s.failed)}</b> не применилось — служба продолжает работать на ${esc(s.current)}. Можно повторить обновление.</span>
    <button class="btn pri" data-selfupd="1">Повторить обновление</button></div>`;
  if (!s.newer) return '';
  return `<div class="notice info" style="display:flex;align-items:center;gap:12px;flex-wrap:wrap">
    <span>Доступна новая версия Zapret Manager: <b>${esc(s.latest)}</b> (у вас ${esc(s.current)}).</span>
    <button class="btn pri" data-selfupd="1">Обновить</button><a href="${esc(s.url)}" target="_blank" class="hint">что нового</a></div>`;
}
async function updateSelf() {
  if (!await ZM.confirm('Обновить Zapret Manager?', 'Программа скачает новую версию с GitHub, заменит себя и перезапустит службу. Панель переподключится сама; на несколько секунд обход блокировок прервётся.', 'Обновить')) return;
  await ZM.call('self_update', {}, { title: 'Обновление Zapret Manager', reload: false, mode: 'auto' });
  ZM.toast('Служба перезапускается — подождите…');
  const t0 = Date.now();
  await new Promise(r => setTimeout(r, 4000));
  for (;;) {
    try { const r = await fetch('/api/status', { method: 'POST', headers: { 'X-ZM': '1' }, body: '{}' }); if (r.ok) break; } catch (e) {}
    if (Date.now() - t0 > 90000) { ZM.toast('Служба не вернулась за 90 секунд — откройте панель ярлыком', 'err'); return; }
    await new Promise(r => setTimeout(r, 1500));
  }
  location.reload();
}
const UPD_ACTIONS = {
  zapret: ['zapret_action', { action: 'install' }, 'Обновление Zapret'],
  zapret2: ['z2_action', { action: 'install' }, 'Обновление Zapret2'],
  mihomo: ['rt_action', { action: 'install' }, 'Обновление Mihomo'],
  byedpi: ['bt_action', { action: 'install' }, 'Обновление ByeDPI'],
  'tg-go': ['tg_install', { id: 'go' }, 'Обновление TG WS Proxy'],
  'tg-rs': ['tg_install', { id: 'rs' }, 'Обновление TG WS Proxy'],
};
async function updateComponent(id) {
  if (id === 'self') return updateSelf();
  const a = UPD_ACTIONS[id]; if (!a) return;
  await ZM.call(a[0], a[1], { title: a[2], mode: 'auto' });
  ZM.versCache = null;
}
