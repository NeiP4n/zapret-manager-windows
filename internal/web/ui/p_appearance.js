'use strict';

const APPEARANCE_PRESETS = {
  'Тёмная · Claude': { theme: 'dark', palette: { background:'#252523', panel:'#30302e', sidebar:'#1f1e1d', text:'#f5f4ef', muted:'#aaa69c', accent:'#e99b80', border:'#4a4945', radius:14, backdrop:'flat', font:'system' } },
  'Светлая · Claude': { theme: 'light', palette: { background:'#faf9f5', panel:'#ffffff', sidebar:'#f3f1eb', text:'#242321', muted:'#77736c', accent:'#bd6547', border:'#dedbd3', radius:14, backdrop:'flat', font:'system' } },
  'Графит': { theme: 'dark', palette: { background:'#202328', panel:'#292e35', sidebar:'#191c21', text:'#eff2f5', muted:'#a7afb9', accent:'#8eabbc', border:'#414852', radius:12, backdrop:'glow', font:'system' } },
  'Лес': { theme: 'dark', palette: { background:'#202522', panel:'#2b332e', sidebar:'#191f1b', text:'#f0f3ef', muted:'#aab5ac', accent:'#a3c49d', border:'#414c44', radius:16, backdrop:'gradient', font:'system' } },
};
const APPEARANCE_DEFAULTS = { background:'#252523', panel:'#30302e', sidebar:'#1f1e1d', text:'#f5f4ef', muted:'#aaa69c', accent:'#e99b80', border:'#4a4945', radius:14, backdrop:'flat', font:'system', sidebar_position:'left', media_opacity:38, glass:false, panel_transparency:0, compact:false };
const APPEARANCE_LIGHT_DEFAULTS = { background:'#faf9f5', panel:'#ffffff', sidebar:'#f3f1eb', text:'#242321', muted:'#77736c', accent:'#bd6547', border:'#dedbd3', radius:14, backdrop:'flat', font:'system', sidebar_position:'left', media_opacity:38, glass:false, panel_transparency:0, compact:false };
function localDownloadAllowed(){try{return localStorage.getItem('zm.download.allowLocal')==='true';}catch{return false;}}
function setupStartupWallpaper() {
  const preview=document.getElementById('startup-wallpaper-preview');
  const input=document.getElementById('startup-wallpaper-file');
  const remove=document.getElementById('startup-wallpaper-remove');
  if(!preview || !input || !remove)return;
  let busy=false;
  function show(ext) {
    preview.style.backgroundImage=ext ? 'url("/startup-background?v='+Date.now()+'")' : '';
    remove.disabled=!ext;
  }
  show('');
  ZM.api('ui_startup_background_get').then(r=>{if(preview.isConnected&&!busy)show(r.extension);}).catch(()=>{});
  async function save(file) {
    if(busy)return;
    if(file && (!['image/png','image/jpeg','image/gif','image/webp'].includes(file.type) || file.size>5*1024*1024)) {
      input.value=''; ZM.toast('Выберите PNG, JPEG, GIF или WebP до 5 МБ','err');return;
    }
    busy=true;input.disabled=true;remove.disabled=true;
    try {
      if(!await flushAppearanceDraft())throw new Error('Сначала сохраните оформление');
      const data=file ? await new Promise((resolve,reject)=>{
        const reader=new FileReader();reader.onload=()=>resolve(reader.result);
        reader.onerror=()=>reject(new Error('Не удалось прочитать файл'));reader.readAsDataURL(file);
      }) : '';
      const result=await ZM.api('ui_startup_background_set',{data});
      if(preview.isConnected)show(result.extension);
      ZM.toast(file?'Обои экрана загрузки сохранены':'Обои экрана загрузки убраны','ok');
    } catch(e) { ZM.toast('Не удалось сохранить обои: '+e.message,'err'); }
    finally {busy=false;input.value='';input.disabled=false;
      if(preview.isConnected)ZM.api('ui_startup_background_get').then(r=>{if(!busy&&preview.isConnected)show(r.extension);}).catch(()=>{});
    }
  }
  input.addEventListener('change',()=>{if(input.files[0])save(input.files[0]);});
  remove.addEventListener('click',()=>save(null));
  preview.addEventListener('paste',e=>{
    const file=Array.from(e.clipboardData?.files || []).find(f=>f.type.startsWith('image/'));
    if(file){e.preventDefault();save(file);}
  });
  preview.addEventListener('dragover',e=>{e.preventDefault();preview.classList.add('is-drop');});
  preview.addEventListener('dragleave',()=>preview.classList.remove('is-drop'));
  preview.addEventListener('drop',e=>{
    e.preventDefault();preview.classList.remove('is-drop');
    if(e.dataTransfer?.files[0])save(e.dataTransfer.files[0]);
  });
}
let appearanceDraft = {};
let appearanceTheme = 'dark';
let appearanceDirty = false;
let appearanceEditVersion = 0;
// The revision belongs to the data displayed in this form, not to the
// most recently polled server status. Never relabel a stale draft.
let appearanceBaseRevision = '';

