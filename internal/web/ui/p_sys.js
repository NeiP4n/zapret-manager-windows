'use strict';

function systemAntivirusCard() {
  return card('Почему антивирус может предупреждать', `
    <p class="hint">Предупреждение требует проверки. Срабатывание может быть ложным, но сам факт использования сетевых компонентов не доказывает безопасность файла.</p>
    <div class="security-flow" aria-label="Как проверяется файл">
      <span>Файл и подпись</span><b aria-hidden="true">→</b><span>Проверка репутации и поведения</span><b aria-hidden="true">→</b><span>Вердикт антивируса</span>
    </div>
    <h3>Что может вызвать предупреждение</h3>
    <ul class="security-list">
      <li><b>Драйверы и сетевой перехват.</b> Компоненты Zapret могут использовать WinDivert для обработки пакетов. Драйверы и перехват сети привлекают внимание защитного ПО.</li>
      <li><b>Права и системные изменения.</b> Менеджер может запускать службы, менять сетевые настройки и правила брандмауэра. Антивирус учитывает такие действия при анализе поведения.</li>
      <li><b>Подпись и репутация.</b> Новый или неподписанный файл может иметь мало данных о распространении. Разные продукты используют разные методы проверки и могут выдавать разные оценки.</li>
      <li><b>Изменённый файл.</b> Подмена загрузки или вредоносный компонент тоже могут вызвать сигнал. Проверяйте источник каждого файла.</li>
    </ul>
    <details class="security-glossary"><summary>Что означают SHA-256 и PowerShell</summary>
      <div class="security-flow"><span>Файл</span><b>→</b><span>SHA-256 · отпечаток</span><b>→</b><span>Сравнение</span></div>
      <p>SHA-256 вычисляет короткий отпечаток содержимого. Изменение файла меняет отпечаток. Сравнивайте его с суммой из доверенного источника.</p>
      <div class="security-flow"><span>PowerShell</span><b>→</b><span>Команда Get-FileHash</span><b>→</b><span>Сумма файла</span></div>
      <p>PowerShell — оболочка Windows. Команда Get-FileHash читает файл и вычисляет сумму. Сама проверка суммы не запускает файл.</p></details>
    <h3>Как проверить безопасно</h3>
    <ol class="security-list">
      <li>Запишите название обнаружения, путь файла и время события в журнале антивируса. Уточните, какой именно компонент обнаружен.</li>
      <li>Сравните SHA-256 с контрольной суммой, опубликованной доверенным автором релиза. В PowerShell используйте <code>Get-FileHash -Algorithm SHA256</code> с путём к файлу.</li>
      <li>В свойствах файла проверьте цифровую подпись, если она есть. Проверьте имя издателя и действительность подписи. Отсутствие подписи само по себе не подтверждает безопасность.</li>
      <li>При сомнении не запускайте файл. Отправьте образец производителю антивируса, включая Kaspersky, через официальный канал проверки ложных срабатываний. Не передавайте конфиденциальные файлы в публичные сервисы.</li>
    </ol>
    <p class="hint">Обновите базы и повторите проверку. Не отключайте защиту целиком и не добавляйте широкие исключения. При несовпадении суммы удалите сомнительную загрузку и получите файл из доверенного источника.</p>
  `);
}

const SYSTEM_CONSOLE_COMMAND = 'zmc';
// Temporary lock until the v1.4.0-beta.1 release includes zmc.exe.
// Existing browser checks unlock only the UI copy through __ZM_TEST_CLI_UNLOCKED.
const SYSTEM_CLI_LOCKED = window.__ZM_TEST_CLI_UNLOCKED !== true;

function systemLockNote() {
  return SYSTEM_CLI_LOCKED ? '<p class="hint system-lock-note" role="note">Временно недоступно: релиз CLI для этой версии ещё не опубликован.</p>' : '';
}

function systemLockCorners() {
  return SYSTEM_CLI_LOCKED ? '<span class="system-lock-corners" aria-hidden="true"><i></i><i></i><i></i><i></i></span>' : '';
}

function systemLockPanel(panel) {
  if (!SYSTEM_CLI_LOCKED || !panel) return;
  for (const el of panel.querySelectorAll('button, input, select, textarea')) el.disabled = true;
}

function systemConsoleCommandsVisibility(details) {
  const portable = details.dataset.portable === 'true';
  details.hidden = details.dataset.access !== 'true' || (!portable && details.dataset.path !== 'true');
  if (details.hidden) details.open = false;
}

let systemConsoleOperationPending = false;
let systemUseASTRA = true;

function systemConsoleSyncButtons(card) {
  for (const button of card.querySelectorAll('.system-console-setup-actions > button')) {
    button.disabled = SYSTEM_CLI_LOCKED || systemConsoleOperationPending || (button.dataset.ready !== 'true' && !button.dataset.blockReason);
  }
  systemLockPanel(card);
}

