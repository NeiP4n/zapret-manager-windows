'use strict';

function primeMotionExit(element) {
  if (!element) return;
  const style=getComputedStyle(element);
  element.style.setProperty('--zm-exit-opacity',style.opacity);
  element.style.setProperty('--zm-exit-transform',style.transform);
}


// Zapret Manager for Windows — panel core: API, navigation, jobs, dialogs, small UI helpers.

const APPEARANCE_MUTATIONS = new Set([
  'ui_theme_set', 'ui_appearance_set', 'ui_background_set', 'ui_background_url_set', 'ui_startup_background_set', 'ui_startup_background_url_set', 'style_preset_save', 'style_preset_apply', 'style_preset_delete',
  'skin_upload', 'skin_remove', 'skin_steam_import', 'skin_steam_cdn', 'backup_restore'
]);

const SIMPLE_PAGE_LABELS = {
  simple: 'Главная', dash: 'Главная', zapret: 'Защита сайтов', vpn: 'VPN и маршруты', hosts: 'Фильтрация сайтов',
  appearance: 'Оформление', system: 'Система', zapret2: 'Дополнительная защита', bytetube: 'Доступ к видеосервисам',
  steer: 'Маршруты через VPN', forkozz: 'Маршруты через VPN · альтернативный', mixomo: 'Другой VPN-движок',
  awg: 'Amnezia / WARP', doh: 'Защита DNS-запросов', tgproxy: 'Прокси Telegram',
};

const SIMPLE_PAGE_INTROS = {
  zapret: 'Включайте защиту, если сайт блокирует провайдер. Если он не открылся, попробуйте другой способ обхода.',
  zapret2: 'Дополнительный способ обхода. Включайте его, если обычная защита не помогла.',
  bytetube: 'Дополнительный способ доступа к видеосайтам через локальный прокси.',
  vpn: 'Включите VPN, выберите сервер и укажите, куда направлять остальной трафик. Сайты и программы настраиваются на главной схеме.',
  steer: 'Выберите, какие сайты направлять через VPN-серверы. Маршрут определяет, куда пойдёт их интернет-трафик.',
  forkozz: 'Альтернативный список маршрутов через VPN. Используйте его, если основной список вам не подходит.',
  mixomo: 'Подключение к другому VPN-движку. Не включайте его одновременно с управляемым VPN без необходимости.',
  awg: 'AmneziaWG и WARP — дополнительные способы защищённого подключения к интернету.',
  hosts: 'Включайте готовые наборы, чтобы блокировать выбранные сайты на этом компьютере.',
  doh: 'DNS находит адрес сайта. Защищённый DNS шифрует этот запрос при отправке провайдеру.',
  tgproxy: 'Прокси помогает подключить Telegram через отдельный сетевой маршрут.',
  appearance: 'Настройте цвета, фон и расположение панелей. Изменения сразу видны и сохраняются автоматически.',
  system: 'Настройки программы и компьютера.',
};