function loadAppearanceDraft(snapshot) {
  appearanceTheme = ['dark','light','auto'].includes(snapshot.theme) ? snapshot.theme : 'dark';
  appearanceDraft = { ...appearanceDefaults(appearanceTheme), ...(snapshot.palette || {}) };
  appearanceBaseRevision = String(snapshot.revision ?? '');
}
function markAppearanceDirty() {
  appearanceDirty = true;
  ZM.appearanceDraftDirty = true;
  appearanceEditVersion++;
}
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
    if ((!appearanceDirty && !appearanceSavePromise) || !Object.keys(appearanceDraft).length) {
      loadAppearanceDraft(ZM.appearanceSnapshot || { theme: ZM.theme, palette: ZM.palette, revision: ZM.appearanceRevision });
    }
    const options = Object.keys(APPEARANCE_PRESETS).map(name => `<button class="btn appearance-preset" data-act="preset" data-name="${esc(name)}"><span class="appearance-swatch" style="--swatch:${APPEARANCE_PRESETS[name].palette.accent};--surface:${APPEARANCE_PRESETS[name].palette.panel}"></span>${esc(name)}</button>`).join('');
    return `<div class="zm-cards appearance-overview">
      ${card('Готовые стили', `<div class="appearance-presets">${options}<button type="button" class="btn appearance-preset" data-act="randomStyle">Случайное оформление</button></div><p class="hint">Случайный согласованный стиль сохраняется как обычное оформление. Можно повторить выбор.</p>`)}
      ${card('Значок приложения', ZMAppIcon.choices())}
        ${card('Цветовая основа и фон', `<div class="appearance-setting"><b>Цветовая основа</b>${choiceCards('theme',[['dark','Тёмная'],['light','Светлая'],['auto','Как в Windows']],appearanceTheme)}</div>
          <div class="appearance-setting"><b>Фон страницы</b>${choiceCards('backdrop',[['flat','Однотонный'],['glow','Мягкое свечение'],['gradient','Градиент'],['media','Фото или видео']],appearanceDraft.backdrop)}</div>
          `)}
        ${card('Шрифт', `<div class="appearance-setting"><b>Семейство</b>${choiceCards('font',[['system','Системный'],['serif','С засечками'],['mono','Моноширинный']],appearanceDraft.font)}</div>`)}
        ${card('Расположение и панели', `<div class="appearance-setting"><b>Положение левой панели</b>${choiceCards('sidebar_position',[['left','Слева'],['right','Справа'],['top','Сверху'],['bottom','Снизу']],appearanceDraft.sidebar_position)}</div>
          <label class="field"><span>Скругление карточек · <b id="appearanceRadiusValue">${appearanceDraft.radius}px</b></span><input id="appearanceRadius" type="range" min="4" max="24" step="2" value="${appearanceDraft.radius}" data-chg="preview" data-live="appearance"></label>
          <label class="appearance-toggle"><input id="appearance-compact" type="checkbox" ${appearanceDraft.compact ? 'checked' : ''} data-chg="preview"><span><b>Компактный режим</b><small>Меньше отступы и плотнее интерфейс</small></span></label>
          <label class="appearance-toggle"><input id="appearance-glass" type="checkbox" ${appearanceDraft.glass ? 'checked' : ''} data-chg="preview"><span><b>Полупрозрачные панели</b><small>Мягкое размытие под карточками</small></span></label>`)}
        ${card('Фоновое изображение', `
          ${field('Видимость фонового фото или видео', `<div class="appearance-range"><input id="appearance-media-opacity" type="range" min="5" max="100" step="5" value="${appearanceDraft.media_opacity}" data-chg="preview" data-live="appearance"><b id="appearance-media-opacity-value">${appearanceDraft.media_opacity}%</b></div>`)}
          ${field('Прозрачность всех панелей', `<div class="appearance-range"><input id="appearance-panel-transparency" type="range" min="0" max="80" step="5" value="${appearanceDraft.panel_transparency}" data-chg="preview" data-live="appearance"><b id="appearance-panel-transparency-value">${appearanceDraft.panel_transparency}%</b></div>`)}
          <div class="zm-actions"><label class="btn appearance-upload">Выбрать файл<input id="appearance-media-file" type="file" accept="image/png,image/jpeg,image/gif,image/webp,video/mp4,video/webm" data-chg="mediaPick" hidden></label>${btn('mediaRemove','Убрать фон','sm')}</div><small class="hint">GIF, PNG, JPEG, WebP, MP4 или WebM · до 5 МБ</small>
          ${field('Загрузить по ссылке', `<div class="appearance-url-row"><input id="appearance-media-url" type="url" maxlength="8192" placeholder="https://сайт/фон.gif"><button type="button" class="btn" data-act="mediaURL">Скачать и сохранить</button></div><small class="hint">Файл сохранится на компьютере и будет работать без интернета.</small><label class="hint"><input type="checkbox" id="appearance-allow-local" data-chg="allowLocal" ${localDownloadAllowed() ? 'checked' : ''}> Разрешить адреса локальной сети для этой загрузки</label>`)}
          `)}
        ${card('Обои экрана загрузки', `<p class="hint">Отдельное изображение для экрана запуска панели.</p>
          <div class="startup-wallpaper-preview" id="startup-wallpaper-preview" tabindex="0" aria-label="Область вставки обоев"><span>Zapret Manager</span></div>
          <div class="zm-actions"><label class="btn appearance-upload">Выбрать обои<input id="startup-wallpaper-file" type="file" accept="image/png,image/jpeg,image/gif,image/webp" hidden></label><button class="btn" type="button" id="startup-wallpaper-remove">Убрать обои</button></div>
          <small class="hint">PNG, JPEG, GIF, WebP до 5 МБ. Можно перетащить файл или вставить изображение через Ctrl+V в область предпросмотра.</small>`)}
        ${card('Цвета', `<div class="appearance-colors">${[['background','Фон страницы'],['panel','Карточки и панели'],['sidebar','Левое меню'],['text','Основной текст'],['muted','Вторичный текст'],['accent','Акцент'],['border','Границы']].map(([key,label]) => `<label class="appearance-color"><span>${label}</span><input type="color" id="appearance-${key}" value="${appearanceDraft[key]}" data-chg="preview"><code>${appearanceDraft[key]}</code></label>`).join('')}</div>`)}
      ${card('Профили оформления', `${await appearanceProfilesHtml()}`)}
      </div>
      <div class="zm-actions appearance-save-actions"><h3>Сохранение оформления</h3><button class="btn" data-act="reset">Сбросить цвета</button><button class="btn pri" data-act="save">Сохранить сейчас</button><button class="btn" data-act="reloadSaved">Загрузить сохранённое</button></div>`;
  },
  mounted() { this.syncControls(); this.preview(false); setupStartupWallpaper(); },
  appearanceChanged() {},
  appearanceSnapshotChanged(snapshot) {
    if (appearanceDirty || appearanceSavePromise) return;
    loadAppearanceDraft(snapshot);
    this.syncControls();
  },
  preview(markDirty = false) {
    if (markDirty) markAppearanceDirty();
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
    const compact = document.getElementById('appearance-compact');
    if (compact) appearanceDraft.compact = compact.checked;
    const label = document.getElementById('appearanceRadiusValue'); if (label) label.textContent = `${appearanceDraft.radius}px`;
    const opacityLabel = document.getElementById('appearance-media-opacity-value'); if (opacityLabel) opacityLabel.textContent = `${appearanceDraft.media_opacity}%`;
    const transparencyLabel = document.getElementById('appearance-panel-transparency-value'); if (transparencyLabel) transparencyLabel.textContent = `${appearanceDraft.panel_transparency}%`;
    ZMTheme.paint(appearanceTheme);
    ZM.applyPalette(appearanceDraft); ZMTheme.applyCompact?.(appearanceDraft);
    if (markDirty) scheduleAppearanceAutosave();
    document.querySelectorAll('.appearance-color').forEach(el => { const input = el.querySelector('input'); const code = el.querySelector('code'); if (input && code) code.textContent = input.value.toUpperCase(); });
  },
  syncControls() {
    for (const key of ['background','panel','sidebar','text','muted','accent','border']) { const el=document.getElementById(`appearance-${key}`); if (el) { el.value=appearanceDraft[key]; const code=el.parentElement.querySelector('code'); if(code) code.textContent=appearanceDraft[key].toUpperCase(); } }
    const radius=document.getElementById('appearanceRadius'); if(radius) radius.value=appearanceDraft.radius;
    const opacity=document.getElementById('appearance-media-opacity'); if(opacity) opacity.value=appearanceDraft.media_opacity;
    const transparency=document.getElementById('appearance-panel-transparency'); if(transparency) transparency.value=appearanceDraft.panel_transparency;
    const glass=document.getElementById('appearance-glass'); if(glass) glass.checked=!!appearanceDraft.glass;
    const compact=document.getElementById('appearance-compact'); if(compact) compact.checked=appearanceDraft.compact === true;
    for (const [key,value] of [['theme',appearanceTheme],['backdrop',appearanceDraft.backdrop],['font',appearanceDraft.font],['sidebar_position',appearanceDraft.sidebar_position]]) document.querySelectorAll(`.appearance-choice[data-field="${key}"]`).forEach(x=>{x.classList.toggle('on',x.dataset.value===value);x.setAttribute('aria-pressed',String(x.dataset.value===value));});
  },
  act: {
    allowLocal(b) { try { localStorage.setItem('zm.download.allowLocal',String(b.checked)); } catch {} },
    appIconSelect(b) { return ZMAppIcon.choose(b.dataset.icon); },
    preview() { ZM.pages.appearance.preview(true); },
    choice(b) {
      const field = b.dataset.field, value = b.dataset.value;
      if (field === 'theme') {
        appearanceTheme = value;
        appearanceDraft = { ...appearanceDefaults(value), compact: appearanceDraft.compact === true, media: appearanceDraft.media || '' };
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
      reader.onload=async()=>{ try { const r=await ZM.api('ui_background_set',{data:reader.result}); if (appearanceDirty) { /* preserve the draft and its original revision */ } else loadAppearanceDraft(ZM.appearanceSnapshot || r.appearance); this.syncControls(); ZM.applyPalette(appearanceDraft); ZMTheme.applyCompact?.(appearanceDraft); ZM.toast('Фоновый файл установлен','ok'); } catch(e) { ZM.toast('Не удалось установить фон: '+e.message,'err'); } finally { input.value=''; } };
      reader.readAsDataURL(file);
    },
    async mediaRemove() { if (!await flushAppearanceDraft()) return ZM.toast('Сначала не удалось сохранить оформление','err'); try { const r=await ZM.api('ui_background_set',{data:''}); if (!appearanceDirty) loadAppearanceDraft(ZM.appearanceSnapshot || r.appearance); this.syncControls(); ZM.applyPalette(appearanceDraft); ZMTheme.applyCompact?.(appearanceDraft); ZM.toast('Фоновый файл убран','ok'); } catch(e) { ZM.toast(e.message,'err'); } },
    async mediaURL() {
      if (!await flushAppearanceDraft()) return ZM.toast('Сначала не удалось сохранить оформление','err');
      const input=document.getElementById('appearance-media-url'); const url=(input?.value || '').trim();
      if(!url) return ZM.toast('Вставьте прямую ссылку на файл','err');
      const result=await ZM.call('ui_background_url_set',{url,allow_local:!!document.getElementById('appearance-allow-local')?.checked},{title:'Загрузка фонового файла',mode:'auto',reload:false});
      if(!result) return;
      try {
        const status=await ZM.api('status');
        const snapshot = { theme:status.theme, palette:status.theme_palette || {}, revision:status.appearance_revision };
        ZM.adoptAppearance(snapshot);
        if (!appearanceDirty) loadAppearanceDraft(ZM.appearanceSnapshot || snapshot);
        this.syncControls(); ZM.applyPalette(appearanceDraft); ZMTheme.applyCompact?.(appearanceDraft); input.value=''; ZM.toast('Фон сохранён на компьютере','ok');
      } catch(e) { ZM.toast('Фон скачан, но панель не обновила состояние: '+e.message,'err'); }
    },
    async randomStyle() {
      if (!await flushAppearanceDraft()) return ZM.toast('Сначала не удалось сохранить оформление', 'err');
      const next = ZMTheme.randomAppearance(appearanceDraft);
      appearanceTheme = next.theme;
      appearanceDraft = next.palette;
      markAppearanceDirty();
      this.syncControls();
      this.preview(false);
      await this.act.save.call(this);
    },
    async preset(b) {
      if (!await flushAppearanceDraft()) return ZM.toast('Сначала не удалось сохранить оформление','err');
      const preset = APPEARANCE_PRESETS[b.dataset.name]; if (!preset) return;
      appearanceTheme = preset.theme; appearanceDraft = { ...appearanceDefaults(preset.theme), ...preset.palette, compact: appearanceDraft.compact === true, media: appearanceDraft.media || '' };
      markAppearanceDirty();
      this.syncControls(); ZMTheme.paint(appearanceTheme); ZM.applyPalette(appearanceDraft); ZMTheme.applyCompact?.(appearanceDraft);
      await ZM.pages.appearance.act.save.call(ZM.pages.appearance);
    },
    reset() {
      appearanceTheme = 'dark'; appearanceDraft = { ...APPEARANCE_DEFAULTS, compact: appearanceDraft.compact === true, media: appearanceDraft.media || '' };
      markAppearanceDirty();
      this.syncControls(); ZMTheme.paint(appearanceTheme); ZM.applyPalette(appearanceDraft); ZMTheme.applyCompact?.(appearanceDraft);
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
      if (!/^\d+$/.test(appearanceBaseRevision)) {
        ZM.toast('Неизвестна версия настроек. Загрузите сохранённое оформление перед записью.', 'err');
        return;
      }
      if (ZM.cur === 'appearance') this.preview();
      const savedVersion = appearanceEditVersion;
      const savedTheme = appearanceTheme;
      const savedPalette = { ...appearanceDraft };
      const expectedRevision = appearanceBaseRevision;
      ZM.themeSet = true;
      appearanceSavePromise = (async () => {
        try {
          const result = await ZM.api('ui_appearance_set', { theme: savedTheme, palette: savedPalette, expectedRevision });
          const committed = result.appearance;
          // Only the revision returned by OUR successful write can advance
          // this draft while another edit is waiting to be saved.
          // A response snapshot may include another client's later commit.
          // The backend increments the checked revision exactly once per write.
          appearanceBaseRevision = (BigInt(expectedRevision) + 1n).toString();
          if (savedVersion === appearanceEditVersion) {
            appearanceDirty = false; ZM.appearanceDraftDirty = false;
            const latest = ZM.appearanceSnapshot || committed;
            if (latest) loadAppearanceDraft(latest);
            ZM.serverTheme = latest?.theme || savedTheme;
            ZM.palette = latest?.palette || savedPalette;
            ZM.applyTheme(appearanceTheme); ZM.applyPalette(appearanceDraft); ZMTheme.applyCompact?.(appearanceDraft);
            if (ZM.cur === 'appearance') this.syncControls();
            if (showSuccess) ZM.toast('Оформление сохранено', 'ok');
            await syncAppearancePresetRows();
          } else {
            appearanceDirty = true; ZM.appearanceDraftDirty = true;
            ZM.applyTheme(appearanceTheme); ZM.applyPalette(appearanceDraft); ZMTheme.applyCompact?.(appearanceDraft);
            appearanceSavePending = true;
          }
        } catch (e) {
          if (e.conflict) {
            // Keep the unsaved draft and its original revision. Automatic
            // retry with the server's new revision would overwrite other edits.
            ZM.adoptAppearance(e.conflict);
            appearanceSavePending = false;
            cancelAppearanceAutosave();
            ZM.toast('Оформление изменено в другой вкладке. Черновик не сохранён. Используйте «Загрузить сохранённое», чтобы принять актуальные настройки.', 'err');
          } else ZM.toast('Не удалось сохранить оформление: ' + e.message, 'err');
        } finally { ZM.themeSet = false; }
      })();
      try { await appearanceSavePromise; }
      finally {
        appearanceSavePromise = null;
        if (appearanceSavePending) { appearanceSavePending = false; scheduleAppearanceAutosave(120); }
      }
    },
    async reloadSaved() {
      const navigation = ZM.navigationEpoch, version = appearanceEditVersion;
      if (appearanceSavePromise) return ZM.toast('Сохранение ещё выполняется', 'err');
      if (appearanceDirty && !await ZM.confirm('Загрузить сохранённое оформление?', 'Несохранённые изменения черновика будут отброшены.', 'Загрузить')) return;
      if (ZM.cur !== 'appearance' || ZM.navigationEpoch !== navigation || appearanceEditVersion !== version || appearanceSavePromise) return;
      try {
        const status = await ZM.api('status');
        if (ZM.cur !== 'appearance' || ZM.navigationEpoch !== navigation || appearanceEditVersion !== version || appearanceSavePromise) return;
        const snapshot = { revision: status.appearance_revision, theme: status.theme, palette: status.theme_palette || {} };
        if (!/^\d+$/.test(String(snapshot.revision ?? ''))) throw new Error('Не удалось получить версию настроек');
        ZM.adoptAppearance(snapshot);
        const latest = ZM.appearanceSnapshot || snapshot;
        cancelAppearanceAutosave();
        appearanceSavePending = false;
        appearanceDirty = false; ZM.appearanceDraftDirty = false;
        loadAppearanceDraft(latest);
        ZM.serverTheme = latest.theme; ZM.palette = latest.palette;
        this.syncControls();
        ZM.applyTheme(appearanceTheme); ZM.applyPalette(appearanceDraft); ZMTheme.applyCompact?.(appearanceDraft);
        ZM.toast('Загружено сохранённое оформление', 'ok');
      } catch (e) { ZM.toast('Не удалось загрузить оформление: ' + e.message, 'err'); }
    },
    async psave() {
      const name = (document.getElementById('appearancePresetName')?.value || '').trim();
      if (!name) return ZM.toast('Укажите название профиля', 'err');
      if (!await flushAppearanceDraft()) return ZM.toast('Сначала не удалось сохранить оформление','err');
      if (await ZM.call('style_preset_save', { name, expectedRevision: appearanceBaseRevision }, { ok:'Профиль сохранён', reload:false })) await syncAppearancePresetRows();
    },
    async poverwrite(b) {
      if (!await flushAppearanceDraft()) return ZM.toast('Сначала не удалось сохранить оформление','err');
      if (!await ZM.confirm('Перезаписать профиль?', `Текущие цвета и фон заменят содержимое профиля «${b.dataset.name}».`, 'Перезаписать')) return;
      if (await ZM.call('style_preset_save', { name:b.dataset.name, overwrite:true, expectedRevision: appearanceBaseRevision }, { ok:'Профиль перезаписан', reload:false })) await syncAppearancePresetRows();
    },
    async papply(b) {
      if (!await flushAppearanceDraft()) return ZM.toast('Сначала не удалось сохранить оформление','err');
      const navigation = ZM.navigationEpoch;
      if (!await ZM.call('style_preset_apply', { name:b.dataset.name }, { title:'Применение оформления', mode:'auto', reload:false })) return;
      const status = await ZM.api('status');
      ZM.adoptAppearance({ revision:status.appearance_revision, theme:status.theme, palette:status.theme_palette || {} });
      if (appearanceDirty) return; // a newer local edit still owns the draft
      loadAppearanceDraft(ZM.appearanceSnapshot || { revision: status.appearance_revision, theme:status.theme, palette:status.theme_palette || {} });
      ZM.applyTheme(appearanceTheme); ZM.applyPalette(appearanceDraft); ZMTheme.applyCompact?.(appearanceDraft);
      if (ZM.cur === 'appearance' && ZM.navigationEpoch === navigation) await ZM.refresh();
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
