'use strict';

const APPEARANCE_PRESETS = {
  'Тёмная · Claude': { theme: 'dark', palette: { background:'#252523', panel:'#30302e', sidebar:'#1f1e1d', text:'#f5f4ef', muted:'#aaa69c', accent:'#e99b80', border:'#4a4945', radius:14, backdrop:'flat', font:'system' } },
  'Светлая · Claude': { theme: 'light', palette: { background:'#faf9f5', panel:'#ffffff', sidebar:'#f3f1eb', text:'#242321', muted:'#77736c', accent:'#bd6547', border:'#dedbd3', radius:14, backdrop:'flat', font:'system' } },
  'Графит': { theme: 'dark', palette: { background:'#202328', panel:'#292e35', sidebar:'#191c21', text:'#eff2f5', muted:'#a7afb9', accent:'#8eabbc', border:'#414852', radius:12, backdrop:'glow', font:'system' } },
  'Лес': { theme: 'dark', palette: { background:'#202522', panel:'#2b332e', sidebar:'#191f1b', text:'#f0f3ef', muted:'#aab5ac', accent:'#a3c49d', border:'#414c44', radius:16, backdrop:'gradient', font:'system' } },
};
const APPEARANCE_DEFAULTS = { background:'#252523', panel:'#30302e', sidebar:'#1f1e1d', text:'#f5f4ef', muted:'#aaa69c', accent:'#e99b80', border:'#4a4945', radius:14, backdrop:'flat', font:'system', sidebar_position:'left', media_opacity:38, glass:false, panel_transparency:0 };
const APPEARANCE_LIGHT_DEFAULTS = { background:'#faf9f5', panel:'#ffffff', sidebar:'#f3f1eb', text:'#242321', muted:'#77736c', accent:'#bd6547', border:'#dedbd3', radius:14, backdrop:'flat', font:'system', sidebar_position:'left', media_opacity:38, glass:false, panel_transparency:0 };
let appearanceDraft = {};
let appearanceTheme = 'dark';
let appearanceDirty = false;
let appearanceEditVersion = 0;
let appearanceSaveTimer = null;
let appearanceSavePromise = null;
let appearanceSavePending = false;

function cancelAppearanceAutosave() {
  if (appearanceSaveTimer) clearTimeout(appearanceSaveTimer);
  appearanceSaveTimer = null;
}
function scheduleAppearanceAutosave(delay = 550) {
  cancelAppearanceAutosave();
  appearanceSaveTimer = setTimeout(() => {
    appearanceSaveTimer = null;
    const page = ZM.pages.appearance;
    if (page) page.act.save.call(page, false);
  }, delay);
}
async function flushAppearanceDraft() {
  cancelAppearanceAutosave();
  while (appearanceSavePromise) {
    await appearanceSavePromise;
    cancelAppearanceAutosave();
  }
  if (appearanceDirty) {
    const page = ZM.pages.appearance;
    await page.act.save.call(page, false);
    while (appearanceSavePromise) {
      await appearanceSavePromise;
      cancelAppearanceAutosave();
    }
  }
  appearanceSavePending = false;
  return !appearanceDirty;
}