function systemConsolePathUpdate(card, path) {
  const valid = path && ['available', 'installed', 'in_path'].every(key => typeof path[key] === 'boolean');
  const reason = key => valid && typeof path[key] === 'string' ? path[key].trim() : '';
  const split = valid && (Object.hasOwn(path, 'install_blocked_reason') || Object.hasOwn(path, 'path_blocked_reason'));
  const commonReason = split ? '' : reason('blocked_reason');
  const installBlock = commonReason || reason('install_blocked_reason');
  const pathBlock = commonReason || reason('path_blocked_reason');
  const ready = !!valid && !pathBlock && path.installed && path.in_path;
  const portable = !!valid && !ready && !!(pathBlock || installBlock);
  const details = card.querySelector('.system-console-details');
  card.dataset.consoleScope = path?.scope === 'user' ? 'user' : 'machine';
  card.querySelector('.system-console-scope').hidden = card.dataset.consoleScope !== 'user';
  details.dataset.path = String(ready);
  details.dataset.portable = String(portable);
  details.querySelector('.system-console-command-help').textContent = portable
    ? 'Без PATH: в cmd откройте папку с zmc.exe и введите zmc. В PowerShell из той же папки: .\\zmc.exe.'
    : 'В новом окне cmd или PowerShell введите zmc. Для просмотра состояния нужен терминал от имени администратора.';
  systemConsoleCommandsVisibility(details);

  const install = card.querySelector('[data-act="consoleCLIInstall"]');
  const addPath = card.querySelector('[data-act="consolePathInstall"]');
  install.dataset.ready = String(!!valid && path.available && !path.installed && !installBlock);
  if (addPath) addPath.dataset.ready = String(!!valid && path.installed && !path.in_path && !pathBlock);
  for (const [button, blocked] of [[install, installBlock], [addPath, pathBlock]]) {
    if (!button) continue;
    button.dataset.blockReason = blocked;
    button.title = blocked ? 'Показать причину и команды без PATH' : '';
  }
  const portableBtn = card.querySelector('[data-act="consolePortablePath"]');
  const portableRemoveBtn = card.querySelector('[data-act="consolePortableRemove"]');
  const portableAvailable = !!valid && path.portable_available === true;
  const portableInPath = portableAvailable && path.portable_in_path === true;
  const portableBlock = portableAvailable ? reason('portable_blocked_reason') : '';
  if (portableBtn) {
    portableBtn.hidden = !portableAvailable || portableInPath;
    portableBtn.dataset.ready = String(portableAvailable && !portableInPath && !portableBlock);
    portableBtn.dataset.blockReason = portableBlock;
    portableBtn.title = portableBlock || '';
  }
  if (portableRemoveBtn) {
    portableRemoveBtn.hidden = !portableAvailable || !portableInPath;
    portableRemoveBtn.dataset.ready = String(portableAvailable && portableInPath && !portableBlock);
    portableRemoveBtn.dataset.blockReason = portableBlock;
    portableRemoveBtn.title = portableBlock || '';
  }
  const pathCommandBox = card.querySelector('.system-console-path-command');
  const pathCommand = card.querySelector('[data-path-command]');
  if (pathCommandBox && pathCommand) {
    const dir = valid && typeof path.portable_dir === 'string' ? path.portable_dir.trim() : '';
    const dirEnv = valid && typeof path.portable_dir_env === 'string' && /^[A-Z][A-Z0-9_]*$/.test(path.portable_dir_env) ? path.portable_dir_env : '';
    const dirRel = dirEnv && typeof path.portable_dir_rel === 'string' && /^[A-Za-z0-9._-]+(?:[\\/][A-Za-z0-9._-]+)*$/.test(path.portable_dir_rel) ? path.portable_dir_rel : '';
    const envTarget = !!(dir && dirEnv && dirRel);
    const showCommand = !!valid && !ready && !portableInPath && !!dir;
    pathCommandBox.hidden = !showCommand;
    pathCommandBox.dataset.dir = envTarget ? `%${dirEnv}%\\${dirRel}` : dir;
    if (showCommand) pathCommand.textContent = systemConsolePathCommand(dir, envTarget ? dirEnv : '', envTarget ? dirRel : '');
  }
  systemConsoleSyncButtons(card);

  const badge = card.querySelector('.system-console-path-status');
  badge.textContent = !valid ? 'Не удалось проверить наличие CLI.'
    : ready ? 'Установлен. В новом окне терминала введите zmc.'
    : valid && path.portable_in_path ? 'Команда zmc добавлена в PATH. В новом окне терминала введите zmc.'
    : path.installed ? 'Установлен. В PATH пока не добавлен.'
    : path.available ? 'CLI не установлен.'
    : 'Для этой сборки нет данных для проверки CLI.';
  const installNote = card.querySelector('#system-console-install-reason');
  const pathNote = card.querySelector('#system-console-path-reason');
  installNote.textContent = installBlock && installBlock !== pathBlock ? 'Установка CLI недоступна. ' + installBlock : '';
  pathNote.textContent = pathBlock ? (pathBlock === installBlock ? pathBlock : 'Добавление в PATH недоступно. ' + pathBlock)
    : valid && !path.installed ? 'Чтобы добавить команду в PATH, сначала установите CLI.' : '';
  installNote.hidden = !installNote.textContent;
  pathNote.hidden = !pathNote.textContent;
  pathNote.classList.toggle('is-blocked', !!pathBlock);
  return !!valid;
}

async function systemConsoleSetup(button, install) {
  if (SYSTEM_CLI_LOCKED || systemConsoleOperationPending || button.disabled) return;
  const card = button.closest('.system-console-card');
  if (!card) return;
  const status = card.querySelector('.system-console-setup-status');
  const blocked = button.dataset.blockReason;
  if (blocked) {
    const details = card.querySelector('.system-console-details');
    const prefix = install ? 'Установить CLI не удалось. ' : 'Добавить в PATH не удалось. ';
    const next = details.hidden
      ? ' Включите «Доступ из консоли», чтобы увидеть команды для отдельного zmc.exe.'
      : ' Ниже открыты команды для отдельного zmc.exe.';
    status.textContent = prefix + next.trimStart();
    if (!details.hidden) details.open = true;
    return;
  }
  if (button.dataset.ready !== 'true') return;
  const useASTRA = systemUseASTRA;
  const scope = card.dataset.consoleScope === 'user' ? 'user' : 'machine';
  systemConsoleOperationPending = true;
  systemConsoleSyncButtons(card);
  status.textContent = '';
  try {
    const allowed = await ZM.confirm(install ? 'Установить CLI?' : 'Добавить в PATH?',
      install
        ? `Программа проверит zmc.exe рядом с запущенным Manager. Если файла нет, скачает его из релиза этой версии. Прямая загрузка через ${useASTRA ? 'ASTRA' : 'стандартный HTTPS'}. ${scope === 'user' ? ' Установка только для текущего пользователя.' : ''} PATH и доступ из консоли не изменятся.`
        : (scope === 'user'
          ? 'Программа добавит проверенный CLI в PATH текущего пользователя. Системный PATH не изменится. Откройте новое окно терминала.'
          : 'Программа добавит папку проверенного CLI в системный PATH для всех пользователей. Файл не будет скачан или заменён. После изменения откройте новое окно терминала.'),
      install ? 'Установить' : 'Добавить');
    if (!allowed || !card.isConnected) return;
    status.textContent = install ? 'Проверяем и устанавливаем CLI…' : 'Добавляем в PATH…';
    const result = await ZM.api(install ? 'console_cli_install' : 'console_path_install', install ? { confirm: true, astra: useASTRA, scope } : { confirm: true, scope });
    if (!card.isConnected) return;
    if (!systemConsolePathUpdate(card, result)) {
      status.textContent = 'Программа не подтвердила состояние CLI.';
    } else {
      status.textContent = (install ? result.installed : result.installed && result.in_path)
        ? '' : install ? 'Установка CLI не подтверждена.' : 'Добавление в PATH не подтверждено.';
    }
  } catch (e) {
    if (card.isConnected) status.textContent = (install ? 'Не удалось установить CLI: ' : 'Не удалось добавить в PATH: ') + e.message;
  } finally {
    systemConsoleOperationPending = false;
    const current = document.querySelector('.system-console-card');
    if (current) systemConsoleSyncButtons(current);
  }
}

