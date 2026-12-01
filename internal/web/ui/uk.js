'use strict';
// ULTRAKILL skin engine (menu edition): style meter, bonus pops, red damage vignette, HUD and user art slots.
// Canon rank palette sampled from the game (blood red #ff0000, ULTRAKILL gold); no screen shake, no screen gore.
// The backdrop scene is drawn in CSS; user art (own screenshots) drops into the same slots.

const UK = {
  on: false, points: 0, rankIdx: -1, art: {}, last: 0, combo: 0,
  RANKS: [['D', 'Destructive', '#2b9fff'], ['C', 'Chaotic', '#2fe05a'], ['B', 'Brutal', '#ffe600'], ['A', 'Anarchic', '#ff8a00'],
    ['S', 'Supreme', '#ff0000'], ['SS', 'SSadistic', '#ff0000'], ['SSS', 'SSShitstorm', '#ff0000'], ['ULTRAKILL', '', '#ffc800']],
  BONUS: ['+PARRY', '+RICOSHOT', '+DISRESPECT', '+LIMB HIT', '+FRIED', '+INSTAKILL', '+CHARGEBACK', '+SPLATTERED', '+BIG KILL', '+STYLE'],
  STEP: 120,

  init() {
    const mk = (id, z) => { const c = document.createElement('canvas'); c.id = id; c.style.cssText = `position:fixed;inset:0;pointer-events:none;z-index:${z}`; document.body.appendChild(c); return c; };
    this.stains = mk('ukStains', 0);
    this.blood = mk('ukBlood', 65);
    document.body.insertAdjacentHTML('beforeend', '<div id="ukFlash"></div>');
    // style meter lives in the page header, HP in the sidebar — never over the content
    document.querySelector('.zm-top').insertAdjacentHTML('beforeend', `
      <div id="ukHud" class="uk-only">
        <div class="uk-hud-rank"><span id="ukRank">D</span><b id="ukRankName">Destructive</b></div>
        <div class="uk-hud-bar"><i id="ukBar"></i></div>
        <div id="ukPops"></div>
      </div>`);
    document.querySelector('.zm-side-foot').insertAdjacentHTML('beforebegin', `
      <div id="ukHp" class="uk-only"><div class="uk-hp-row"><span>HP</span><div class="uk-hp-bar"><i id="ukHpBar"></i></div><b id="ukHpNum">100</b></div>
        <div class="uk-stam"><i></i><i></i><i></i></div></div>`);
    this.resize();
    window.addEventListener('resize', () => this.resize());
    document.addEventListener('pointerdown', e => {
      if (!this.on) return;
      const b = e.target.closest('.btn, .tile, #nav a, .tabs button, .switch');
      if (b) this.hit(e.clientX, e.clientY, b.classList.contains('dng') ? 2 : 1);
    }, true);
    const toast = ZM.toast.bind(ZM);
    ZM.toast = (msg, kind) => {
      toast(msg, kind);
      if (!this.on) return;
      if (kind === 'err') this.damage();
      else if (kind === 'ok') this.style(60, this.BONUS[Math.floor(Math.random() * this.BONUS.length)]);
    };
    const apply = ZM.applyTheme.bind(ZM);
    ZM.applyTheme = t => { apply(t); this.toggle(t === 'ultrakill'); };
    this.toggle(document.documentElement.getAttribute('data-skin') === 'ultrakill');
    setInterval(() => this.tick(), 100);
    if (/[?&]demo\b/.test(location.search)) setTimeout(() => this.demo(), 1200);
  },
  // demo: a burst of action for screenshots (?demo)
  demo() {
    const pts = [[0.42, 0.3], [0.7, 0.55], [0.3, 0.72], [0.82, 0.25], [0.55, 0.85], [0.18, 0.4]];
    pts.forEach(([x, y], i) => setTimeout(() => this.hit(x * innerWidth, y * innerHeight, 1 + (i % 2)), i * 90));
    ['+PARRY', '+RICOSHOT', '+DISRESPECT', '+INSTAKILL'].forEach((b, i) => setTimeout(() => this.style(130, b), 200 + i * 120));
  },

  toggle(on) {
    this.on = on;
    if (on) { this.loadArt(); this.drawGore(); } else { this.clear(this.stains); this.clear(this.blood); }
  },

  resize() {
    for (const c of [this.stains, this.blood]) {
      const keep = c === this.stains && c.width ? c.toDataURL() : null;
      c.width = innerWidth; c.height = innerHeight;
      if (keep) { const i = new Image(); i.onload = () => c.getContext('2d').drawImage(i, 0, 0); i.src = keep; }
    }
  },
  clear(c) { c.getContext('2d').clearRect(0, 0, c.width, c.height); },

  async loadArt() {
    try {
      const r = await ZM.api('skin_list', { skin: 'ultrakill' });
      this.art = r.have || {};
    } catch (e) { this.art = {}; }
    const root = document.documentElement.style, v = Date.now();
    // no user art: drop the inline value so the CSS-drawn hell scene (the --uk-bg default) shows through
    if (this.art.bg) root.setProperty('--uk-bg', `url("/skin/ultrakill/bg?v=${v}")`); else root.removeProperty('--uk-bg');
    root.setProperty('--uk-portrait', this.art.portrait ? `url("/skin/ultrakill/portrait?v=${v}")` : 'none');
    root.setProperty('--uk-logo', this.art.logo ? `url("/skin/ultrakill/logo?v=${v}")` : 'none');
    document.documentElement.classList.toggle('uk-has-bg', !!this.art.bg);
    document.documentElement.classList.toggle('uk-has-portrait', !!this.art.portrait);
    document.documentElement.classList.toggle('uk-has-logo', !!this.art.logo);
  },

  hit(x, y, power) {
    // a click earns style points only — no blood, no shake
    this.style(18 * power);
  },
  drawGore() {
    // the backdrop scene lives in CSS (style.css, --uk-bg); no ambient screen gore
  },
  shake(px) {
    // screen shake stays removed; kept as a no-op for callers
  },
  damage() {
    // red damage vignette (see #ukFlash in style.css), as in the game
    const f = document.getElementById('ukFlash');
    f.classList.remove('hit'); void f.offsetWidth; f.classList.add('hit');
    this.points = Math.max(0, this.points - 240);
    this.pop('-HURT', '#ff0000');
  },

  // ---------- style ----------
  base() {
    const d = ZM.dash; if (!d) return 0;
    let n = 0;
    if (d.zapret.running) n += 2;
    if (d.doh.installed && d.doh.running) n++;
    if (d.hosts_blocks) n++;
    if ((d.tg || []).some(t => t.running)) n++;
    if ((d.awg || []).some(t => t.running)) n++;
    if (d.bytetube.running) n++;
    if (d.routing.running) n++;
    if (d.zapret2.running) n++;
    return n * 25;
  },
  style(pts, label) {
    this.points = Math.min(this.STEP * 8 - 1, this.points + pts);
    this.last = Date.now();
    if (label) this.pop(label, null, pts);
  },
  pop(text, color, pts) {
    const box = document.getElementById('ukPops');
    if (!box) return;
    const p = document.createElement('div');
    p.className = 'uk-pop'; p.textContent = pts ? `${text} +${pts}` : text; if (color) p.style.color = color;
    box.prepend(p);
    while (box.children.length > 6) box.lastChild.remove();
    setTimeout(() => p.remove(), 2600);
  },
  tick() {
    if (!this.on) return;
    // style decays like in the game, never below what the running arsenal earns
    const floor = this.base();
    if (Date.now() - this.last > 1500) this.points = Math.max(floor, this.points - 3);
    if (this.points < floor) this.points = floor;
    const idx = Math.min(this.RANKS.length - 1, Math.floor(this.points / this.STEP));
    const [rk, name, col] = this.RANKS[idx];
    const pct = (this.points % this.STEP) / this.STEP * 100;
    const r = document.getElementById('ukRank'), n = document.getElementById('ukRankName'), bar = document.getElementById('ukBar');
    if (!r) return;
    if (idx !== this.rankIdx) {
      if (idx > this.rankIdx && this.rankIdx >= 0) { this.pop('RANK UP', col); }
      this.rankIdx = idx;
      const slot = 'rank_' + rk.toLowerCase();
      if (this.art[slot]) r.innerHTML = `<img src="/skin/ultrakill/${slot}" alt="${rk}" style="height:56px;vertical-align:bottom">`; else r.textContent = rk;
      n.textContent = name || 'ULTRAKILL';
      r.style.color = n.style.color = bar.style.background = col;
      r.classList.remove('bump'); void r.offsetWidth; r.classList.add('bump');
    }
    bar.style.width = (idx === this.RANKS.length - 1 ? 100 : pct) + '%';
    const hud = document.getElementById('ukHud');
    hud.classList.toggle('idle', Date.now() - this.last > 6000);
    hud.classList.toggle('uk-max', idx === this.RANKS.length - 1);
    // HP: internet + zapret + no conflicts
    const d = ZM.dash;
    if (d) {
      let hp = 100;
      if (!d.internet) hp -= 45;
      if (d.zapret.installed && !d.zapret.running) hp -= 30;
      hp -= 15 * ((d.zapret.conflicts || []).length);
      hp = Math.max(5, hp);
      document.getElementById('ukHpBar').style.width = hp + '%';
      document.getElementById('ukHpNum').textContent = hp;
    }
  },
};

UK.init();