ZM.page('appearance', {
  title: 'Оформление',
  async render() {
    if (!appearanceDirty || !Object.keys(appearanceDraft).length) {
      appearanceTheme = ['dark','light','auto'].includes(ZM.theme) ? ZM.theme : 'dark';
      appearanceDraft = { ...appearanceDefaults(appearanceTheme), ...(ZM.palette || {}) };
    }
    const options = Object.keys(APPEARANCE_PRESETS).map(name => `<button class="btn appearance-preset" data-act="preset" data-name="${esc(name)}"><span class="appearance-swatch" style="--swatch:${APPEARANCE_PRESETS[name].palette.accent};--surface:${APPEARANCE_PRESETS[name].palette.panel}"></span>${esc(name)}</button>`).join('');
    return `<section class="appearance-head"><div><h2>Оформление</h2><p class="hint">Изменения сразу видны и сохраняются автоматически.</p></div></section>
      ${card('Готовые стили', `<div class="appearance-presets">${options}</div>`)}
      ${card('Значок приложения', ZMAppIcon.choices())}
      <div class="zm-cards c2">
        ${card('Основа', `<div class="appearance-setting"><b>Цветовая основа</b>${choiceCards('theme',[['dark','Тёмная'],['light','Светлая'],['auto','Как в Windows']],appearanceTheme)}</div>
          <div class="appearance-setting"><b>Фон страницы</b>${choiceCards('backdrop',[['flat','Однотонный'],['glow','Мягкое свечение'],['gradient','Градиент'],['media','Фото или видео']],appearanceDraft.backdrop)}</div>
          <div class="appearance-setting"><b>Шрифт</b>${choiceCards('font',[['system','Системный'],['serif','С засечками'],['mono','Моноширинный']],appearanceDraft.font)}</div>
          <div class="appearance-setting"><b>Положение левой панели</b>${choiceCards('sidebar_position',[['left','Слева'],['right','Справа'],['top','Сверху'],['bottom','Снизу']],appearanceDraft.sidebar_position)}</div>
          <label class="field"><span>Скругление карточек · <b id="appearanceRadiusValue">${appearanceDraft.radius}px</b></span><input id="appearanceRadius" type="range" min="4" max="24" step="2" value="${appearanceDraft.radius}" data-chg="preview" data-live="appearance"></label>
          ${field('Видимость фонового фото или видео', `<div class="appearance-range"><input id="appearance-media-opacity" type="range" min="5" max="100" step="5" value="${appearanceDraft.media_opacity}" data-chg="preview" data-live="appearance"><b id="appearance-media-opacity-value">${appearanceDraft.media_opacity}%</b></div>`)}
          ${field('Прозрачность всех панелей', `<div class="appearance-range"><input id="appearance-panel-transparency" type="range" min="0" max="80" step="5" value="${appearanceDraft.panel_transparency}" data-chg="preview" data-live="appearance"><b id="appearance-panel-transparency-value">${appearanceDraft.panel_transparency}%</b></div>`)}
          <div class="zm-actions"><label class="btn appearance-upload">Выбрать файл<input id="appearance-media-file" type="file" accept="image/png,image/jpeg,image/gif,image/webp,video/mp4,video/webm" data-chg="mediaPick" hidden></label>${btn('mediaRemove','Убрать фон','sm')}</div><small class="hint">GIF, PNG, JPEG, WebP, MP4 или WebM · до 5 МБ</small>
          ${field('Загрузить по ссылке', `<div class="appearance-url-row"><input id="appearance-media-url" type="url" maxlength="2048" placeholder="https://сайт/фон.gif"><button type="button" class="btn" data-act="mediaURL">Скачать и сохранить</button></div><small class="hint">Файл сохранится на компьютере и будет работать без интернета.</small>`)}
          <label class="appearance-toggle"><input id="appearance-glass" type="checkbox" ${appearanceDraft.glass ? 'checked' : ''} data-chg="preview"><span><b>Полупрозрачные панели</b><small>Мягкое размытие под карточками</small></span></label>`)}
        ${card('Цвета', `<div class="appearance-colors">${[['background','Фон страницы'],['panel','Карточки и панели'],['sidebar','Левое меню'],['text','Основной текст'],['muted','Вторичный текст'],['accent','Акцент'],['border','Границы']].map(([key,label]) => `<label class="appearance-color"><span>${label}</span><input type="color" id="appearance-${key}" value="${appearanceDraft[key]}" data-chg="preview"><code>${appearanceDraft[key]}</code></label>`).join('')}</div>`)}
      </div>
      <div class="zm-actions appearance-save-actions"><button class="btn" data-act="reset">Сбросить цвета</button><button class="btn pri" data-act="save">Сохранить сейчас</button></div>
      ${card('Профили оформления', `${await appearanceProfilesHtml()}`)}`;
  },
  mounted() { this.preview(false); },
  appearanceChanged() {},
  preview(markDirty = false) {
    if (markDirty) { appearanceDirty = true; ZM.appearanceDraftDirty = true; appearanceEditVersion++; }
    const read = (key, id) => { const el = document.getElementById(id); if (el) appearanceDraft[key] = el.value; };
    for (const key of ['background','panel','sidebar','text','muted','accent','border']) read(key, `appearance-${key}`);
    const radius = document.getElementById('appearanceRadius');
    if (radius) appearanceDraft.radius = Number(radius.value);
    const opacity = document.getElementById('appearance-media-opacity');
    if (opacity) appearanceDraft.media_opacity = Number(opacity.value);
    const transparency = document.getElementById('appearance-panel-transparency');
    if (transparency) appearanceDraft.panel_transparency = Number(transparency.value);
    const glass = document.getElementById('appearance-glass');
    if (glass) appearanceDraft.glass = glass.checked;
    const label = document.getElementById('appearanceRadiusValue'); if (label) label.textContent = `${appearanceDraft.radius}px`;
    const opacityLabel = document.getElementById('appearance-media-opacity-value'); if (opacityLabel) opacityLabel.textContent = `${appearanceDraft.media_opacity}%`;
    const transparencyLabel = document.getElementById('appearance-panel-transparency-value'); if (transparencyLabel) transparencyLabel.textContent = `${appearanceDraft.panel_transparency}%`;
    ZMTheme.paint(appearanceTheme);
    ZM.applyPalette(appearanceDraft);
    if (markDirty) scheduleAppearanceAutosave();
    document.querySelectorAll('.appearance-color').forEach(el => { const input = el.querySelector('input'); const code = el.querySelector('code'); if (input && code) code.textContent = input.value.toUpperCase(); });
  },
  syncControls() {
    for (const key of ['background','panel','sidebar','text','muted','accent','border']) { const el=document.getElementById(`appearance-${key}`); if (el) { el.value=appearanceDraft[key]; const code=el.parentElement.querySelector('code'); if(code) code.textContent=appearanceDraft[key].toUpperCase(); } }
    const radius=document.getElementById('appearanceRadius'); if(radius) radius.value=appearanceDraft.radius;
    const opacity=document.getElementById('appearance-media-opacity'); if(opacity) opacity.value=appearanceDraft.media_opacity;
    const transparency=document.getElementById('appearance-panel-transparency'); if(transparency) transparency.value=appearanceDraft.panel_transparency;
    const glass=document.getElementById('appearance-glass'); if(glass) glass.checked=!!appearanceDraft.glass;
    for (const [key,value] of [['theme',appearanceTheme],['backdrop',appearanceDraft.backdrop],['font',appearanceDraft.font],['sidebar_position',appearanceDraft.sidebar_position]]) document.querySelectorAll(`.appearance-choice[data-field="${key}"]`).forEach(x=>{x.classList.toggle('on',x.dataset.value===value);x.setAttribute('aria-pressed',String(x.dataset.value===value));});
  },
  act: {
    appIconSelect(b) { return ZMAppIcon.choose(b.dataset.icon); },
    preview() { ZM.pages.appearance.preview(true); },
    choice(b) {
      const field = b.dataset.field, value = b.dataset.value;
      if (field === 'theme') {
        appearanceTheme = value;
        appearanceDraft = { ...appearanceDefaults(value), media: ZM.palette.media || '' };
        this.syncControls(); ZMTheme.paint(appearanceTheme);
      } else appearanceDraft[field] = value;
      document.querySelectorAll(`.appearance-choice[data-field="${field}"]`).forEach(x => { x.classList.toggle('on', x.dataset.value === value); x.setAttribute('aria-pressed', String(x.dataset.value === value)); });
      ZM.pages.appearance.preview(true);
    },
    async mediaPick(input) {
      const file=input.files && input.files[0]; if(!file) return;
      if(file.size > 5*1024*1024) { input.value=''; return ZM.toast('Файл фона больше 5 МБ','err'); }
      if (!await flushAppearanceDraft()) return ZM.toast('Сначала не удалось сохранить оформление','err');
      const reader=new FileReader();
      reader.onload=async()=>{ try { const r=await ZM.api('ui_background_set',{data:reader.result}); ZM.palette=r.appearance.palette; ZM.appearanceRevision=String(r.appearance.revision); if (appearanceDirty) { appearanceDraft.media=ZM.palette.media; appearanceDraft.backdrop='media'; } else appearanceDraft={...appearanceDefaults(ZM.serverTheme || ZM.theme),...ZM.palette}; this.syncControls(); ZM.applyPalette(appearanceDraft); ZM.toast('Фоновый файл установлен','ok'); } catch(e) { ZM.toast('Не удалось установить фон: '+e.message,'err'); } finally { input.value=''; } };
      reader.readAsDataURL(file);
    },
    async mediaRemove() { if (!await flushAppearanceDraft()) return ZM.toast('Сначала не удалось сохранить оформление','err'); try { const r=await ZM.api('ui_background_set',{data:''}); ZM.palette=r.appearance.palette; ZM.appearanceRevision=String(r.appearance.revision); appearanceDraft={...appearanceDefaults(ZM.serverTheme || ZM.theme),...ZM.palette}; this.syncControls(); ZM.applyPalette(appearanceDraft); ZM.toast('Фоновый файл убран','ok'); } catch(e) { ZM.toast(e.message,'err'); } },
    async mediaURL() {
      if (!await flushAppearanceDraft()) return ZM.toast('Сначала не удалось сохранить оформление','err');
      const input=document.getElementById('appearance-media-url'); const url=(input?.value || '').trim();
      if(!url) return ZM.toast('Вставьте прямую ссылку на файл','err');
      const result=await ZM.call('ui_background_url_set',{url},{title:'Загрузка фонового файла',mode:'auto',reload:false});
      if(!result) return;
      try {
        const status=await ZM.api('status'); ZM.serverTheme=status.theme; ZM.palette=status.theme_palette || {}; ZM.appearanceRevision=String(status.appearance_revision || '');
        if(appearanceDirty) { appearanceDraft.media=ZM.palette.media; appearanceDraft.backdrop='media'; }
        else { appearanceTheme=status.theme; appearanceDraft={...appearanceDefaults(status.theme),...ZM.palette}; }
        this.syncControls(); ZM.applyPalette(appearanceDraft); input.value=''; ZM.toast('Фон сохранён на компьютере','ok');
      } catch(e) { ZM.toast('Фон скачан, но панель не обновила состояние: '+e.message,'err'); }
    },
    async preset(b) {
      if (!await flushAppearanceDraft()) return ZM.toast('Сначала не удалось сохранить оформление','err');
      const preset = APPEARANCE_PRESETS[b.dataset.name]; if (!preset) return;
      appearanceTheme = preset.theme; appearanceDraft = { ...appearanceDefaults(preset.theme), ...preset.palette, media: ZM.palette.media || '' };
      appearanceDirty = true;
      ZM.appearanceDraftDirty = true;
      this.syncControls(); ZMTheme.paint(appearanceTheme); ZM.applyPalette(appearanceDraft);
      await ZM.pages.appearance.act.save.call(ZM.pages.appearance);
    },
    reset() {
      appearanceTheme = 'dark'; appearanceDraft = { ...APPEARANCE_DEFAULTS, media: ZM.palette.media || '' };
      appearanceDirty = true;
      ZM.appearanceDraftDirty = true;
      appearanceEditVersion++;
      this.syncControls(); ZMTheme.paint(appearanceTheme); ZM.applyPalette(appearanceDraft);
      scheduleAppearanceAutosave();
    },
    async save() {
      const showSuccess = arguments.length === 0 || arguments[0] !== false;
      cancelAppearanceAutosave();
      if (appearanceSavePromise) {
        appearanceSavePending = true;
        await appearanceSavePromise;
        return;
      }
      this.preview();
      const savedVersion = appearanceEditVersion;
      const savedTheme = appearanceTheme;
      const savedPalette = { ...appearanceDraft };
      ZM.themeSet = true;
      appearanceSavePromise = (async () => {
        try {
          await ZM.api('ui_appearance_set', { theme: savedTheme, palette: savedPalette });
          ZM.serverTheme = savedTheme; ZM.palette = savedPalette;
          if (savedVersion === appearanceEditVersion) {
            appearanceDirty = false; ZM.appearanceDraftDirty = false;
            ZM.applyTheme(savedTheme); ZM.applyPalette(savedPalette);
            if (showSuccess) ZM.toast('Оформление сохранено', 'ok');
            await syncAppearancePresetRows();
          } else {
            appearanceDirty = true; ZM.appearanceDraftDirty = true;
            ZM.applyTheme(appearanceTheme); ZM.applyPalette(appearanceDraft);
            appearanceSavePending = true;
          }
        } catch (e) {
          if (e.conflict) { ZM.adoptAppearance(e.conflict); await ZM.pollDash(); }
          ZM.toast('Не удалось сохранить оформление: ' + e.message, 'err');
        } finally { ZM.themeSet = false; }
      })();
      try { await appearanceSavePromise; }
      finally {
        appearanceSavePromise = null;
        if (appearanceSavePending) { appearanceSavePending = false; scheduleAppearanceAutosave(120); }
      }
    },
    async psave() {
      if (!await flushAppearanceDraft()) return ZM.toast('Сначала не удалось сохранить оформление','err');
      const name = (document.getElementById('appearancePresetName').value || '').trim();
      if (!name) return ZM.toast('Укажите название профиля', 'err');
      this.preview();
      try {
        await ZM.api('ui_appearance_set', { theme:appearanceTheme, palette:appearanceDraft });
        ZM.serverTheme = appearanceTheme; ZM.palette = { ...appearanceDraft }; ZM.applyTheme(appearanceTheme); ZM.applyPalette(ZM.palette);
        appearanceDirty = false; ZM.appearanceDraftDirty = false;
      } catch (e) { return ZM.toast('Не удалось сохранить оформление: ' + e.message, 'err'); }
      if (await ZM.call('style_preset_save', { name }, { ok:'Профиль сохранён', reload:false })) await syncAppearancePresetRows();
    },
    async poverwrite(b) {
      if (!await flushAppearanceDraft()) return ZM.toast('Сначала не удалось сохранить оформление','err');
      if (!await ZM.confirm('Перезаписать профиль?', `Текущие цвета и фон заменят содержимое профиля «${b.dataset.name}».`, 'Перезаписать')) return;
      if (await ZM.call('style_preset_save', { name:b.dataset.name, overwrite:true }, { ok:'Профиль перезаписан', reload:false })) await syncAppearancePresetRows();
    },
    async papply(b) {
      if (!await flushAppearanceDraft()) return ZM.toast('Сначала не удалось сохранить оформление','err');
      if (!await ZM.call('style_preset_apply', { name:b.dataset.name }, { title:'Применение оформления', mode:'auto', reload:false })) return;
      cancelAppearanceAutosave(); appearanceSavePending = false;
      appearanceDirty = false; ZM.appearanceDraftDirty = false; appearanceSavePending = false;
      const status = await ZM.api('status');
      ZM.adoptAppearance({ revision:status.appearance_revision, theme:status.theme, palette:status.theme_palette || {} });
      appearanceTheme = status.theme; appearanceDraft = { ...appearanceDefaults(status.theme), ...(status.theme_palette || {}) };
      ZM.applyTheme(appearanceTheme); ZM.applyPalette(appearanceDraft);
      await ZM.refresh();
    },
    async pdel(b) {
      if (!await ZM.confirm('Удалить профиль?', `Профиль «${b.dataset.name}» будет удалён.`, 'Удалить', true)) return;
      if (await ZM.call('style_preset_delete', { name:b.dataset.name }, { ok:'Профиль удалён', reload:false })) await syncAppearancePresetRows();
    },
  },
});