async function systemConsolePortableSetup(button) {
  if (SYSTEM_CLI_LOCKED || systemConsoleOperationPending || button.disabled) return;
  const card = button.closest('.system-console-card');
  if (!card) return;
  const status = card.querySelector('.system-console-setup-status');
  if (button.dataset.ready !== 'true') return;
  systemConsoleOperationPending = true;
  systemConsoleSyncButtons(card);
  status.textContent = '';
  try {
    const allowed = await ZM.confirm('Добавить zmc в PATH?',
      'Программа проверит zmc.exe рядом с ZapretManager. Если файла нет, скачает его из релиза этой версии. Затем папка с zmc.exe будет добавлена в PATH текущего пользователя. После этого в новом окне терминала будет доступна команда zmc. Системный PATH не изменится.',
      'Добавить');
    if (!allowed || !card.isConnected) return;
    status.textContent = 'Добавляем zmc в PATH…';
    const result = await ZM.api('console_path_portable_add', { confirm: true, astra: systemUseASTRA });
    if (!card.isConnected) return;
    if (!systemConsolePathUpdate(card, result)) {
      status.textContent = 'Программа не подтвердила PATH.';
    } else {
      status.textContent = result.portable_in_path ? 'Команда zmc добавлена в PATH. Откройте новое окно терминала.' : 'Не удалось подтвердить добавление zmc в PATH.';
    }
  } catch (e) {
    if (card.isConnected) status.textContent = 'Не удалось добавить zmc в PATH: ' + e.message;
  } finally {
    systemConsoleOperationPending = false;
    const current = document.querySelector('.system-console-card');
    if (current) systemConsoleSyncButtons(current);
  }
}

async function systemConsolePortableRemoveSetup(button) {
  if (SYSTEM_CLI_LOCKED || systemConsoleOperationPending || button.disabled) return;
  const card = button.closest('.system-console-card');
  if (!card) return;
  const status = card.querySelector('.system-console-setup-status');
  if (button.dataset.ready !== 'true') return;
  systemConsoleOperationPending = true;
  systemConsoleSyncButtons(card);
  status.textContent = '';
  try {
    const allowed = await ZM.confirm('Удалить zmc из PATH?',
      'Программа уберёт папку zmc.exe из PATH текущего пользователя. Файл zmc.exe останется на диске. Системный PATH не изменится.',
      'Удалить');
    if (!allowed || !card.isConnected) return;
    status.textContent = 'Удаляем zmc из PATH…';
    const result = await ZM.api('console_path_portable_remove', { confirm: true });
    if (!card.isConnected) return;
    if (!systemConsolePathUpdate(card, result)) {
      status.textContent = 'Программа не подтвердила PATH.';
    } else {
      status.textContent = result.portable_in_path ? 'Не удалось подтвердить удаление zmc из PATH.' : 'Команда zmc удалена из PATH. Откройте новое окно терминала.';
    }
  } catch (e) {
    if (card.isConnected) status.textContent = 'Не удалось удалить zmc из PATH: ' + e.message;
  } finally {
    systemConsoleOperationPending = false;
    const current = document.querySelector('.system-console-card');
    if (current) systemConsoleSyncButtons(current);
  }
}

function systemConsolePathCommand(dir, envKey, rel) {
  const target = envKey && rel
    ? `Join-Path $env:${envKey} '${rel.replace(/'/g, "''")}'`
    : `'${dir.replace(/'/g, "''")}'`;
  return `$d=${target}; $p=[Environment]::GetEnvironmentVariable('Path','User'); if ($null -eq $p) { $p='' }; if (($p -split ';') -notcontains $d) { [Environment]::SetEnvironmentVariable('Path', (($p.TrimEnd(';') + ';' + $d).TrimStart(';')), 'User') }`;
}

function systemConsoleCard(access) {
  const available = typeof access?.enabled === 'boolean';
  const on = available && access.enabled;
  const locked = SYSTEM_CLI_LOCKED ? ' disabled' : '';
  const command = `<div class="system-console-command">
      <span class="system-console-label">Открыть справку</span>
      <code class="mono" data-console-command>${SYSTEM_CONSOLE_COMMAND}</code>
      <button type="button" class="btn sm" data-act="consoleCopy" aria-label="Скопировать команду zmc"${locked}>Копировать</button>
    </div>`;
  return card('Консоль', `
    ${systemLockCorners()}${systemLockNote()}
    ${available ? tog('system-console-access', 'Доступ из консоли', 'Разрешает локальные команды чтения. Они не меняют настройки и не запускают службы.', on, 'consoleAccess', null, SYSTEM_CLI_LOCKED) : '<p class="hint">Настройка доступа из консоли недоступна.</p>'}
    <p class="hint"><code>zmc.exe</code> это отдельный консольный клиент. Он работает с запущенной службой или панелью.</p>
    <div class="system-console-path">
      <p class="hint system-console-scope" hidden>Только для текущего пользователя. Системный PATH не меняется.</p>
      <p class="hint system-console-path-status" role="status" aria-atomic="true">Проверяем наличие команды…</p>
      <div class="system-console-setup-actions">
        <button type="button" class="btn" data-act="consoleCLIInstall" aria-describedby="system-console-install-reason system-console-path-reason" disabled>Установить CLI</button>
        <button type="button" class="btn" data-act="consolePortablePath" disabled hidden>Добавить zmc в PATH</button>
        <button type="button" class="btn" data-act="consolePortableRemove" disabled hidden>Удалить zmc из PATH</button>
      </div>
      <div class="system-console-path-command" hidden>
        <span class="system-console-label">Добавить папку zmc в PATH (вставьте в PowerShell)</span>
        <code class="mono" data-path-command></code>
        <button type="button" class="btn sm" data-act="consolePathCopy"${locked}>Копировать</button>
        <p class="hint system-console-path-copy-status" role="status" aria-atomic="true"></p>
      </div>
      <p class="hint system-console-setup-reason is-blocked" id="system-console-install-reason" hidden></p>
      <p class="hint system-console-setup-reason" id="system-console-path-reason" hidden></p>
      <p class="hint system-console-setup-status" role="status" aria-atomic="true"></p>
    </div>
    <p class="system-console-settings-status" role="status" aria-atomic="true"></p>
    <details class="system-console-details" data-access="${on}" data-path="false" hidden><summary>Как запустить zmc</summary>
      <p class="hint system-console-command-help">В новом окне cmd или PowerShell введите zmc.</p>
      ${command}
      <p class="system-console-copy-status" role="status" aria-atomic="true"></p>
    </details>`, null, SYSTEM_CLI_LOCKED ? 'system-console-card system-panel-locked' : 'system-console-card');
}

