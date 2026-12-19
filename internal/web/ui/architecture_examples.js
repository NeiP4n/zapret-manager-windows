'use strict';

// All scenarios are deterministic and local. No service, settings or network access.
const ArchitectureLab = (() => {
  const icons = {
    app: '<rect x="3" y="4" width="26" height="19" rx="3"/><path d="M3 10h26M8 7h1m3 0h1m3 16v5m-6 0h12"/>',
    engine: '<rect x="6" y="6" width="20" height="20" rx="4"/><path d="M11 3v3m10-3v3m-10 20v3m10-3v3M3 11h3m-3 10h3m20-10h3m-3 10h3M12 12h8v8h-8z"/>',
    filter: '<path d="M4 5h24L19 17v8l-6 3V17zM10 12h12"/>',
    server: '<rect x="4" y="4" width="24" height="10" rx="2"/><rect x="4" y="18" width="24" height="10" rx="2"/><path d="M9 9h1m5 0h8M9 23h1m5 0h8"/>',
    world: '<circle cx="16" cy="16" r="13"/><ellipse cx="16" cy="16" rx="6" ry="13"/><path d="M3 16h26M6 8h20M6 24h20"/>',
    route: '<path d="M5 25h5c8 0 7-18 15-18h3m-5-4 5 4-5 4M5 7h5c2 0 3 2 4 4m4 10c2 3 3 4 7 4h3m-5-4 5 4-5 4"/>',
    lock: '<rect x="5" y="13" width="22" height="16" rx="3"/><path d="M10 13V9a6 6 0 1 1 12 0v4m-6 6v4"/>',
    disk: '<ellipse cx="16" cy="7" rx="11" ry="4"/><path d="M5 7v18a11 4 0 0 0 22 0V7M5 16a11 4 0 0 0 22 0"/>'
  };
  function icon(name, cls='') {
    return `<svg viewBox="0 0 32 32" width="32" height="32" aria-hidden="true"><g class="${cls}">${icons[name]}</g></svg>`;
  }
  const action = (id, name, extra='') => `<button type="button" class="btn" data-lab="${id}" ${extra}>${name}</button>`;
  const choices = labels => `<div class="codex-lab-choices">${labels.map((v,i)=>action(i,v,'aria-pressed="'+(i===0)+'"')).join('')}</div>`;
  const toggle = (id, text, checked=false) => `<label><input type="checkbox" data-option="${id}" ${checked?'checked':''}> ${text}</label>`;
  const meter = (label, max, value, min=0) => `<label class="codex-lab-range">${label}<input type="range" min="${min}" max="${max}" value="${value}" data-slider></label>`;
  const strip = rows => `<div class="codex-lab-strip">${rows.map(([name,value,ok])=>
    `<div data-state="${ok==null?'idle':ok?'yes':'no'}"><small>${name}</small><strong>${value}</strong></div>`).join('')}</div>`;
  const log = lines => `<ol class="codex-lab-log">${lines.map(t=>`<li>${t}</li>`).join('')}</ol>`;
  const scenarios = [
    {
      title:'Закроем панель. Что продолжит работать?',
      tools:`<div class="codex-example-outcomes">${['Всё запущено','Закрыть панель','Остановить службу'].map((v,i)=>
        action(i,v,'data-example-stage="'+[0,2,3][i]+'" aria-pressed="'+(i===0)+'"')).join('')}</div>`,
      run(i) {
        const running=i!==2;
        const nodes=[['app','Панель',i!==1,'Открыта','Закрыта'],['engine','Служба',running,'Работает','Остановлена'],
          ['disk','Настройки',true,'На диске'],['filter','winws',running,'Работает','Остановлен']];
        return [`<div class="codex-lab-system">${nodes.map(([pic,name,on,yes,no])=>`<div data-on="${on}">${icon(pic,'example-node')}<b>${name}</b><small>${on?yes:no}</small></div>`).join('')}</div>`,
          ['Панель показывает состояние. Служба читает настройки с диска и запускает winws. Данные сайта через панель не проходят.',
           'Исчезло только окно управления. Служба и winws остались в памяти, поэтому обработка пакетов продолжается.',
           'При штатной остановке служба завершает winws. Открытая страница теряет связь с менеджером. Сохранённая стратегия остаётся на диске.'][i]];
      }
    },
    {
      title:'Почему страница ждёт одну потерянную часть?',
      tools:meter('Максимум букв в части',8,3,1)+toggle('loss','Потерять часть')+toggle('retry','Повторить отправку'),
      run(_,options,size) {
        const word='СТРАНИЦА', chunks=[];
        for(let i=0;i<word.length;i+=size) chunks.push(word.slice(i,i+size));
        const lost=Math.floor(chunks.length/2), waiting=options.loss&&!options.retry;
        const parts=chunks.map((s,i)=>{
          const gap=waiting&&i===lost;
          return `<span class="${gap?'codex-lab-missing':''}"><small>${i+1}</small>${gap?'?'.repeat(s.length):s}</span>`;
        }).join('');
        const prefix=waiting?chunks.slice(0,lost).join(''):word;
        const state=waiting?'TCP ждёт недостающие байты. Даже если более поздние части пришли, приложение пока не получит их. Включите повторную отправку.':
          options.loss?'Пропущенные байты пришли повторно, и TCP отдал приложению всё сообщение. В реальном соединении это происходит автоматически.':
          'Получатель видит одни и те же данные при разном размере частей. Буквы здесь обозначают байты, на схеме упрощённый поток TCP.';
        return [`<div class="codex-lab-chunks">${parts}</div>
          <div class="codex-lab-received">Приложение получило <strong>${prefix||'пока ничего'}${waiting?'…':''}</strong></div>`, state];
      }
    },
    {
      title:'Попадёт ли запрос в профиль?',
      tools:toggle('port','Протокол и порт подходят',true)+toggle('host','Имя есть в списке',true)+toggle('skip','Есть исключение'),
      run(_,o) {
        const match=o.port&&o.host&&!o.skip;
        return [strip([['WinDivert',o.port?'Перехват':'Мимо фильтра',o.port],['Профиль сайта',!o.port?'Не проверялся':match?'Совпал':'Пропуск',o.port?match:null],['В сеть',match?'После обработки':'Без изменений',null]]),
          !o.port?'Драйвер не передал пакет движку. Список сайтов на этой стадии не проверяется.':o.skip?'Исключение снимает совпадение в этом профиле. В опыте других профилей нет.':!o.host?'Порт совпал, но профиль рассчитан на другие имена. Пакет возвращается в стек Windows.':'Оба условия совпали. Движок применяет действие профиля. Успех соединения ещё предстоит проверить.'];
      }
    },
    {
      title:'Из каких блоков состоит стратегия?',
      tools:toggle('video','Видео',true)+toggle('voice','Голосовая связь')+toggle('file','Списки доступны',true),
      run(_,o) {
        const blocks=[o.video&&'Видео',o.voice&&'Голосовая связь','Основной профиль'].filter(Boolean);
        const missing=!o.file&&blocks.length>1;
        return [`<div class="codex-lab-chunks">${blocks.map(b=>`<span>${b}</span>`).join('<code>--new</code>')}</div>`,
          missing?'В этом примере дополнительный блок ссылается на отсутствующий список. Сборку нужно проверить до запуска.':'Блоков в примере — '+blocks.length+'. Разделитель --new начинает следующий профиль. Настоящий порядок зависит от выбранной стратегии.'];
      }
    },
    {
      title:'Найдите недостающую часть Zapret2',
      tools:toggle('lua','Библиотека Lua',true)+toggle('blob','Файл данных')+toggle('profile','Профиль включён',true),
      run(_,o) {
        return [strip([['Инициализация',o.lua?'Lua загружен':'Нет скрипта',o.lua],['Данные',o.blob?'На месте':'Нет файла',o.blob],['Профиль',o.profile?'Включён':'Отключён',o.profile]]),
          !o.profile?'Отключённый профиль не участвует в отборе.':!o.lua?'Неоткуда загрузить функцию, на которую ссылается профиль.':!o.blob?'Функции в этом примере нужен образец данных. Без него профиль не готов.':'Все зависимости примера есть. При совпадении условий winws2 сможет вызвать функцию Lua.'];
      }
    },
    {
      title:'Какое правило сработает первым?',
      tools:choices(['Сначала сайт','Сначала программа'])+toggle('foreign','Другой сайт'),
      run(i,o) {
        const rules=[['Сайт video.example → напрямую',!o.foreign],['Программа player.exe → VPN',true]];
        if(i) rules.reverse();
        const match=rules.findIndex(r=>r[1]);
        return [log(rules.map(([name],k)=>name+(k===match?' ✓':k>match?' · не проверялось':' · не совпало'))),
          'player.exe открывает '+(o.foreign?'music.example':'video.example')+'. Выход — '+(rules[match][0].includes('VPN')?'VPN':'напрямую')+'. Здесь меняется порядок правил движка. Порядок карточек панели на него не влияет.'];
      }
    },
    {
      title:'Выберите сервер и смоделируйте отказ',
      tools:choices(['Автовыбор','Север','Запад'])+toggle('down','Север недоступен'),
      run(i,o) {
        const best=i|| (o.down?2:1);
        return [strip([['Север',o.down?'Нет ответа':'35 мс',!o.down],['Запад','68 мс',true],['Выход',best===1?(o.down?'Ошибка':'Север'):'Запад',null]]),
          i===0?'В этом примере автоматика выбирает наименьшую задержку среди доступных узлов. Реальная группа учитывает свои параметры проверки.':best===1&&o.down?'Узел выбран вручную и сейчас недоступен. Второй сервер в списке сам по себе не гарантирует переключение.':'Узел закреплён вручную. Задержка до него не включает весь путь до сайта.'];
      }
    },
    {
      title:'Откуда браузер взял адрес?',
      tools:toggle('cache','В браузере остался старый ответ',true)+toggle('local','Запись в hosts',true)+toggle('https','Системный DoH'),
      run(_,o) {
        const source=o.cache?'Кеш браузера':o.local?'Файл hosts':o.https?'DNS по HTTPS':'Обычный DNS';
        return [strip([['Имя','video.example'],['Источник',source,true],['Адрес','192.0.2.'+(o.cache?'10':o.local?'20':'30')]]),
          o.cache?'Пока браузер пользуется сохранённым адресом, он не спрашивает Windows. Снимите отметку кеша.':o.local?'Windows нашла локальную запись. Обращение к DNS-серверу не понадобилось.':'В примере оба способа запроса дают один адрес. DoH шифрует обмен с DNS-сервером. Маршрут до сайта выбирается отдельно.'];
      }
    },
    {
      title:'Кто воспользуется прокси?',
      tools:choices(['Браузер с PAC','Telegram','Игра'])+toggle('tunnel','Маршрут через AmneziaWG'),
      run(i,o) {
        const first=['ByeTube','TG WS Proxy','Сетевой стек'][i];
        return [log([['Браузер открывает видеосайт','Клиент настроен на локальный прокси','Игра отправляет данные'][i],first,o.tunnel?'Внешнее соединение через туннель':'Обычный сетевой интерфейс']),
          ['В этой модели PAC отправляет выбранный видеодомен на локальный прокси.','Telegram использует адрес из собственных настроек прокси.','Клиент игры не читает PAC браузера и не использует настройки Telegram.'][i]+' Системный маршрут может влиять на следующий участок пути.'];
      }
    },
    {mount:diagnosis},
    {
      title:'Проследите за завершением работы',
      tools:choices(['Штатный выход','Сбой питания','Следующий запуск']),
      run(i) {
        return [log([['Отмена фоновых задач','Завершение запуска компонентов и остановка помощников','Возврат системного DNS и параметров прокси','Удаление отметки running.lock'],
          ['Служба прервалась','На диске осталась отметка running.lock','Возврат настроек мог не завершиться'],
          ['Найдена отметка завершившегося процесса','Попытка вернуть сохранённые DNS и PAC','Восстановление прерванного теста','Загрузка включённых компонентов']][i]),
          ['Служба завершила работу. Настройки для будущего запуска сохранены.','При следующем старте менеджер проверит, работает ли прежний процесс.','Восстановление относится к изменениям менеджера. Если оно не удалось, причину ищут в журнале.'][i]];
      }
    },
    {
      title:'Почему среднее скрывает рывки?',
      tools:choices(['Ровная задержка','Один скачок','Нет ответа']),
      run(i) {
        const values=[[40,40,40,40,40],[20,20,120,20,20],[40,null,40,null,40]][i];
        return [`<div class="codex-lab-plot">${values.map(v=>`<span><b>${v??'—'}</b><i style="height:${v||2}px"></i></span>`).join('')}</div>`,
          'Пять учебных замеров в миллисекундах. '+['Среднее — 40 мс. Все ответы пришли через одинаковое время.','Среднее тоже 40 мс, хотя один ответ занял 120 мс. Такой скачок можно заметить в игре.','Два ответа не пришли. Прочерк нельзя считать нулевой задержкой или доказательством отказа сайта.'][i]];
      }
    },
    {
      title:'Один запрос с двух точек зрения',
      tools:choices(['Браузер','Устройство в сети','Сервер сайта'])+toggle('hidden','Имя в TLS скрыто'),
      run(i,o) {
        const network=i===1;
        return [strip([['IP-адрес','192.0.2.10'],['Имя в запросе',network&&o.hidden?'Скрыто':'video.example'],['Страница',network?'Зашифровано':'/films/7']]),
          ['Браузер знает полный адрес до шифрования. Здесь показан условный запрос HTTPS.','На этом участке сети видны IP и признаки соединения. Даже если имя скрыто в TLS, его иногда можно узнать из других источников, например DNS.','Сервер завершает защищённое соединение и расшифровывает запрос.'][i]];
      }
    },
    {
      title:'Какие сайты входят в область обработки?',
      tools:choices(['Только Zapret','Только VPN','Напрямую'])+toggle('listed','В списке «Через Zapret»')+toggle('direct','Есть прямое исключение'),
      run(i,o) {
        const allowed=i!==2&&!o.direct&&(i===0||o.listed);
        return [strip([['Сайт','video.example'],['Путь',o.direct||i!==1||o.listed?'Прямой':'VPN'],['Проверка winws',allowed?'Возможна':'Исключена',allowed]]),
          'Пример для управляемой конфигурации fake-IP и одного домена. '+(i===2?'В режиме «Напрямую» списки временно не применяются.':o.direct?'Прямое исключение имеет приоритет.':allowed?'Осталось проверить запущенный движок, порт и профиль.':'При таком режиме обработка ограничена явно выбранными адресами.')];
      }
    },
    {
      title:'Что произойдёт при старте Windows?',
      tools:toggle('direct','Включено «Всё напрямую»')+toggle('published','Правила маршрутов готовы',true)+toggle('enabled','Zapret включён',true),
      run(_,o) {
        const ready=!o.direct&&o.published&&o.enabled;
        return [log(['Запуск менеджера и локальной панели',o.direct?'Пропуск загрузки компонентов':o.published?'Правила опубликованы':'Не удалось подготовить правила',ready?'Попытка запуска winws':'winws не запускается']),
          o.direct?'Общий выключатель сохраняется при перезагрузке.':!o.published?'Движок не должен начать обработку, пока не известны исключения.':!o.enabled?'Кнопка запуска доступна, но автозапуск компонента отключён.':'Менеджер передаёт параметры запуска. Дальше нужны рабочий драйвер и файлы профиля.'];
      }
    }
  ];
  function diagnosis(box) {
    const cases=[
      ['Сервер откликнулся, но браузер отклонил сертификат.','TLS','Сертификат проверяют при установке защищённого соединения. Сверьте часы и адрес сайта.'],
      ['Для имени video.example не удалось получить адрес.','DNS','Без адреса браузеру некуда отправить запрос на соединение.'],
      ['Адрес известен, но подтверждение соединения не пришло вовремя.','TCP','До защищённого обмена дело ещё не дошло. Причина может быть в сети или на сервере.'],
      ['Соединение защищено. В ответ на запрос пришёл код 404.','HTTP','Сайт доступен. Сервер сообщил, что такой страницы нет.']
    ];
    const stages=['DNS','TCP','TLS','HTTP'];
    let cursor=0;
    box.innerHTML=`<h3>На каком этапе возникла проблема?</h3>
      <p class="codex-lab-case"></p>
      <div class="codex-lab-choices">${stages.map(s=>action(s,s,'aria-pressed="false"')).join('')}</div>
      <p class="codex-lab-answer" role="status"></p><div class="codex-lab-choices">${action('next','Другой случай →')}</div>`;
    const prompt=box.querySelector('.codex-lab-case'), answer=box.querySelector('.codex-lab-answer');
    function reset() {
      prompt.textContent=`Случай ${cursor+1} из ${cases.length}. ${cases[cursor][0]}`;
      for(const b of box.querySelectorAll('[aria-pressed]')) b.setAttribute('aria-pressed','false');
      answer.textContent='Выберите этап. Данные этого опыта вымышлены.';
    }
    reset();
    box.onclick=e=>{
      const button=e.target.closest('[data-lab]');
      if(!button) return;
      const choice=button.dataset.lab;
      if(choice==='next') {
        cursor=(cursor+1)%cases.length;
        reset();
        return;
      }
      const [,correct,why]=cases[cursor];
      for(const b of box.querySelectorAll('[aria-pressed]')) b.setAttribute('aria-pressed',String(b===button));
      answer.textContent=choice===correct?'Верно. '+why:
        stages.indexOf(choice)<stages.indexOf(correct)?'Этот этап уже пройден. Что происходит дальше?':'До этого этапа дело ещё не дошло. Посмотрите на предыдущие шаги.';
    };
  }

  function mount(box, index) {
    const lab=scenarios[index];
    if (lab.mount) return lab.mount(box);
    box.innerHTML=`<h3>${lab.title}</h3><div class="codex-lab-controls">${lab.tools}</div>
      <div class="codex-lab-display"></div><p class="codex-lab-answer" role="status"></p>`;
    let choice=0;
    function update() {
      const flags={};
      for (const input of box.querySelectorAll('[data-option]')) flags[input.dataset.option]=input.checked;
      const retry=box.querySelector('[data-option=retry]');
      if(retry) {
        retry.disabled=!flags.loss;
        if(!flags.loss) retry.checked=false;
      }
      const [display,text]=lab.run(choice,flags,Number(box.querySelector('[data-slider]')?.value));
      box.querySelector('.codex-lab-display').innerHTML=display;
      box.querySelector('.codex-lab-answer').textContent=text;
    }
    box.onclick=e=>{
      const button=e.target.closest('[data-lab]');
      if (!button) return;
      choice=Number(button.dataset.lab);
      box.dataset.outcome=button.dataset.exampleStage || String(choice);
      for (const b of box.querySelectorAll('[data-lab]')) b.setAttribute('aria-pressed',String(b===button));
      update();
    };
    box.oninput=update;
    update();
  }
  return {mount,icon};
})();