function choiceCards(key, options, selected) {
  return `<div class="appearance-choice-grid ${key === 'sidebar_position' ? 'layout-choices' : ''}">${options.map(([value,label]) => {
    const icon = key === 'sidebar_position' ? `<svg viewBox="0 0 42 28" aria-hidden="true"><rect x="1" y="1" width="40" height="26" rx="4"/><rect class="layout-bar ${value}" x="3" y="3" width="7" height="22" rx="2"/></svg>` : '';
    return `<button type="button" class="appearance-choice ${selected === value ? 'on' : ''}" data-act="choice" data-field="${key}" data-value="${value}" aria-pressed="${selected === value}">${icon}<span>${label}</span></button>`;
  }).join('')}</div>`;
}
function appearanceDefaults(theme) {
  const light = theme === 'light' || (theme === 'auto' && window.matchMedia && window.matchMedia('(prefers-color-scheme: light)').matches);
  return light ? APPEARANCE_LIGHT_DEFAULTS : APPEARANCE_DEFAULTS;
}

async function appearanceProfileRows() {
  const r = await ZM.api('style_preset_list').catch(() => ({ items:[] }));
  const items = r.items || [];
  if (!items.length) return '<p class="hint">Сохранённых профилей пока нет.</p>';
  return `<div class="appearance-profile-list">${items.map(p => `<div class="appearance-profile"><div><b>${esc(p.name)}</b>${p.active ? ' ' + badge('ok','текущий') : ''}<small>${esc({dark:'Тёмная',light:'Светлая',auto:'Как в Windows',ultrakill:'Тёмная'}[p.theme] || 'Оформление')}; ${p.files || 0} ${appearanceFileWord(p.files || 0)}</small></div><div class="zm-actions">${btn('papply','Применить','sm',{name:p.name})}${btn('poverwrite','Перезаписать','sm',{name:p.name})}${btn('pdel','Удалить','sm dng',{name:p.name})}</div></div>`).join('')}</div>`;
}
function appearanceFileWord(n) { return n % 10 === 1 && n % 100 !== 11 ? 'файл оформления' : n % 10 >= 2 && n % 10 <= 4 && (n % 100 < 12 || n % 100 > 14) ? 'файла оформления' : 'файлов оформления'; }
async function appearanceProfilesHtml() {
  return `<div id="appearanceProfileRows">${await appearanceProfileRows()}</div><div class="zm-actions"><input id="appearancePresetName" type="text" maxlength="40" placeholder="Название профиля" style="flex:1;min-width:180px">${btn('psave','Сохранить текущий','pri')}</div>`;
}
async function syncAppearancePresetRows() {
  const box = document.getElementById('appearanceProfileRows'); if (!box) return;
  const html = await appearanceProfileRows(); if (document.getElementById('appearanceProfileRows') === box) box.innerHTML = html;
}