function astraTrafficState(st) {
  if (!st?.settings) return '<p class="hint">Состояние ASTRA недоступно.</p>';
  const s = st.settings;
  const mode = s.scope === 'all' ? 'Все приложения' : (s.apps || []).join(', ');
  const info = st.running ? (s.quic_vpn ? 'TCP напрямую · UDP 443 через VPN' : s.solo ? 'Без VPN и Zapret' : st.exit === 'VPN' ? 'Выход через VPN' : 'Прямой выход') : (st.reason === 'Выключено' ? 'Маршруты без ASTRA' : st.reason || '');
  const m = st.metrics;
  return `<div class="astra-summary">${badge(st.running ? 'ok' : s.scope ? 'warn' : '', st.running ? 'Работает' : s.scope ? 'Пауза' : 'Выкл.')}
    <span>${esc(info)}</span></div>
    ${mode ? `<p class="hint">Правило · ${esc(mode)}</p>` : ''}
    ${m ? `<p class="hint">Сейчас через ASTRA · ${esc((st.programs || []).join(', ') || 'нет подтверждённых программ')}</p>
      <div class="kv"><span>Соединения</span><span>${m.active} сейчас · ${m.opened} всего</span>
      <span>Разделено ClientHello</span><span>${m.fragmented}</span>
      <span>Получено / отправлено</span><span>${(m.received/1048576).toFixed(2)} / ${(m.sent/1048576).toFixed(2)} МиБ</span>
      ${s.udp ? `<span>UDP ↑ / ↓</span><span>${m.udp_sent} / ${m.udp_received} пакетов</span><span>Потоки UDP</span><span>${m.udp_active} сейчас · ${m.udp_opened} всего</span>` : ''}
      <span>Ошибки TCP / UDP</span><span>${m.failed} / ${m.udp_failed || 0}</span></div>` : ''}`;
}

function astraTrafficCard(st) {
  const s = st?.settings || {};
  return card('ASTRA для Windows <span class="astra-beta">BETA</span>', `<div id="astra-state" role="status">${astraTrafficState(st)}</div>
    <p class="hint">Опытный режим обхода DPI. ASTRA разделяет подходящие ClientHello на порту 443. Сертификат проверяет приложение.</p>
    ${field('Область действия', sel('astra-scope', [['apps','Выбранные приложения'],['all','Все приложения'],['solo','Только ASTRA · весь ПК'],['quic','ASTRA + VPN для UDP 443']], s.quic_vpn ? 'quic' : s.solo ? 'solo' : s.scope || 'apps', 'astraScope'))}
    <div id="astra-programs" ${s.scope === 'all' ? 'hidden' : ''}>
      ${field('Имена программ, по одному в строке', `<textarea id="astra-apps" rows="2" spellcheck="false" maxlength="8192" placeholder="chrome.exe">${esc((s.apps || []).join('\n'))}</textarea>`)}
      <div class="zm-actions">${btn('astraList','Выбрать из запущенных','sm')}<span id="astra-picker"></span></div>
    </div>
    <p class="hint" id="astra-solo-info" ${s.solo && !s.quic_vpn ? '' : 'hidden'}>Выход в интернет напрямую. Manager приостановит VPN и Zapret. Правила «Через VPN» будут блокировать соединения, «Через Zapret» перейдут на ASTRA. Прямые исключения сохранятся.</p>
    <p class="hint" id="astra-mode-info" ${s.solo ? 'hidden' : ''}>Правило действует после списков и исключений. ${(st?.saved_vpn ?? st?.vpn) ? 'Выход через VPN.' : 'Выход напрямую.'} ${st?.zapret ? 'Включённый Zapret может влиять на результат.' : ''}</p>
    <p class="hint" id="astra-quic-info" ${s.quic_vpn ? '' : 'hidden'}>Для всего ПК. TCP через ASTRA напрямую. UDP 443, включая HTTP/3, через ASTRA и VPN. Остальной UDP напрямую. Zapret приостановлен. Исключения и список «Через VPN» имеют приоритет. Нужен VPN с поддержкой UDP.</p>
    <div id="astra-options" ${s.quic_vpn ? 'hidden' : ''}>
    ${tog('astra-udp','Передавать UDP через ASTRA','Включая QUIC и HTTP/3. Для выхода через VPN нужен сервер с поддержкой UDP.',!!s.udp,'astraOption')}
    ${tog('astra-tcp','Отклонять UDP 443','Имеет приоритет над передачей UDP. Браузер сможет перейти на TCP, другие программы могут потерять связь.',s.tcp_only,'astraOption')}
    </div>
    <div class="zm-actions">${btn('astraApply',s.scope ? 'Применить' : 'Включить ASTRA','pri')}${s.scope ? btn('astraOff','Отключить и вернуть маршруты') : ''}${btn('astraRefresh','Обновить','sm')}</div>`, null, 'astra-traffic');
}

async function applyAstraTraffic(b, off) {
  const quic = !off && val('astra-scope') === 'quic';
  const solo = quic || (!off && val('astra-scope') === 'solo');
  const scope = off ? 'off' : solo ? 'all' : val('astra-scope');
  const udp = quic || (!off && val('astra-udp'));
  const apps = scope === 'apps' ? val('astra-apps').split(/\r?\n/).map(x=>x.trim()).filter(Boolean).join('\n') : '';
  const tcp_only = !off && !quic && val('astra-tcp');
  if (scope === 'apps' && !apps) { ZM.toast('Выберите приложение или введите имя .exe','err'); return; }
  const who = scope === 'all' ? 'всех приложений' : esc(apps.split('\n').join(', '));
  if (!await ZM.confirm(off ? 'Отключить ASTRA?' : 'Применить ASTRA для Windows?',
    (off ? 'Manager удалит правила ASTRA и вернёт обычные маршруты.' :
    quic ? '<b>Изменятся маршруты всего ПК, в том числе после перезапуска Windows.</b> TCP пойдёт через ASTRA напрямую, UDP 443 через ASTRA и VPN, прочий UDP напрямую. TUN Mihomo будет обрабатывать DNS. Исключения и правила «Через VPN» сохранятся. Zapret будет приостановлен.' :
    (solo ? '<b>Весь ПК перейдёт на прямой выход без VPN и Zapret до отключения режима, включая перезапуск Windows.</b> Адреса из списка «Через VPN» будут заблокированы. ' : '') +
    `Manager сохранит правило ${udp ? 'TCP и UDP' : 'TCP'} для ${who} и включит TUN Mihomo с обработкой DNS. ${tcp_only ? 'UDP 443 будет отклонён.' : ''}`) +
    ' При перезапуске маршрутов возможен короткий обрыв связи.', off ? 'Отключить' : 'Применить')) return;
  await ZM.call('astra_desktop_set',{scope,apps,tcp_only,udp,solo,...(quic ? {quic_vpn:true} : {}),confirm:true},{title:'ASTRA для Windows',busy:b,mode:'modal'});
}