// Bound both headers and body consumption. A write is never replayed on timeout:
// the server might already have applied it even if the response was lost.
const API_READS = new Set(['status','job_status','log_tail','jobs_running','proc_log','self_check','vpn_apps','architecture_source','rt_explain','rt_explain_preview','sysinfo','system_status']);
function apiRequestDeadline(ms, parent) {
  if (typeof AbortSignal !== 'undefined' && typeof AbortSignal.timeout === 'function' &&
      (!parent || typeof AbortSignal.any === 'function')) {
    const timeout = AbortSignal.timeout(ms);
    return {signal:parent ? AbortSignal.any([parent,timeout]) : timeout, dispose(){}};
  }
  if (typeof AbortController !== 'function') return {signal:parent,dispose(){}};
  const controller = new AbortController();
  const cancel = () => controller.abort(parent?.reason);
  if (parent?.aborted) cancel();
  else parent?.addEventListener('abort',cancel,{once:true});
  const timer = setTimeout(()=>controller.abort(),ms);
  return {signal:controller.signal,dispose(){clearTimeout(timer);parent?.removeEventListener('abort',cancel);}};
}
const ZM = {
  pages: {}, order: [], cur: null, timer: null, theme: ZMTheme.initial, palette: {}, serverTheme: ZMTheme.server, themeRevision: 0, themePoll: 0, themePollApplied: 0, themeSet: false, appearanceRevision: null, dash: null, uiMode: 'advanced',
  jobDialogTail: Promise.resolve(),
  activeJobCount: 0, polling: false, navigationEpoch: 0, renderEpoch: 0, modeRevision: 0,

  page(id, def) { this.pages[id] = def; this.order.push(id); },

  async api(cmd, args, options = {}) {
    const navigation = this.navigationEpoch, render = this.renderEpoch;
    args = args || {};
    if (APPEARANCE_MUTATIONS.has(cmd)) {
      if (this.appearanceRevision === null) {
        const current = await this.api('status');
        this.appearanceRevision = String(current.appearance_revision ?? '');
      }
      args = { ...args, expectedRevision: String(args.expectedRevision ?? args.expected_revision ?? this.appearanceRevision) };
    }
    const read = API_READS.has(cmd) || /_(status|get|list|snapshot|probe|info)$/.test(cmd);
    const deadline = apiRequestDeadline(read ? 10000 : 60000, options.signal);
    let j, responseOK=false;
    try {
      const r = await fetch('/api/' + cmd, { method: 'POST', signal: deadline.signal, headers: { 'X-ZM': '1', 'Content-Type': 'application/json' }, body: JSON.stringify(args || {}) });
      responseOK=r.ok;
      try { j = await r.json(); }
      catch (e) { if (deadline.signal?.aborted) throw e; j = {error:'Неверный ответ сервера'}; }
      // Ignore even a late response from a transport that did not stop on abort.
      if (deadline.signal?.aborted) throw deadline.signal.reason;
    } catch (e) {
      if (options.signal?.aborted) throw new Error('Запрос отменён');
      if (deadline.signal?.aborted) throw new Error(read ? 'Служба Zapret Manager не отвечает: истекло время ожидания' : 'Истекло время ожидания. Результат операции неизвестен — проверьте состояние перед повтором.');
      throw new Error('Служба Zapret Manager не отвечает');
    } finally { deadline.dispose(); }
    if (j && j.auth) {
      if (navigation === this.navigationEpoch && render === this.renderEpoch) document.getElementById('page').innerHTML = '<div class="zm-card"><h3>Нет доступа</h3><p>Откройте панель ярлыком «Zapret Manager».</p></div>';
      throw new Error(j.error);
    }

    // A successful job_status response carries the task result, not an
    // API-envelope error. Keep its failure/conflict for the job watcher.
    // Other commands, unauthenticated responses, or wrong job IDs are not exempt.
    if (responseOK && cmd==='job_status' && j && !j.auth &&
        j.job===args.job && typeof j.exists==='boolean' &&
        typeof j.running==='boolean' && typeof j.failed==='boolean') return j;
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
    if (this.modePending) return null;
    this.modePending = true;
    try {
      const r = await this.api('ui_mode_set', { mode });
      this.modeRevision++;
      this.uiMode = r.ui_mode;
      if (this.dash) this.dash.ui_mode = r.ui_mode;
      const target = this.uiMode === 'simple' ? 'simple' : 'dash';
      history.replaceState(null, '', '#' + target);
      await this.go(target);
      return r;
    } finally {
      this.modePending = false;
    }
  },

  // Foreground operations only. Background polling uses api(), not call().
  beginActionProgress(label) {
    this.pendingActions ||= new Map();
    const id = Symbol();
    const sync = () => {
      let live = document.getElementById('zm-action-progress');
      const count = this.pendingActions.size;
      if (!live && count) {
        live = document.createElement('div');
        live.id = 'zm-action-progress';
        live.setAttribute('role','status');
        live.setAttribute('aria-atomic','true');
        live.innerHTML = '<span class="spin" aria-hidden="true"></span><span class="zm-action-progress-label"></span>';
        document.body.append(live);
      }
      if (!live) return;
      live.hidden = count===0;
      const text = [...this.pendingActions.values()].at(-1) || '';
      const next = text + (count>1 ? ' · ещё '+(count-1) : '');
      const out = live.querySelector('.zm-action-progress-label');
      if(out.textContent!==next)out.textContent=next;
    };
    this.pendingActions.set(id, label || 'Выполняем операцию…');
    sync();
    return {
      set: text => { if(this.pendingActions.has(id)){this.pendingActions.set(id,text);sync();} },
      end: () => { if(this.pendingActions.delete(id))sync(); }
    };
  },

  // call: API + toast on error; returns null on failure. Starts a job dialog if the API returned one.
  // opts.mode picks how a returned job is presented (see jobDialog): 'auto'
  // (default; closes after success), 'modal' (waits for «Закрыть»), and
  // 'quiet' (no window unless the job fails). opts.busy is a control (a toggle)
  // to hold disabled for the duration of the call.
  async call(cmd, args, opts) {
    opts = opts || {};
    const origin = this.cur, navigation = this.navigationEpoch;
    const started = Date.now();
    const progress = opts.feedback === false ? null : this.beginActionProgress(opts.pending || opts.title);
    const waitingForReply = progress ? setTimeout(()=>{
      progress.end();
      if(this.navigationEpoch===navigation) this.toast('Ответ ещё не получен. Прежде чем повторять действие, проверьте состояние.','info');
    },12000) : null;
    const busyEl = opts.busy || null;
    const wasDisabled = busyEl?.disabled;
    let busyTog = null;
    if (busyEl) {
      busyEl.disabled = true;
      busyTog = busyEl.closest('.tog');
      if (busyTog) busyTog.classList.add('busy');
    }
    try {
      const r = await this.api(cmd, args);
      clearTimeout(waitingForReply);
      if (r && r.job) {
        const mode = opts.mode || 'auto';
        this.activeJobCount++;
        const title=opts.title || 'Выполняется операция';
        let terminal;
        // The confirmation watcher must not depend on a log modal being
        // opened, foregrounded, or closed by the user.
        const samePage=()=>this.navigationEpoch===navigation;
        if (mode==='auto'||mode==='modal') {
          void this.queuedJobDialog(r.job,title,mode,()=>samePage()&&(!terminal||mode==='modal'||
            (!terminal.unconfirmed&&(terminal.failed||terminal.action)))).catch(()=>{});
        }
        try {
          terminal=await this.watchJobStatus(r.job,{onBackground:()=>{
            if(progress){
              progress.end();
              if(samePage()) this.toast('Задача ещё выполняется в фоне. Ход работы виден в журнале.','info');
            }
          }});
        } finally { this.activeJobCount = Math.max(0, this.activeJobCount - 1); }
        progress?.end();
        void this.pollDash();
        if (terminal.unconfirmed) {
          this.toast(terminal.error,'err');
          return null;
        }
        this.processAppearanceJobConflict(r.job,terminal);
        if (mode==='quiet' && (terminal.failed||terminal.action) && !opts.onFailure) {
          void this.queuedJobDialog(r.job,title,'modal',samePage).catch(()=>{});
        }
        if (terminal.failed) {
          if (opts.onFailure) {
            try { if (await opts.onFailure(terminal)) return { job: r.job, recovered: true }; }
            catch (e) { this.toast(e.message || String(e), 'err'); }
          }
          if (!terminal.conflict) this.toast(terminal.error || 'Операция завершилась с ошибкой', 'err');
          return null;
        }
        if (progress && (mode==='quiet' || mode==='silent') && (opts.ok || Date.now()-started>=500)) this.toast(opts.ok || 'Операция завершена','ok');
      }
      else if (progress && !opts.ok && Date.now()-started>=500) this.toast('Операция завершена','ok');
      else if (opts.ok) this.toast(opts.ok, 'ok');
      if (opts.reload !== false && this.cur === origin && this.navigationEpoch === navigation) this.refresh();
      return r;
    } catch (e) { this.toast(e.message, 'err'); return null; }
    finally {
      clearTimeout(waitingForReply);
      progress?.end();
      if (busyEl) { busyEl.disabled = wasDisabled; if (busyTog) busyTog.classList.remove('busy'); }
    }
  },

  // Short, local acknowledgment. No loop, and consumers call it only when
  // a result was confirmed or a visible status actually changed.
  markActionFeedback(node, kind='ok') {
    if(!node || !node.isConnected)return;
    this.feedbackTimers ||= new WeakMap();
    clearTimeout(this.feedbackTimers.get(node));
    node.dataset.feedbackCue = ['ok','warn','bad','off'].includes(kind)?kind:'warn';
    const timer=setTimeout(()=>{
      if(this.feedbackTimers.get(node)!==timer)return;
      delete node.dataset.feedbackCue;
      this.feedbackTimers.delete(node);
    },1050);
    this.feedbackTimers.set(node,timer);
  },

  toast(msg, kind) {
    const now = Date.now();
    const key = `${kind || ''}\n${String(msg)}`;
    this.recentToasts ||= new Map();
    const last = this.recentToasts.get(key) || 0;
    if (now - last < 5000) return;
    this.recentToasts.set(key, now);
    setTimeout(() => { if (this.recentToasts.get(key) === now) this.recentToasts.delete(key); }, 5100);
    const stack = document.getElementById('toasts');
    while (stack.childElementCount >= 3) stack.firstElementChild.remove();
    const t = document.createElement('div');
    t.className = 'toast ' + (kind || '');
    t.setAttribute('role',kind==='err'?'alert':'status');
    const copy = document.createElement('span');
    copy.className = 'zm-toast-copy';
    copy.textContent = msg;
    if(kind==='ok'||kind==='err'){
      const icon=document.createElement('span');
      icon.className='zm-toast-symbol';
      icon.setAttribute('aria-hidden','true');
      icon.innerHTML=kind==='ok'
        ? '<svg viewBox="0 0 16 16" focusable="false"><path d="M3.3 8.15l2.95 2.95 6.3-6.25"/></svg>'
        : '<svg viewBox="0 0 16 16" focusable="false"><path d="M8 4.1v4.85"/><circle cx="8" cy="11.25" r=".78"/></svg>';
      t.append(icon);
    }
    t.append(copy);
    stack.appendChild(t);
    setTimeout(() => {
      if (matchMedia('(prefers-reduced-motion: reduce)').matches) { t.remove(); return; }
      primeMotionExit(t); t.classList.add('zm-toast-out');
      setTimeout(() => t.remove(), 220);
    }, kind === 'err' ? 9000 : 3500);
  },

  modal(html) {
    const m = document.getElementById('modal');
    clearTimeout(this.modalCloseTimer); m.classList.remove('zm-modal-closing'); m.style.removeProperty('--zm-exit-opacity'); m.style.removeProperty('--zm-exit-transform');
    if (typeof ZMSelect !== 'undefined') ZMSelect.close();
    if (m.hidden) this.modalReturnFocus = document.activeElement;
    // Cancel a pending confirmation/prompt if a new dialog replaces it.
    if (this.modalCancel) { const cancel=this.modalCancel; this.modalCancel=null; cancel(); }
    m.innerHTML = '<div class="zm-dialog" role="dialog" aria-modal="true" tabindex="-1">' + html + '</div>';
    m.hidden = false; m.inert=false;
    const d=m.firstChild, heading=d.querySelector('h2,h3');
    if(heading){if(!heading.id)heading.id='zm-modal-title';d.setAttribute('aria-labelledby',heading.id);}
    else d.setAttribute('aria-label','Диалог');
    m.onclick=e=>{if(e.target===m){const cancel=d.querySelector('[data-x="no"]:not(:disabled)');if(cancel)cancel.click();else if(!d.querySelector('[data-x="no"],[data-x="close"]'))this.closeModal();}};
    const shell=document.querySelector('.zm-shell');
    if(shell)shell.inert=true;
    // Enhance selects before focus is assigned.
    if(typeof ZMSelect!=='undefined') ZMSelect.scan(d);
    const safe=d.querySelector('[data-x="no"]:not(:disabled)');
    (safe||dialogTabStops(d)[0]||d).focus({preventScroll:true});
    return d;
  },
  closeModal() {
    if (typeof ZMSelect !== 'undefined') ZMSelect.close();
    const m=document.getElementById('modal');
    if (m.hidden || m.classList.contains('zm-modal-closing')) return;
    m.inert=true; const shell=document.querySelector('.zm-shell');if(shell)shell.inert=false;
    m.onclick=null;
    const cancel=this.modalCancel;this.modalCancel=null;if(cancel)cancel();
    const target=this.modalReturnFocus;this.modalReturnFocus=null;
    if(target?.isConnected)target.focus({preventScroll:true});
    const finish=()=>{ if(!m.classList.contains('zm-modal-closing'))return;
      m.hidden=true;m.innerHTML='';m.classList.remove('zm-modal-closing'); };
    if (matchMedia('(prefers-reduced-motion: reduce)').matches) {
      m.classList.add('zm-modal-closing'); finish(); return;
    }
    primeMotionExit(m); primeMotionExit(m.firstElementChild);
    m.classList.add('zm-modal-closing');
    clearTimeout(this.modalCloseTimer);
    this.modalCloseTimer=setTimeout(finish,200);
  },

  confirm(title, text, okLabel, danger) {
    return new Promise(res => {
      const d = this.modal(`<h3>${esc(title)}</h3><p class="muted">${text || ''}</p>
        <div class="zm-actions"><button class="btn" data-x="no">Отмена</button><button class="btn ${danger ? 'dng' : 'pri'}" data-x="yes">${esc(okLabel || 'Продолжить')}</button></div>`);
      this.modalCancel=()=>res(false);
      d.addEventListener('click', e => { const x = e.target.dataset.x; if (x) { this.modalCancel=null; this.closeModal(); res(x === 'yes'); } });
    });
  },

  prompt(title, text, value, multiline) {
    return new Promise(res => {
      const d = this.modal(`<h3>${esc(title)}</h3><p class="muted" id="pv-desc">${text || ''}</p>
        ${multiline ? `<textarea class="mono" id="pv" aria-labelledby="zm-modal-title" aria-describedby="pv-desc">${esc(value || '')}</textarea>` : `<input type="text" id="pv" aria-labelledby="zm-modal-title" aria-describedby="pv-desc" style="width:100%" value="${esc(value || '')}">`}
        <div class="zm-actions"><button class="btn" data-x="no">Отмена</button><button class="btn pri" data-x="yes">OK</button></div>`);
      const inp = d.querySelector('#pv'); inp.focus();
      if(!multiline)inp.addEventListener('keydown',e=>{if(e.key==='Enter'&&!e.isComposing){e.preventDefault();d.querySelector('[data-x=yes]').click();}});
      this.modalCancel=()=>res(null);
      d.addEventListener('click', e => { const x = e.target.dataset.x; if (x) { const v = inp.value; this.modalCancel=null; this.closeModal(); res(x === 'yes' ? v : null); } });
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
    // Never replace an unrelated form or a local appearance draft on conflict.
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

  async watchJobStatus(job, opts = {}) {
    const interval = opts.intervalMs ?? 750;
    const unreachable = opts.unreachableMs ?? 18000;
    const total = opts.totalMs ?? 31*60*1000;
    const background = opts.backgroundMs ?? 12000;
    const start = Date.now();
    let seen = start, backgrounded = false, started = null;
    const unknown = error => ({ unconfirmed:true, error });
    for (;;) {
      if (opts.signal?.aborted) return unknown('Ожидание остановлено. Результат операции неизвестен.');
      const now = Date.now();
      if (now-start >= total || now-seen >= unreachable)
        return unknown('Статус задачи недоступен. Результат операции неизвестен — проверьте состояние или журнал. Запрос не повторялся.');
      if (!backgrounded && now-start >= background) {
        backgrounded = true;
        opts.onBackground?.();
      }
      const deadline = apiRequestDeadline(Math.max(1,Math.min(5000,unreachable-(now-seen),total-(now-start))),opts.signal);
      let st = null;
      try { st = await this.api('job_status', {job}, {signal:deadline.signal}); }
      catch (_) { /* Retry only the status read, never the action. */ }
      finally { deadline.dispose(); }
      if (st?.exists===false) return unknown('Задача больше недоступна. Результат операции неизвестен — проверьте журнал.');
      if (st && typeof st.running === 'boolean') {
        if (st.started) {
          if (started!==null && st.started!==started)
            return unknown('Началась другая задача. Результат предыдущей операции неизвестен — проверьте журнал.');
          started=st.started;
        }
        seen = Date.now();
        opts.onStatus?.(st);
        if (!st.running) return st;
      }
      if (!backgrounded && Date.now()-start >= background) {
        backgrounded = true;
        opts.onBackground?.();
      }
      await new Promise(resolve=>setTimeout(resolve, interval));
    }
  },

  jobDialog(job, title, mode) {
    return new Promise(res => {
      const d = this.modal(`<h3><span class="spin" id="jspin"></span> <span id="jtitle">${esc(title)}</span></h3><pre class="log" id="jlog"></pre>
        <div class="zm-actions"><button class="btn pri" data-x="defallow" style="display:none">Разрешить в Защитнике и повторить</button><button class="btn dng" data-x="cancel">Прервать</button><button class="btn pri" data-x="close">Скрыть</button></div>`);
      const log = d.querySelector('#jlog');
      const spinEl = d.querySelector('#jspin');
      const titleEl = d.querySelector('#jtitle');
      const defBtn = d.querySelector('[data-x=defallow]');
      const cancelBtn = d.querySelector('[data-x=cancel]');
      const closeBtn = d.querySelector('[data-x=close]');
      let cur = job, from = 0, done = false, action = '', terminal = null;
      let settled = false, pollTimer = null, autoCloseTimer = null, lastLogContact=Date.now(), warned=false;
      const finish = value => {
        if (settled) return;
        settled = true;
        if (pollTimer !== null) clearTimeout(pollTimer);
        if (autoCloseTimer !== null) clearTimeout(autoCloseTimer);
        if (this.modalCancel === cancelDialog) this.modalCancel = null;
        res(value);
      };
      const cancelDialog = () => finish(done ? terminal : null);
      this.modalCancel = cancelDialog;
      const follow = (jobName, jobTitle) => {
        if (settled) return;
        cur = jobName; from = 0; done = false; action = ''; terminal = null;
        if (jobTitle) titleEl.textContent = jobTitle;
        spinEl.style.display = '';
        defBtn.style.display = 'none';
        cancelBtn.disabled = false;
        closeBtn.textContent='Скрыть';
        lastLogContact=Date.now();
        warned=false;
        tick();
      };
      d.addEventListener('click', async e => {
        const x = e.target.dataset.x;
        if (x === 'cancel' && !done && !cancelBtn.disabled) {
          const requestedJob = cur;
          cancelBtn.disabled = true;
          try {
            await this.api('jobs_cancel', { job: requestedJob });
            if (!settled && !done && cur === requestedJob) {
              log.insertAdjacentHTML('beforeend', 'Отмена запрошена.\n');
              log.scrollTop = log.scrollHeight;
            }
          } catch (err) {
            if (!settled && !done && cur === requestedJob) {
              log.insertAdjacentHTML('beforeend', '<span class="e">Не удалось прервать задачу: '+esc(err.message)+'</span>\n');
              log.scrollTop = log.scrollHeight;
              cancelBtn.disabled = false;
            }
          }
        }
        if (x === 'close') { this.modalCancel=null; this.closeModal(); finish(done?terminal:null); }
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
        if (settled) return;
        let r;
        const requestJob=cur;
        try { r = await this.api('log_tail', { job: requestJob, from }); }
        catch (_) {
          if(!warned && !settled && cur===requestJob){
            warned=true; log.insertAdjacentHTML('beforeend','<span class="e">Связь с журналом прервалась. Проверяем состояние…</span>\n');
          }
        }
        if (settled || cur!==requestJob) return;
        if (!r && Date.now()-lastLogContact>=18000){
          done=true; terminal={unconfirmed:true,error:'Статус журнала недоступен. Результат операции неизвестен.'};
          spinEl.style.display='none'; cancelBtn.disabled=true; closeBtn.textContent='Закрыть';
          log.insertAdjacentHTML('beforeend','<span class="e">'+esc(terminal.error)+'</span>');
          return;
        }
        if (r) {
          warned=false; lastLogContact=Date.now();
          for (const l of r.lines || []) log.insertAdjacentHTML('beforeend', fmtLog(l) + '\n');
          from += (r.lines || []).length;
          log.scrollTop = log.scrollHeight;
          if (r.state && r.state.exists === false) {
            terminal = { ...r.state, failed: true, error: 'Задача больше недоступна. Проверьте журнал операций.' };
            done = true;
            spinEl.style.display = 'none';
            cancelBtn.disabled = true;
            closeBtn.textContent = 'Закрыть'; closeBtn.focus();
            log.insertAdjacentHTML('beforeend', `<span class="e">${esc(terminal.error)}</span>`);
            return;
          }
          if (r.state && !r.state.running) {
            terminal = r.state;
            this.processAppearanceJobConflict(cur, terminal);
            done = true;
            action = r.state.action || '';
            spinEl.style.display = 'none';
            cancelBtn.disabled = true;
            closeBtn.textContent = 'Закрыть'; closeBtn.focus();
            if (action.startsWith('defender:')) defBtn.style.display = '';
            log.insertAdjacentHTML('beforeend', r.state.interrupted ? `<span class="e">Прервано перезапуском службы</span>` : r.state.failed ? `<span class="e">Операция завершилась с ошибкой</span>` : `<span class="k">Готово</span>`);
            log.scrollTop = log.scrollHeight;
            if (mode === 'auto' && !r.state.failed && !action) {
              // Success needs no ceremony: a short beat so «Готово» registers,
              // then the window goes away by itself.
              autoCloseTimer = setTimeout(() => {
                const m = document.getElementById('modal');
                if (m && m.contains(d)) { this.modalCancel=null; this.closeModal(); finish(terminal); }
              }, 900);
            }
            return;
          }
        }
        pollTimer = setTimeout(tick, 600);
      };
      tick();
    });
  },

  queuedJobDialog(job, title, mode, canShow = () => true) {
    const show = () => canShow() ? this.jobDialog(job, title, mode) : null;
    const pending = this.jobDialogTail.then(show, show);
    this.jobDialogTail = pending.catch(() => {});
    return pending;
  },

  nav() {
    const systemLink=document.getElementById('systemLink');
    if(systemLink){systemLink.classList.toggle('on',this.cur==='system');if(this.cur==='system')systemLink.setAttribute('aria-current','page');else systemLink.removeAttribute('aria-current');}
    const archLink=document.getElementById('architectureLink');
    if(archLink){archLink.classList.toggle('on',this.cur==='architecture');if(this.cur==='architecture')archLink.setAttribute('aria-current','page');else archLink.removeAttribute('aria-current');}
    const resourcesLink=document.getElementById('resourcesLink');
    if(resourcesLink){resourcesLink.classList.toggle('on',this.cur==='resources');if(this.cur==='resources')resourcesLink.setAttribute('aria-current','page');else resourcesLink.removeAttribute('aria-current');}
    if (this.uiMode === 'simple') {
      const primary = [['Главная', 'simple'], ['Защита сайтов', 'zapret'], ['VPN и маршруты', 'vpn'], ['Сеть', 'hosts'], ['Пинг приложений', 'monitor']];
      const primaryIDs = new Set(primary.map(([, id]) => id).concat('system', 'dash', 'appearance', 'architecture', 'notifications'));
      const nav = document.getElementById('nav');
      const focused = nav.contains(document.activeElement) ? document.activeElement.getAttribute('href') : null;
      const linkHTML = ([label, id]) => {
        const p = this.pages[id], st = p.dot ? p.dot(this.dash) : '';
        return `<a href="#${id}" class="${this.cur === id ? 'on' : ''}" ${this.cur===id?'aria-current="page"':''}>${esc(label)}${st ? `<span class="dot ${st}" title="${st==='ok'?'Процесс или контроллер работает':st==='warn'?'Требует проверки':'Компонент не запущен'}" aria-label="${st==='ok'?'Работает':st==='warn'?'Требует проверки':'Не запущен'}"></span>` : ''}</a>`;
      };
      const mainLinks = primary.filter(([, id]) => this.pages[id]).map(linkHTML).join('');
      const extra = this.order.filter(id => !primaryIDs.has(id) && this.pages[id]).map(id => [SIMPLE_PAGE_LABELS[id] || this.pages[id].title, id]);
      const previous = nav.querySelector('.zm-nav-more');
      const wasFocused = previous?.querySelector('summary') === document.activeElement;
      const expand = previous?.open || (nav.dataset.page !== this.cur && extra.some(([, id]) => id === this.cur));
      const currentSidebar = document.documentElement.getAttribute('data-sidebar') || (this.dash && this.dash.theme_palette && this.dash.theme_palette.sidebar_position) || this.palette.sidebar_position;
      const horizontal = ['top','bottom'].includes(currentSidebar);
      const extraHTML = !extra.length ? '' : horizontal ? extra.map(linkHTML).join('') : `<details class="zm-nav-more"><summary>Дополнительно</summary>${extra.map(linkHTML).join('')}</details>`;
      const markup = mainLinks + extraHTML;
      if (this.navMarkup !== markup) {
        this.navMarkup = markup;
        nav.dataset.page = this.cur;
        nav.innerHTML = markup;
        const more = nav.querySelector('.zm-nav-more');
        if (more && expand) more.open = true;
        if (wasFocused) more?.querySelector('summary')?.focus({preventScroll:true});
      }
      if (focused) { const link = Array.from(nav.querySelectorAll('a')).find(a => a.getAttribute('href') === focused); if (link) link.focus({ preventScroll: true }); }
      const appearanceLink = document.getElementById('appearanceLink');
      if (appearanceLink) { appearanceLink.classList.toggle('on', this.cur === 'appearance'); if(this.cur==='appearance')appearanceLink.setAttribute('aria-current','page');else appearanceLink.removeAttribute('aria-current'); }
      return;
    }
    const groups = [
      ['', ['dash']], ['Обход блокировок', ['zapret', 'zapret2', 'bytetube']],
      ['VPN и маршрутизация', ['vpn', 'steer', 'forkozz', 'mixomo', 'awg']],
      ['Сеть', ['hosts', 'doh', 'tgproxy', 'monitor']],
    ];
    let h = '';
    for (const [g, ids] of groups) {
      if (g) h += `<div class="grp">${g}</div>`;
      for (const id of ids) {
        const p = this.pages[id];
        if (!p) continue;
        const st = p.dot ? p.dot(this.dash) : '';
        h += `<a href="#${id}" class="${this.cur === id ? 'on' : ''}" ${this.cur===id?'aria-current="page"':''}>${esc(p.title)}${st ? `<span class="dot ${st}" title="${st==='ok'?'Процесс или контроллер работает':st==='warn'?'Требует проверки':'Компонент не запущен'}" aria-label="${st==='ok'?'Работает':st==='warn'?'Требует проверки':'Не запущен'}"></span>` : ''}</a>`;
      }
    }
    const nav = document.getElementById('nav');
    const focused = nav.contains(document.activeElement) ? document.activeElement.getAttribute('href') : null;
    if (this.navMarkup !== h) {
      this.navMarkup = h;
      if (nav.innerHTML !== h) nav.innerHTML = h;
      delete nav.dataset.page;
    }
    if (focused) {
      const link = Array.from(nav.querySelectorAll('a')).find(a => a.getAttribute('href') === focused);
      if (link) link.focus({ preventScroll: true });
    }
    const appearanceLink = document.getElementById('appearanceLink');
    if (appearanceLink) { appearanceLink.classList.toggle('on', this.cur === 'appearance'); if(this.cur==='appearance')appearanceLink.setAttribute('aria-current','page');else appearanceLink.removeAttribute('aria-current'); }
  },

  async go(id) {
    if (this.uiMode === 'simple' && id === 'dash') id = 'simple';
    else if (this.uiMode !== 'simple' && id === 'simple') id = 'dash';
    if (!Object.hasOwn(this.pages,id)) id = 'dash';
    if (this.cur !== id && window.scrollY) window.scrollTo(0, 0);
    const navigation = ++this.navigationEpoch;
    if (this.cur && this.pages[this.cur]?.unmounted) this.pages[this.cur].unmounted();
    this.cur = id;
    const guideButton=document.getElementById('guide-open'); if(guideButton)guideButton.hidden=id==='architecture'||id==='resources';
    const side = document.getElementById('side');
    const burger = document.getElementById('burger');
    if (side.classList.contains('open') && side.contains(document.activeElement)) burger.focus();
    side.classList.remove('open');
    burger.setAttribute('aria-expanded', 'false');
    document.getElementById('title').textContent = this.uiMode === 'simple' ? (SIMPLE_PAGE_LABELS[id] || this.pages[id].title) : this.pages[id].title;
    this.nav();
    const el = document.getElementById('page');
    el.classList.remove('zm-page-enter');
    el.innerHTML = '<div class="empty zm-page-loading" role="status" aria-label="Загрузка страницы"><span class="spin" aria-hidden="true"></span></div>';
    el.dataset.page = id;
    const rendered = await this.render();
    if (rendered && this.cur === id && this.navigationEpoch === navigation) {
      el.classList.add('zm-page-enter');
      setTimeout(() => { if (this.navigationEpoch === navigation) el.classList.remove('zm-page-enter'); }, 260);
    }
  },

  async render() {
    const id = this.cur, el = document.getElementById('page');
    const navigation = this.navigationEpoch, render = ++this.renderEpoch;
    const current = () => this.cur === id && this.navigationEpoch === navigation && this.renderEpoch === render;
    document.body.classList.toggle('zm-simple-mode', this.uiMode === 'simple');
    try {
      const html = await this.pages[id].render(el);
      if (!current()) return false;
      if (typeof html === 'string') {
        const intro = this.uiMode === 'simple' && SIMPLE_PAGE_INTROS[id] ? `<aside class="zm-simple-page-intro">${esc(SIMPLE_PAGE_INTROS[id])}</aside>` : '';
        // A refresh must not eat text the user is typing: keep the focused
        // editor's value, selection and focus across the innerHTML swap.
        const ae = document.activeElement;
        const editor = ae && el.contains(ae) && /^(INPUT|TEXTAREA|SELECT)$/.test(ae.tagName) && ae.type !== 'checkbox' && ae.type !== 'radio' && ae.type !== 'file'
          ? { id: ae.id, name: ae.name, value: ae.value, start: ae.selectionStart, end: ae.selectionEnd } : null;
        el.innerHTML = intro + html;
        if (editor && (editor.id || editor.name)) {
          const next = editor.id ? el.querySelector('#' + CSS.escape(editor.id))
            : el.querySelector(`[name="${CSS.escape(editor.name)}"]`);
          if (next) {
            next.value = editor.value;
            next.focus({ preventScroll: true });
            try { next.setSelectionRange(editor.start, editor.end); } catch (e) { /* select */ }
          }
        }
      }
      if (this.pages[id].mounted) this.pages[id].mounted(el);
      if (el.querySelector('[data-auto-groups]')) rtActs.groups();
      return true;
    } catch (e) {
      if (!current()) return false;
      const msg = e && e.message ? e.message : String(e || 'Неизвестная ошибка');
      // One failed operation must not replace a working page with an error
      // card. Report it as a toast and keep the rendered page and its tabs.
      this.toast(msg, 'err');
      const hadPage = el.dataset.page === id && el.children.length > 0 && !el.querySelector('.empty') && !el.querySelector('[data-render-error]');
      if (hadPage) return false;
      el.innerHTML = `<div class="zm-card" data-render-error><h3>Не удалось открыть страницу</h3><p>${esc(msg)}</p>
        <div class="zm-actions"><button class="btn pri" data-render-retry>Повторить</button></div></div>`;
      const retry = el.querySelector('[data-render-retry]');
      if (retry) retry.addEventListener('click', () => { this.refresh(); });
      return true;
    }
  },

  // refresh re-renders the current page keeping scroll position and editor contents untouched.
  async refresh() {
    const p = this.pages[this.cur];
    if (p && p.noAutoRefresh) { if (p.update) await p.update(); return; }
    const y = window.scrollY, navigation = this.navigationEpoch;
    const rendered = await this.render();
    if (rendered && navigation === this.navigationEpoch) window.scrollTo(0, y);
  },

  // Keep the selected section in view when a tab replaces a tall panel.
  // Restoring the old document offset can land above the tabs or below the new content.
  async selectSectionTab(button, update) {
    const bar = button.closest('.tabs');
    if (!bar) { update(); await this.refresh(); return; }
    const bars = Array.from(document.querySelectorAll('#page .tabs'));
    const index = bars.indexOf(bar), tab = button.dataset.tab;
    const navigation = this.navigationEpoch, page = this.cur;
    const tabs=Array.from(bar.querySelectorAll('[data-tab]'));
    const dir=tabs.indexOf(button)>=tabs.findIndex(b=>b.classList.contains('on'))?1:-1;
    tabs.forEach(b=>{b.classList.toggle('on',b===button);b.setAttribute('aria-pressed',String(b===button));});
    if(window.ZMPlaceTabIndicators)ZMPlaceTabIndicators();
    update();
    const rendered = await this.render();
    if (!rendered || navigation !== this.navigationEpoch || page !== this.cur) return;
    const next = document.querySelectorAll('#page .tabs')[index];
    const selected = Array.from(next?.querySelectorAll('[data-tab]') || []).find(b => b.dataset.tab === tab);
    if (!next || !selected) return;
    const pageEl=document.getElementById('page');
    pageEl.style.setProperty('--zm-tab-dir',String(dir));
    pageEl.classList.remove('zm-tab-enter');void pageEl.offsetWidth;
    pageEl.classList.add('zm-tab-enter');
    setTimeout(()=>pageEl.classList.remove('zm-tab-enter'),320);
    if(window.ZMPlaceTabIndicators)ZMPlaceTabIndicators();
    this.revealSectionTab(selected);
  },

  revealSectionTab(selected, back=false) {
    const bar=selected.closest('.tabs');if(!bar)return;
    // A native scroll also works when the panel is inside a scroll container.
    // An immediate jump cannot be cancelled by a subsequent render or focus change.
    if(back)bar.scrollIntoView({block:'start',behavior:'instant'});
    else {
      const top=window.scrollY+bar.getBoundingClientRect().top;
      window.scrollTo({top:Math.max(window.scrollY,top-16),behavior:'instant'});
    }
    selected.focus({preventScroll:true});
    bar.classList.remove('zm-section-highlight');
    void bar.offsetWidth;
    bar.classList.add('zm-section-highlight');
  },

  async pollDash() {
    if (this.polling) return;
    if (document.hidden && this.activeJobCount === 0 && !(this.dash && this.dash.jobs && this.dash.jobs.length)) return;
    this.polling = true;
    const revision = this.themeRevision;
    const modeRevision = this.modeRevision;
    const themePoll = ++this.themePoll;
    try {
      this.dash = await this.api('status');
      if (modeRevision !== this.modeRevision) this.dash.ui_mode = this.uiMode;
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
          this.adoptAppearance({ revision: this.dash.appearance_revision, theme: this.dash.theme, palette: this.dash.theme_palette || {}, media_version: this.dash.media_version });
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
    const mediaChanged = snapshot.media_version !== undefined && this.mediaVersion !== snapshot.media_version;
    if (mediaChanged) this.mediaVersion = snapshot.media_version;
    // Keep an authoritative snapshot independent of the local preview.
    this.appearanceSnapshot = { revision: v, theme: snapshot.theme, palette: snapshot.palette || {} };
    if (ZMTheme.valid(snapshot.theme)) {
      this.serverTheme = snapshot.theme;
      if (!this.themeSet && !this.appearanceDraftDirty && this.theme !== snapshot.theme) {
        this.applyTheme(snapshot.theme);
        this.themeCommitted();
      }
    }
    if (!this.themeSet && !this.appearanceDraftDirty && snapshot.palette && (mediaChanged || JSON.stringify(this.palette) !== JSON.stringify(snapshot.palette))) {
      this.palette = snapshot.palette;
      this.applyPalette(this.palette);
    }
    const page = this.pages[this.cur];
    if (!this.themeSet && !this.appearanceDraftDirty && page?.appearanceSnapshotChanged) page.appearanceSnapshotChanged(this.appearanceSnapshot);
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
    if (typeof ZMAppIcon !== 'undefined') ZMAppIcon.setPalette(this.palette, this.theme);
    ZMTheme.paint(this.theme);
    ZMTheme.save(this.theme);
    this.syncThemeControls();
    const p = this.pages[this.cur];
    if (p && p.themeChanged) p.themeChanged();
  },

  applyPalette(palette) {
    palette = palette && typeof palette === 'object' ? palette : {};
    ZMTheme.applyCompact?.(palette);
    if (typeof ZMAppIcon !== 'undefined') ZMAppIcon.setPalette(palette, this.theme);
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
    const accent = /^#[0-9a-f]{6}$/i.test(palette.accent || '') ? palette.accent :
      (typeof getComputedStyle === 'function' ? getComputedStyle(root).getPropertyValue('--accent').trim() : '');
    if (/^#[0-9a-f]{6}$/i.test(accent)) {
      const rgb = [1,3,5].map(i => parseInt(accent.slice(i,i+2),16)/255)
        .map(v => v <= .04045 ? v/12.92 : ((v+.055)/1.055)**2.4);
      const luminance = .2126*rgb[0] + .7152*rgb[1] + .0722*rgb[2];
      root.style.setProperty('--on-accent', (luminance+.05)/.05 >= 1.05/(luminance+.05) ? '#000000' : '#ffffff');
    } else root.style.removeProperty('--on-accent');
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
    const mediaVersion = this.mediaVersion ?? this.appearanceRevision ?? '0';
    const mediaToken = `${palette.media || ''}:${mediaVersion}`;
    if (mediaLayer && mediaLayer.dataset.media !== mediaToken) {
      mediaLayer.dataset.media = mediaToken;
      if (!palette.media) mediaLayer.innerHTML = '';
      else if (['mp4','webm'].includes(palette.media)) mediaLayer.innerHTML = `<video autoplay muted loop playsinline src="/appearance-background?v=${encodeURIComponent(mediaVersion)}"></video>`;
      else mediaLayer.innerHTML = `<img alt="" src="/appearance-background?v=${encodeURIComponent(mediaVersion)}">`;
    }
    if (mediaLayer) {
      mediaLayer.hidden = !palette.media || palette.backdrop !== 'media';
      this.syncBackgroundPlayback();
    }
    const p = this.pages[this.cur];
    if (p && p.appearanceChanged) p.appearanceChanged();
  },

  syncBackgroundPlayback() {
    const layer = document.getElementById('zm-bg-media');
    const video = layer?.querySelector('video');
    if (!video) return;
    if (layer.hidden || document.hidden) video.pause();
    else if (video.paused) video.play().catch(()=>{});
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

  bindAuthorCreditHeart() {
    const button=document.getElementById('author-credit-heart');
    if(!button||button.dataset.bound)return;
    button.dataset.bound='true';
    const key='zm.authorCreditLiked';
    try{button.setAttribute('aria-pressed',String(localStorage.getItem(key)==='true'));}catch{}
    button.addEventListener('click',()=>{
      const liked=button.getAttribute('aria-pressed')!=='true';
      button.setAttribute('aria-pressed',String(liked));
      try{if(liked)localStorage.setItem(key,'true');else localStorage.removeItem(key);}catch{}
      if(liked)this.toast('Спасибо!','ok');
    });
  },

  start() {
    this.bindAuthorCreditHeart();
    if (typeof ZMSelect !== 'undefined') ZMSelect.start();
    const side = document.getElementById('side');
    const burger = document.getElementById('burger');
    this.syncThemeControls();
    document.addEventListener('click', e => {
      if (side.classList.contains('open') && !side.contains(e.target) && !burger.contains(e.target)) {
        side.classList.remove('open');
        burger.setAttribute('aria-expanded','false');
      }
    });
    burger.onclick = () => {
      const open = side.classList.toggle('open');
      burger.setAttribute('aria-expanded', String(open));
      if (open) (side.querySelector('#nav a.on') || side.querySelector('#nav a')).focus();
    };
    document.addEventListener('keydown', e => {
      const modal=document.getElementById('modal');
      if(!modal.hidden && !modal.classList.contains('zm-modal-closing')){
        const d=modal.firstChild;
        if(e.key==='Escape'){
          const cancel=d.querySelector('[data-x="no"]:not(:disabled),[data-x="close"]:not(:disabled)');
          if(cancel && cancel.getClientRects().length){e.preventDefault();cancel.click();}
          else if(!d.querySelector('[data-x="no"],[data-x="close"]')){e.preventDefault();this.closeModal();}
          return;
        }
        if(e.key==='Tab'){
          const stops=dialogTabStops(d), first=stops[0],last=stops[stops.length-1];
          if(!first){e.preventDefault();d.focus();}
          else if(e.shiftKey && (document.activeElement===first||!stops.includes(document.activeElement))){e.preventDefault();last.focus();}
          else if(!e.shiftKey && (document.activeElement===last||!stops.includes(document.activeElement))){e.preventDefault();first.focus();}
          return;
        }
      }
      if(document.getElementById('page-guide')?.open)return;
      if (e.key === 'Escape' && side.classList.contains('open') && document.getElementById('modal').hidden) {
        side.classList.remove('open');
        burger.setAttribute('aria-expanded', 'false');
        burger.focus();
      }
    });
    document.addEventListener('visibilitychange', () => {
      this.syncBackgroundPlayback();
      if (!document.hidden) {
        this.pollDash();
        const page = this.pages[this.cur];
        if (page && page.update) page.update();
      }
    });
    document.addEventListener('click', e => {
      const cancel=e.target.closest('[data-x="no"]');
      if(cancel && cancel.isConnected && document.getElementById('modal').contains(cancel)){this.closeModal();return;}
      const move = e.target.closest('[data-category-move]');
      if (move) { e.preventDefault(); moveRouteCategory(move); return; }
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
    document.addEventListener('keydown', e => {
      const tab=e.target.closest('.tabs button[data-tab]');
      if(!tab || !['ArrowLeft','ArrowRight','Home','End'].includes(e.key))return;
      const tabs=Array.from(tab.closest('.tabs').querySelectorAll('button[data-tab]:not(:disabled)'));
      const i=tabs.indexOf(tab);if(i<0||!tabs.length)return;
      e.preventDefault();
      const next=e.key==='Home'?0:e.key==='End'?tabs.length-1:
        (i+(e.key==='ArrowRight'?1:-1)+tabs.length)%tabs.length;
      tabs[next].focus({preventScroll:true});tabs[next].click();
    });
    document.addEventListener('input', e => {
      if (e.target.matches('[data-live="vpn-node-search"]')) {
        const p=this.pages[this.cur];
        if(this.cur==='vpn'&&p?.act?.vpnNodeSearch)p.act.vpnNodeSearch.call(p,e.target);
        return;
      }
      if (!e.target.matches('[data-live="appearance"]')) return;
      const p = this.pages[this.cur]; if (p && p.act && p.act.preview) p.act.preview.call(p, e.target, e);
    });
    window.addEventListener('hashchange', () => this.go(location.hash.slice(1)));
    ZMStartup.start(this);
    this.pollDash();
    this.timer = setInterval(() => this.pollDash(), 5000);
  },
};

// These are configured paths and component readiness, not packet probes.
const ROUTE_CATEGORY_ORDER_KEY = 'zm.route-category-order.v1';
let routeCategoryOrder = {};
try {
  const saved = JSON.parse(localStorage.getItem(ROUTE_CATEGORY_ORDER_KEY) || '{}');
  if (saved && typeof saved === 'object') for (const key of ['zapret','vpn','direct','presets']) {
    if (Array.isArray(saved[key])) routeCategoryOrder[key] = [...new Set(saved[key].filter(id => typeof id === 'string'))];
  }
} catch (_) { /* storage unavailable: preserve order in memory */ }
function orderedRouteCategories(scope, items, key = item => item.id) {
  const rank = new Map((routeCategoryOrder[scope] || []).map((id,i)=>[id,i]));
  return items.slice().sort((a,b)=>(rank.get(key(a)) ?? Infinity)-(rank.get(key(b)) ?? Infinity));
}
function routeCategoryHeader(title, count, scope, id, index, length) {
  const control = (dir,label,icon,disabled) => `<button type="button" class="zm-category-move" data-category-move="${dir}" aria-label="${esc(label+' '+title)}" title="${esc(label)}" ${disabled?'disabled':''}>${ZMRoutePresets.icon(icon)}</button>`;
  const remove=['vpn','direct','zapret'].includes(scope)?`<button type="button" class="zm-category-move route-group-delete" data-act="routeGroupDelete" data-bucket="${esc(scope)}" data-group="${esc(id)}" title="Удалить группу и её правила" aria-label="${esc('Удалить группу '+title)}">${ZMRoutePresets.icon('close')}</button>`:'';
  return `<summary class="zm-category-header"><span class="zm-category-title">${esc(title)}</span><span class="zm-category-count">${esc(count)}</span><span class="zm-category-order-controls">${control(-1,'Переместить выше','routeUp',index===0)}${control(1,'Переместить ниже','routeDown',index===length-1)}${remove}</span></summary>`;
}
function moveRouteCategory(button) {
  const details = button.closest('[data-category-order-id]');
  if (!details || button.disabled) return;
  const scope = details.dataset.categoryOrderScope, parent = details.parentElement;
  const items = Array.from(parent.children).filter(el=>el.dataset.categoryOrderScope===scope);
  const from = items.indexOf(details), to = from+Number(button.dataset.categoryMove);
  if (from<0 || to<0 || to>=items.length || Math.abs(to-from)!==1) return;
  const other=items[to], id=details.dataset.categoryOrderId, otherID=other.dataset.categoryOrderId;
  // Merge visible order with remembered but currently absent categories.
  const visible=items.map(el=>el.dataset.categoryOrderId);
  const known=[...new Set([...(routeCategoryOrder[scope]||[]),...visible])];
  const visibleSet=new Set(visible);
  let next=0;
  const order=known.map(x=>visibleSet.has(x)?visible[next++]:x);
  const i=order.indexOf(id),j=order.indexOf(otherID);
  [order[i],order[j]]=[order[j],order[i]];
  routeCategoryOrder[scope]=order;
  try { localStorage.setItem(ROUTE_CATEGORY_ORDER_KEY,JSON.stringify(routeCategoryOrder)); }
  catch (_) { ZM.toast('Порядок изменён, но браузер не разрешил сохранить его','err'); }
  // Move existing nodes: preserve open state, selections and partially loaded rows.
  if(to<from)parent.insertBefore(details,other);else parent.insertBefore(details,other.nextSibling);
  const reordered=Array.from(parent.children).filter(el=>el.dataset.categoryOrderScope===scope);
  reordered.forEach((el,k)=>{
    el.querySelector(':scope > summary [data-category-move="-1"]').disabled=k===0;
    el.querySelector(':scope > summary [data-category-move="1"]').disabled=k===reordered.length-1;
  });
  (button.disabled?details.querySelector(':scope > summary [data-category-move]:not(:disabled)'):button)?.focus({preventScroll:true});
}
function dialogTabStops(dialog) {
  return Array.from(dialog.querySelectorAll('button,input,textarea,select,a[href],summary,[tabindex]')).filter(el=>
    !el.matches(':disabled')&&el.tabIndex>=0&&el.getClientRects().length&&getComputedStyle(el).visibility!=='hidden'&&
    !el.closest('[inert]')&&!el.closest('[aria-hidden="true"]'));
}
function routeCategoryGroups(entries) {
  const groups = new Map();
  entries.forEach((entry, i) => {
    const meta = (typeof customRouteMeta==="function" ? customRouteMeta(entry.text) : null) || ZMRoutePresets.classifyTarget(entry.text) ||
      (/\.exe$/i.test(entry.text) ? {id:'custom-apps',title:'Приложения'} : {id:'custom-sites',title:'Свои сайты и адреса'});
    if (!groups.has(meta.id)) groups.set(meta.id, {...meta, entries:[]});
    groups.get(meta.id).entries.push({entry,i});
  });
  return Array.from(groups.values());
}
function routeFlowStates(st) {
  if (!st) return Object.fromEntries(['vpn','zapret','direct'].map(k => [k,{kind:'warn',label:'Состояние недоступно'}]));
  const directMode=st.traffic_mode==='direct';
  const vpn = directMode ? {kind:'off',label:'Режим напрямую'} : st.direct_all ? {kind:'off',label:'Всё напрямую'} : st.mixomo_on ? {kind:'warn',label:'Работает Mixomo'} :
    !st.enabled ? {kind:'off',label:'VPN выключен'} : !(st.nodes || []).some(n => !n.bad) ? {kind:'warn',label:'Нет доступных серверов'} :
    !st.running || !st.ready ? {kind:'warn',label:'VPN не готов'} : {kind:'ok',label:'VPN готов'};
  const zapret = st.direct_all || st.zapret_suppressed ? {kind:'off',label:'Zapret отключён режимом'} :
    st.zapret_empty_scope && st.zapret_preference && !st.zapret_on ? {kind:'off',label:'Пауза · нет активных адресов для Zapret'} :
    st.zapret_on ? {kind:'ok',label:'Zapret запущен'} : {kind:'off',label:'Zapret не запущен'};
  return {vpn,zapret,direct:{kind:'off',label:'Без VPN и Zapret'}};
}
function routeFlowRow(source, route, state, destination='Интернет') {
  return `<div class="zm-route-flow-row"><div class="zm-route-node"><small>Источник</small><b>${esc(source)}</b></div><span class="zm-route-connector" aria-hidden="true"></span><div class="zm-route-node zm-route-node-path"><small>Маршрут</small><b>${esc(route)}</b><span class="zm-route-state is-${state.kind}">${esc(state.label)}</span></div><span class="zm-route-connector ${state.kind==='bad'?'is-blocked':''}" aria-hidden="true"></span><div class="zm-route-node"><small>Назначение</small><b>${esc(destination)}</b></div></div>`;
}
function routeFlowOverview(st, buckets) {
  if (st?.direct_all || st?.traffic_mode === 'direct') {
    const reason = st.direct_all ? 'Включено «Всё напрямую»' : 'Режим напрямую';
    return `<section class="zm-route-flow" aria-label="Схема маршрутов"><div class="zm-route-flow-title"><b>Схема подключения</b><small>${reason}. Правила сохранены и временно не применяются.</small></div>
      ${routeFlowRow('Все подключения','Напрямую',{kind:'off',label:'Без VPN и Zapret'})}</section>`;
  }
  if (st?.traffic_mode === 'astra' && !st.direct_all) {
    const ready = st.ready && st.running && !st.zapret_on;
    if (st.astra_quic_vpn) return `<section class="zm-route-flow" aria-label="Схема маршрутов"><div class="zm-route-flow-title"><b>ASTRA + VPN</b><small>Zapret приостановлен</small></div>
      ${routeFlowRow('TCP','ASTRA',{kind:ready?'ok':'warn',label:ready?'Напрямую':'Проверьте Mihomo'})}
      ${routeFlowRow('UDP 443','ASTRA → VPN',{kind:ready && st.enabled?'ok':'warn',label:'Нужен сервер с UDP'})}
      ${routeFlowRow('Список «Через VPN»','VPN',{kind:'off',label:'Приоритетное правило'})}
      ${routeFlowRow('Другой UDP и прямые исключения','Напрямую',{kind:'off',label:'Без ASTRA'})}</section>`;
    return `<section class="zm-route-flow" aria-label="Схема маршрутов"><div class="zm-route-flow-title"><b>Только ASTRA</b><small>Без VPN и Zapret</small></div>
      ${routeFlowRow('Приложения Windows','ASTRA',{kind:ready?'ok':'warn',label:ready?'Mihomo работает':'Маршрут не подтверждён'})}
      ${routeFlowRow('Список «Через VPN»','Блокировка',{kind:'off',label:'VPN приостановлен'},'Нет выхода')}
      ${routeFlowRow('Прямые исключения','Напрямую',{kind:'off',label:'Без ASTRA'})}</section>`;
  }
  const states=routeFlowStates(st);
  if (!buckets && st?.buckets && typeof ZMRoutePresets !== 'undefined') buckets = ZMRoutePresets.parseBuckets(st.buckets, st.buckets_off || {});
  const labels={vpn:'Через VPN',zapret:'Zapret',direct:'Напрямую'};
  return `<section class="zm-route-flow" aria-label="Схема маршрутов"><div class="zm-route-flow-title"><b>Схема подключения</b><small>Правила и состояние компонентов, не проверка доставки пакетов</small></div>${['zapret','vpn','direct'].map(id=>{
    const entries=(buckets?.[id]||[]).filter(e=>e.on);
    const source=buckets ? (entries.length ? entries.slice(0,2).map(e=>e.text).join(', ') + (entries.length>2 ? ' +' + (entries.length-2) : '') : 'Нет активных правил') : 'Сайт / приложение';
    const destination=id==='vpn' && states[id].kind!=='ok' && !st?.direct_all ? 'Доступ не подтверждён' : 'Интернет';
    return routeFlowRow(source,labels[id],states[id],destination);
  }).join('')}</section>`;
}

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
function btn(act, label, cls, data, accessible) {
  let d = '';
  for (const k in (data || {})) d += ` data-${k}="${esc(data[k])}"`;
  return `<button class="btn ${cls || ''}" data-act="${act}"${d}${accessible ? ` aria-label="${esc(accessible)}" title="${esc(accessible)}"` : ''}>${label}</button>`;
}
function uiIconButton(act, icon, label, cls, data) {
  return btn(act, ZMRoutePresets.icon(icon), `zm-action-icon ${cls || 'sm'}`, data, label);
}
function tog(id, title, sub, on, chg, data, disabled) {
  let d = '';
  for (const k in (data || {})) d += ` data-${k}="${esc(data[k])}"`;
  return `<div class="tog"><div class="t"><b id="${esc(id)}-label">${title}</b>${sub ? `<small>${sub}</small>` : ''}</div>
    <label class="switch"><input type="checkbox" id="${id}" aria-labelledby="${esc(id)}-label" ${on ? 'checked' : ''} data-chg="${chg}"${d}${disabled ? ' disabled' : ''}><i></i></label></div>`;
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
  return `<div class="tabs">${list.map(([id, t]) => `<button data-act="tab" data-tab="${id}" aria-pressed="${cur===id}" class="${cur === id ? 'on' : ''}">${t}</button>`).join('')}</div>`;
}
async function logViewer(name) {
  const r = await ZM.api('proc_log', { name });
  ZM.modal(`<h3>Журнал: ${esc(name)}</h3><pre class="log">${(r.lines || []).map(fmtLog).join('\n') || 'пусто'}</pre>
    <div class="zm-actions"><button class="btn pri" data-x="close" onclick="ZM.closeModal()">Закрыть</button></div>`);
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
    const deadline = apiRequestDeadline(Math.max(1,Math.min(10000,90000-(Date.now()-t0))));
    try { const r = await fetch('/api/status', { method: 'POST', signal: deadline.signal, headers: { 'X-ZM': '1' }, body: '{}' }); if (r.ok) break; }
    catch (e) {} finally { deadline.dispose(); }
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