ZM.page('system', {
  title: 'Система',
  async render() {
    const [s, i, consoleAccess, astraState] = await Promise.all([ZM.api('system_status'), ZM.api('sysinfo'), ZM.api('console_access_get').catch(() => null), ZM.api('astra_desktop_status').catch(() => null)]);
    return `${selfBanner()}
    <div class="page-card-stacks system-card-stacks">
      <section class="page-card-stack" aria-label="Обзор системы">
        ${card('Режим интерфейса', `<p class="hint">Выберите простой интерфейс с подсказками или расширенный со всеми подробными настройками. Переключение применяется сразу.</p>
      <div class="zm-actions"><button class="btn ${ZM.uiMode === 'simple' ? 'on' : ''}" data-act="uiModeSelect" data-mode="simple">Простой</button><button class="btn ${ZM.uiMode !== 'simple' ? 'on' : ''}" data-act="uiModeSelect" data-mode="advanced">Расширенный</button></div>`)}
        ${astraTrafficCard(astraState)}
        ${systemConsoleCard(consoleAccess)}
        ${card('ASTRA Native', `${systemLockCorners()}${systemLockNote()}<p class="hint">Версия ${esc(s.astra_revision || 'не определена')}</p>
          ${tog('astra-use', 'Загрузка CLI через ASTRA', 'Для прямого подключения к серверу файлов GitHub. Выбор действует до перезагрузки панели. Настроенный HTTPS-прокси сохраняет приоритет.', systemUseASTRA, 'astraUse', null, SYSTEM_CLI_LOCKED)}
          <p class="hint">Проверка создаёт защищённое соединение на этом компьютере без доступа к интернету.</p>
          <div class="zm-actions"><button class="btn" data-act="astraCheck"${SYSTEM_CLI_LOCKED ? ' disabled' : ''}>Проверить ASTRA</button></div>
          <p class="hint" id="astra-check-result" role="status" aria-atomic="true"></p>`, null, SYSTEM_CLI_LOCKED ? 'system-panel-locked' : '')}

        ${card('Компьютер', `<div class="kv">
        <span>Система</span><span>${esc(i.os)} ${esc(i.build)}</span><span>Имя</span><span>${esc(i.host)}</span>
        <span>Время</span><span>${esc(s.time)}</span><span>Работает</span><span>${dur(i.uptime)}</span>
        <span>Папка данных</span><span class="mono">${esc(i.base)}</span><span>Панель</span><span class="mono">http://127.0.0.1:${s.port}</span>
        <span>Служба</span><span>${s.service ? badge('ok', 'установлена, автозапуск') : badge('warn', 'не установлена')}</span>
        <span>Режим работы</span><span>${s.host_mode === 'console' ? 'Трей (без окна)' : s.host_mode === 'service' ? 'Служба Windows' : '—'}</span></div>
        <p class="hint">${s.host_mode === 'console' ? 'Программа живёт в значке у часов: клик открывает панель, в меню значка — Zapret, VPN и «Выключить всё». Окна у программы нет.' : 'Программа работает службой Windows в фоне; управление — значок в трее и эта панель.'}</p>
        <div class="zm-actions">${btn('conn', 'Проверить связь')}${btn('time', 'Синхронизировать время')}${s.host_mode === 'console' ? btn('tosvc', 'Работа без значка (служба)') : ''}<span id="connRes" class="muted"></span></div>`)}
        ${ZMMini.health({ title: 'Состояние системы', optional: true, items: [
      { label: 'Служба', state: s.service ? 'ok' : 'warn', sub: s.service ? 'установлена, автозапуск' : 'не установлена' },
      { label: 'Режим работы', state: 'ok', sub: s.host_mode === 'console' ? 'трей, без окна' : s.host_mode === 'service' ? 'служба Windows' : 'неизвестно' },
      { label: 'Блокировка QUIC', state: s.quic_blocked ? 'ok' : 'off', sub: s.quic_blocked ? 'UDP 443 и 80 заблокированы' : 'выключена' },
      { label: 'IPv6 в Zapret', state: s.ipv6_enabled ? 'ok' : 'off', sub: s.ipv6_enabled ? 'включён' : 'выключен' },
      { label: 'Expert mode', state: s.expert_mode ? 'warn' : 'off', sub: s.expert_mode ? 'опасные сочетания разрешены' : 'выключен' },
      { label: 'Версия', state: ZM.self && ZM.self.newer ? 'warn' : 'ok', sub: (i.version || 'нет данных') + (ZM.self && ZM.self.newer ? ' · доступна ' + ZM.self.latest : '') },
    ] })}
        ${card('Zapret Manager', `<div class="zm-row">Версия <b>${esc(i.version)}</b>${ZM.self ? (ZM.self.newer ? ' ' + badge('warn', 'доступна ' + ZM.self.latest) : ZM.self.latest ? ' ' + badge('ok', 'последняя') : '') : ''}</div>
      <div class="zm-actions">${ZM.self && ZM.self.newer ? `<button class="btn pri" data-selfupd="1">Обновить до ${esc(ZM.self.latest)}</button>` : ''}${btn('selfchk', 'Проверить обновления')}</div>`)}
        ${card('Версии компонентов', `<div id="vers">${ZM.versCache ? versTable(ZM.versCache) : '<p class="hint">Нажмите «Проверить», чтобы сравнить с последними релизами.</p>'}</div>`, btn('vers', 'Проверить', 'sm'))}
        ${card('Списки и блобы', await listsHtml())}
        ${ZMMini.actions({ title: 'Быстрые переходы', optional: true, links: [
      { href: '#appearance', label: 'Оформление', sub: 'тема, блоки, значок' },
      { href: '#architecture', label: 'Устройство Zapret', sub: 'как всё работает внутри' },
      { href: '#monitor', label: 'Пинг приложений', sub: 'задержка программ' },
      { href: '#dash', label: 'Дашборд', sub: 'общее состояние компонентов' },
    ] })}
      </section>
      <section class="page-card-stack" aria-label="Обслуживание системы">
        ${card('Сеть и Zapret', `
        ${tog('q', 'Блокировать QUIC (UDP 443 и 80)', 'Браузеры перейдут с QUIC на TCP, который обрабатывает Zapret. Правила «ZM Block…» в брандмауэре Windows', s.quic_blocked, 'quic')}
        ${tog('v6', 'IPv6 в Zapret', 'Включайте, только если провайдер даёт рабочий IPv6', s.ipv6_enabled, 'ipv6')}
        ${tog('ex', 'Expert mode', 'Разрешает одновременно Zapret и Zapret2 и прочие опасные сочетания', s.expert_mode, 'expert')}`)}
        ${card('Зеркало GitHub', `<p class="hint">Если github.com и raw.githubusercontent.com открываются медленно или не открываются, загрузки пойдут через прокси-зеркало.</p>
        ${field('Источник загрузок', sel('mir', s.mirrors.map(m => [m.ID, m.Name]), s.mirror))}
        <div class="zm-actions">${btn('mirror', 'Применить')}</div>`)}
        ${card('Резервная копия настроек', `<div id="bkp">${await backupsHtml()}</div>
      <div class="zm-actions">${btn('bkcreate', 'Создать копию', 'pri')}${btn('bkup', 'Загрузить копию (.zmb)')}<input type="file" id="bkfile" accept=".zmb,.zip" hidden></div>
      <p class="hint">Копия — файл .zmb: настройки, стратегии и конфиги туннелей AmneziaWG. Перед рискованными действиями (восстановление, обновление программы, удаление Zapret) панель делает автобэкап сама; автоматических копий хранится 5. Перед восстановлением видны различия с текущими настройками.</p>`)}
        ${await updCardHtml(s.host_mode)}
        ${card('Журналы', `<div class="grid-btns">${[['manager', 'Zapret Manager'], ['winws', 'winws'], ['winws2', 'winws2'], ['mihomo', 'Mihomo'], ['byedpi', 'ByeDPI'], ['tg-go', 'TG (Go)'], ['tg-rs', 'TG (Rust)']].map(([n, t]) => btn('log', t, '', { n })).join('')}</div>`)}
        ${card('Удаление', `<p>Удалит Zapret Manager и все компоненты, вернёт DNS адаптеров, hosts-блоки останутся, правила брандмауэра и системный прокси будут убраны.</p>
      <div class="zm-actions">${btn('uninstall', 'Удалить Zapret Manager полностью', 'dng')}</div>`)}
        <details class="system-security-details"><summary>Почему антивирус может предупреждать и состояние защиты</summary><div id="security-info">Проверяем сведения Windows…</div>${systemAntivirusCard()}</details>
      </section>
    </div>`;
  },
  mounted(el) {
    for (const panel of el.querySelectorAll('.system-panel-locked')) systemLockPanel(panel);
    const card = el.querySelector('.system-console-card');
    if (!card) return;
    ZM.api('console_path_get').then(path => {
      if (card.isConnected) systemConsolePathUpdate(card, path);
    }).catch(() => {
      if (card.isConnected) systemConsolePathUpdate(card, null);
    });
  },
  act: {
    astraScope(b) {
      document.getElementById('astra-programs').hidden = b.value !== 'apps';
      document.getElementById('astra-solo-info').hidden = b.value !== 'solo';
      document.getElementById('astra-mode-info').hidden = b.value === 'solo' || b.value === 'quic';
      document.getElementById('astra-quic-info').hidden = b.value !== 'quic';
      document.getElementById('astra-options').hidden = b.value === 'quic';
      if (b.value === 'solo') document.getElementById('astra-udp').checked = true;
    },
    astraApply(b) { return applyAstraTraffic(b, false); },
    astraOff(b) { return applyAstraTraffic(b, true); },
    async astraRefresh(b) {
      const area = document.getElementById('astra-state');
      b.disabled = true;
      try {
        const st = await ZM.api('astra_desktop_status');
        if (area.isConnected) area.innerHTML = astraTrafficState(st);
      } catch { ZM.toast('Не удалось получить состояние ASTRA','err'); }
      finally { b.disabled = false; }
    },
    async astraList(b) {
      const picker = document.getElementById('astra-picker');
      b.disabled = true;
      try {
        const list = await ZM.api('vpn_apps');
        if (!picker.isConnected) return;
        const names = (list.running || []).map(x=>x.exe).filter(n=>/\.exe$/i.test(n) && !/^(mihomo|winws2?|zapretmanager)\.exe$/i.test(n));
        picker.innerHTML = names.length ? sel('astra-program', [['','Добавить программу…'], ...names], '', 'astraAdd') : 'Нет запущенных программ';
      } catch { ZM.toast('Не удалось получить список программ','err'); }
      finally { b.disabled = false; }
    },
    astraAdd(b) {
      const area = document.getElementById('astra-apps');
      if (b.value) area.value = [...new Set([...area.value.split('\n'),b.value].map(n=>n.trim().toLowerCase()).filter(Boolean))].join('\n');
      b.value = '';
    },
    astraUse(b) { if (SYSTEM_CLI_LOCKED) return; systemUseASTRA = b.checked; },
    async astraCheck(b) {
      if (SYSTEM_CLI_LOCKED) return;
      const status = document.getElementById('astra-check-result');
      status.textContent = 'Проверяем локальное соединение…';
      let failure = '';
      const result = await ZM.call('astra_check', {}, {
        title: 'Проверка ASTRA', mode: 'modal', busy: b, reload: false,
        onFailure(st) { failure = st.error || 'Проверка ASTRA не пройдена.'; return true; }
      });
      if (status.isConnected) status.textContent = failure || (result?.job === 'astra_check' && !result.recovered
        ? 'Локальная проверка пройдена. Соединение защищено TLS 1.3.'
        : 'Проверка не подтверждена. Подробности в журнале.');
    },
    async consoleAccess(b) {
      if (SYSTEM_CLI_LOCKED) return;
      const card = b.closest('.system-console-card');
      const status = card.querySelector('.system-console-settings-status');
      const details = card.querySelector('.system-console-details');
      const requested = b.checked;
      const previous = details.dataset.access === 'true';
      b.disabled = true;
      status.textContent = 'Сохранение…';
      try {
        const response = await ZM.api('console_access_set', { enabled: requested });
        if (typeof response?.enabled !== 'boolean') throw Error('Нет подтверждения от программы.');
        if (!b.isConnected) return;
        b.checked = response.enabled;
        details.dataset.access = String(response.enabled);
        systemConsoleCommandsVisibility(details);
        status.textContent = response.enabled ? 'Доступ включён.' : 'Доступ выключен.';
      } catch (e) {
        if (!b.isConnected) return;
        b.checked = previous;
        status.textContent = 'Не удалось сохранить: ' + e.message;
      } finally {
        if (b.isConnected) b.disabled = false;
      }
    },
    consoleCLIInstall(b) { return systemConsoleSetup(b, true); },
    consolePathInstall(b) { return systemConsoleSetup(b, false); },
    consolePortablePath(b) { return systemConsolePortableSetup(b); },
    consolePortableRemove(b) { return systemConsolePortableRemoveSetup(b); },
    async consolePathCopy(b) {
      if (SYSTEM_CLI_LOCKED) return;
      const card = b.closest('.system-console-card');
      const code = card?.querySelector('[data-path-command]');
      const status = card?.querySelector('.system-console-path-copy-status');
      if (!code || !status || !code.textContent) return;
      try {
        await navigator.clipboard.writeText(code.textContent);
        status.textContent = 'Команда скопирована.';
      } catch {
        status.textContent = 'Не удалось скопировать. Выделите команду вручную.';
      }
    },
    async consoleCopy(b) {
      if (SYSTEM_CLI_LOCKED) return;
      const card = b.closest('.system-console-card');
      const details = card?.querySelector('.system-console-details');
      if (!details || details.hidden || !details.open) return;
      const status = details.querySelector('.system-console-copy-status');
      try {
        await navigator.clipboard.writeText(SYSTEM_CONSOLE_COMMAND);
        if (status?.isConnected) status.textContent = 'Команда скопирована.';
      } catch {
        if (!status?.isConnected) return;
        const code = details.querySelector('[data-console-command]');
        const selection = window.getSelection();
        if (selection && code) {
          const range = document.createRange();
          range.selectNodeContents(code);
          selection.removeAllRanges();
          selection.addRange(range);
          status.textContent = 'Буфер недоступен. Команда выделена, нажмите Ctrl+C.';
        } else {
          status.textContent = 'Не удалось скопировать. Выделите команду вручную.';
        }
      }
    },
    async uiModeSelect(b) {
      if (b.dataset.mode === ZM.uiMode) return;
      const r = await ZM.setUIMode(b.dataset.mode).catch(e => { ZM.toast(e.message, 'err'); return null; });
      if (!r) return;
      ZM.toast('Режим интерфейса изменён', 'ok');
    },
    async bkcreate() {
      const name = await ZM.prompt('Новая резервная копия', 'Имя копии (можно оставить пустым)', '');
      if (name === null) return;
      if (await ZM.call('backup_create', { name }, { ok: 'Копия создана', reload: false }))
        document.getElementById('bkp').innerHTML = await backupsHtml();
    },
    bkup() {
      const i = document.getElementById('bkfile');
      i.onchange = () => {
        const f = i.files[0]; if (!f) return;
        if (f.size > 8 * 1024 * 1024) return ZM.toast('Файл больше 8 МБ — это не копия настроек', 'err');
        const rd = new FileReader();
        rd.onload = async () => {
          const r = await ZM.api('backup_preview', { data: rd.result }).catch(e => { ZM.toast(e.message, 'err'); return null; });
          if (r) backupPreviewModal(r);
        };
        rd.readAsDataURL(f);
      };
      i.click();
    },
    async bkdown(b) {
      const r = await ZM.api('backup_export', { name: b.dataset.f }).catch(e => { ZM.toast(e.message, 'err'); return null; });
      if (!r) return;
      const bin = atob(r.b64); const arr = new Uint8Array(bin.length);
      for (let k = 0; k < bin.length; k++) arr[k] = bin.charCodeAt(k);
      const a = document.createElement('a');
      a.href = URL.createObjectURL(new Blob([arr], { type: 'application/octet-stream' }));
      a.download = r.filename; a.click();
      setTimeout(() => URL.revokeObjectURL(a.href), 5000);
    },
    async bkprev(b) {
      const nav=ZM.navigationEpoch,render=ZM.renderEpoch,name=b.dataset.f;
      const current=()=>ZM.cur==='system'&&ZM.navigationEpoch===nav&&ZM.renderEpoch===render;
      const r = await ZM.api('backup_preview', { name }).catch(e => { if(current())ZM.toast(e.message, 'err'); return null; });
      if (r && current()) { r._file = name; backupPreviewModal(r); }
    },
    async bkdel(b) {
      if (!await ZM.confirm('Удалить копию?', 'Файл копии будет удалён безвозвратно.', 'Удалить', true)) return;
      if (await ZM.call('backup_delete', { name: b.dataset.f }, { ok: 'Копия удалена', reload: false }))
        document.getElementById('bkp').innerHTML = await backupsHtml();
    },
    updsave() { ZM.call('upd_set', { check_h: +val('updchk'), night: val('updngt'), time: val('updtime') }, { ok: 'Расписание сохранено' }); },
    async selfchk(b) {
      const nav=ZM.navigationEpoch,render=ZM.renderEpoch;
      const progress=ZM.beginActionProgress('Проверяем обновления…');
      b.disabled=true;
      try{
        ZM.self=await ZM.api('self_check',{force:true});
        ZM.toast(ZM.self.newer?'Доступна версия '+ZM.self.latest:'У вас последняя версия','ok');
        if(ZM.cur==='system'&&ZM.navigationEpoch===nav&&ZM.renderEpoch===render)await ZM.refresh();
        ZM.pollDash();
      }catch(e){ZM.toast(e.message,'err');}
      finally{b.disabled=false;progress.end();}
    },
    async conn() {
      const o = document.getElementById('connRes'); o.innerHTML = '<span class="spin"></span>';
      const c = await ZM.api('connectivity').catch(() => null);
      o.innerHTML = c ? `IPv4: ${c.ipv4_ok ? c.ipv4_ms + ' мс' : 'нет'} · IPv6: ${c.ipv6_ok ? c.ipv6_ms + ' мс' : 'нет'}` : 'ошибка';
    },
    time() { ZM.call('time_sync', {}, { ok: 'Время синхронизировано' }); },
    async tosvc() {
      if (!await ZM.confirm('Перейти в режим службы?', 'Zapret Manager продолжит работать службой Windows в фоне, значок в трее останется. Панель закроется и переподключится через несколько секунд.', 'Перейти в службу')) return;
      try { await ZM.api('host_to_service'); } catch (e) { /* the answer may race the host exit — that is fine */ }
      ZM.toast('Переключаемся в службу: панель переподключится через несколько секунд', 'ok');
    },
    quic(b) { ZM.call('quic_toggle', {}, { ok: b.checked ? 'QUIC заблокирован' : 'QUIC разблокирован' }); },
    ipv6() { ZM.call('ipv6_toggle', {}, { ok: 'Готово' }); },
    expert() { ZM.call('expert_toggle', {}, { ok: 'Готово' }); },
    mirror() { ZM.call('mirror_set', { id: val('mir') }, { ok: 'Источник загрузок изменён' }); },
    log(b) { logViewer(b.dataset.n); },
    async vers(b) {
      const current=document.getElementById('vers');
      const r=await ZM.call('versions',{refresh:true},{title:'Проверяем версии компонентов…',busy:b,reload:false});
      if(!r)return;
      ZM.versCache=r.items;
      if(current?.isConnected)current.innerHTML=versTable(r.items);
    },
    async uninstall() {
      if (!await ZM.confirm('Удалить Zapret Manager?', 'Будут остановлены и удалены Zapret, Zapret2, прокси, Mihomo и служба. Настройки сети вернутся к исходным.', 'Удалить всё', true)) return;
      if (!await ZM.confirm('Точно?', 'Отменить это нельзя.', 'Да, удалить', true)) return;
      ZM.call('uninstall_all', {}, { title: 'Удаление Zapret Manager', mode: 'auto' });
    },
  },
});

// ---------- резервная копия и расписание обновлений (П11) ----------
// Подписи скачиваемых данных (П12): когда список скачан и сколько в нём
// стратегий; без локальной копии работает встроенный набор.
async function listsHtml() {
  const r = await ZM.api('lists_info').catch(() => null);
  if (!r) return '<p class="hint">Не удалось прочитать состояние списков.</p>';
  const rows = (r.lists || []).map(li => row(esc(li.name),
    li.at ? `скачан ${when(li.at)} · стратегий: ${li.count}` : `встроенный набор · стратегий: ${li.count}`)).join('');
  const b = r.blobs || {};
  return `${rows}${row('Блобы Zapret2', `включено ${b.enabled || 0} из ${b.total || 0} · файлов на месте: ${b.have || 0}`)}
    <p class="hint">Списки обновляются кнопками на странице Zapret; блобы проверяются и докачиваются в карточке «Блобы» на странице Zapret2.</p>`;
}

async function backupsHtml() {
  const r = await ZM.api('backup_list').catch(() => ({ items: [] }));
  const items = r.items || [];
  if (!items.length) return '<p class="hint">Копий пока нет — создайте первую кнопкой ниже.</p>';
  return `<ul class="bkp-list">${items.map(b => `
    <li class="bkp-record">
      <div class="bkp-summary"><strong>${esc(b.name)}</strong>${b.auto ? ' ' + badge('warn', 'авто') : ''}<small class="muted">${b.files} файлов · Zapret Manager ${esc(b.app || '—')}</small></div>
      <div class="bkp-meta"><span>${when(b.created)}</span><span>${bytes(b.size)}</span></div>
      <div class="zm-actions bkp-actions">${btn('bkdown', 'Скачать', 'sm', { f: b.file })} ${btn('bkprev', 'Различия и восстановление', 'sm', { f: b.file })} ${uiIconButton('bkdel', 'close', 'Удалить резервную копию', 'sm dng', { f: b.file })}</div>
    </li>` ).join('')} </ul>`;
}

// backupPreviewModal shows the diff of a copy against the current settings
// and offers the restore (an auto-backup of the current state is made first).
function backupPreviewModal(r) {
  const names = { new: ['ok', 'новый'], changed: ['warn', 'изменится'], same: ['', 'совпадает'], removed: ['bad', 'удалится'] };
  const rows = (r.diff || []).map(x => `<tr><td class="mono">${esc(x.path)}</td><td>${names[x.status] ? badge(names[x.status][0], names[x.status][1]) : esc(x.status)}</td><td>${x.status === 'new' ? '—' : bytes(x.cur_size)}</td><td>${x.status === 'removed' ? '—' : bytes(x.new_size)}</td></tr>`).join('');
  const d = ZM.modal(`<h3>Резервная копия: ${esc(r.info.name)}</h3>
    <p class="muted">Создана ${when(r.info.created)} · Zapret Manager ${esc(r.info.app || '—')} · файлов: ${r.info.files}</p>
    <p class="muted">Что произойдёт при восстановлении (перед ним панель сделает автобэкап текущего состояния):</p>
    <div class="scroll" style="max-height:300px;overflow:auto"><table class="zm"><tr><th>Файл</th><th></th><th>Сейчас</th><th>Станет</th></tr>${rows}</table></div>
    <div class="zm-actions"><button class="btn" data-x="no">Закрыть</button><button class="btn pri" data-x="yes">Восстановить</button></div>`);
  d.addEventListener('click', async e => {
    const x = e.target.dataset.x; if (!x) return;
    ZM.closeModal();
    if (x !== 'yes') return;
    if (!await ZM.confirm('Восстановить настройки?', 'Текущие настройки будут заменены копией, компоненты переприменятся. Автобэкап текущего состояния делается автоматически.', 'Восстановить')) return;
    await ZM.call('backup_restore', r.id ? { id: r.id, expectedRevision: r.expected_revision } : { name: r._file, expectedRevision: r.expected_revision }, { title: 'Восстановление настроек', mode: 'auto' });
  });
}

async function updCardHtml(hostMode) {
  const u = await ZM.api('upd_get').catch(() => null);
  if (!u) return '';
  return card('Обновления по расписанию', `
    ${hostMode === 'console' ? '<p class="hint">В режиме трея ночное автообновление только уведомляет: строка о доступном обновлении появится в событиях на дашборде, а применить его можно здесь, вручную.</p>' : ''}
    ${field('Проверка версий', sel('updchk', [[0, 'Только при открытии панели'], [6, 'Каждые 6 часов'], [12, 'Каждые 12 часов'], [24, 'Раз в сутки']], u.check_h))}
    ${tog('updngt', 'Ночные автообновления', 'В заданное время панель обновит компоненты и себя, если вышли новые версии. Каждый шаг пишется в журнал ниже и в события на дашборде; перед обновлением делается автобэкап настроек', u.night, 'updntog')}
    ${field('Время ночного обновления', `<input type="text" id="updtime" value="${esc(u.time || '04:40')}" style="width:90px" placeholder="04:40">`)}
    <div class="zm-actions">${btn('updsave', 'Сохранить', 'pri')}<span class="muted">${u.last_check ? 'Последняя проверка по расписанию: ' + when(u.last_check) : 'Проверок по расписанию ещё не было'}</span></div>
    <pre class="log" style="max-height:180px;overflow:auto">${(u.log || []).map(esc).join('\n') || 'Журнал обновлений пуст'}</pre>`);
}
