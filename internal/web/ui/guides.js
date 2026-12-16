'use strict';

const ZMGuideFlows = {
  "dash": [
    [
      "Запрос состояния",
      "Панель опрашивает менеджер и получает сведения о запущенных компонентах."
    ],
    [
      "Проверка статуса",
      "Менеджер различает состояние процесса и доступность его контроллера."
    ],
    [
      "Карточки",
      "Индикатор обновляется при следующем опросе. Журнал помогает выяснить причину ошибки."
    ]
  ],
  "simple": [
    [
      "Назначение",
      "Домен или имя программы попадает в выбранную категорию."
    ],
    [
      "Сопоставление",
      "Менеджер формирует правила маршрутизации с учётом их порядка."
    ],
    [
      "Выход",
      "Движок выбирает VPN, обработку Zapret или прямое подключение."
    ]
  ],
  "zapret": [
    [
      "Отбор",
      "Движок проверяет адрес, протокол и порт по фильтрам."
    ],
    [
      "Стратегия",
      "Для совпавшего трафика применяются параметры выбранного профиля."
    ],
    [
      "Передача",
      "Пакеты продолжают путь к серверу. Результат зависит от сети и сервиса."
    ]
  ],
  "zapret2": [
    [
      "Отбор пакетов",
      "Отдельный движок проверяет собственные фильтры."
    ],
    [
      "Профиль",
      "winws2 читает совместимые параметры и необходимые файлы."
    ],
    [
      "Передача",
      "Обработанный трафик продолжает путь к назначению."
    ]
  ],
  "bytetube": [
    [
      "Запрос",
      "Браузер запрашивает адрес видеосервиса."
    ],
    [
      "PAC",
      "Системный файл автоматической настройки выбирает локальный прокси для совпавшего домена."
    ],
    [
      "ByeDPI",
      "Локальный SOCKS5-процесс принимает соединение и передаёт данные дальше."
    ]
  ],
  "vpn": [
    [
      "Вход",
      "Mihomo получает соединение через настроенный сетевой вход."
    ],
    [
      "Правила",
      "Движок проверяет условия по порядку и выбирает группу или прямой выход."
    ],
    [
      "Узел",
      "Выбранный прокси передаёт данные через удалённый сервер. Контроллер сообщает его состояние."
    ]
  ],
  "steer": [
    [
      "Сервис",
      "Адрес сопоставляется со списком выбранных сервисов."
    ],
    [
      "Правило",
      "Совпадение выбирает настроенный маршрут Steer."
    ],
    [
      "WARP",
      "Трафик направляется в доступный туннель. При отказе проверяйте его состояние."
    ]
  ],
  "forkozz": [
    [
      "Адрес",
      "Движок получает домен или другой признак назначения."
    ],
    [
      "Группы",
      "Условия проверяются в порядке сформированной конфигурации."
    ],
    [
      "Выход",
      "Первое подходящее правило выбирает маршрут. Если совпадения нет, действует резервное правило."
    ]
  ],
  "mixomo": [
    [
      "Конфигурация",
      "Менеджер получает пользовательский файл с узлами и правилами."
    ],
    [
      "Проверка",
      "Mihomo проверяет синтаксис и поддерживаемые параметры."
    ],
    [
      "Запуск",
      "После применения движок использует конфигурацию для новых соединений."
    ]
  ],
  "awg": [
    [
      "Интерфейс",
      "Windows направляет пакеты в виртуальный сетевой интерфейс согласно таблице маршрутов."
    ],
    [
      "Туннель",
      "Клиент шифрует пакеты и отправляет их конечному узлу."
    ],
    [
      "Сервер",
      "Удалённый узел передаёт данные в сеть и возвращает ответы через туннель."
    ]
  ],
  "hosts": [
    [
      "Имя",
      "Приложение обращается к системному разрешению имени."
    ],
    [
      "Запись",
      "Windows может использовать статическое соответствие из hosts."
    ],
    [
      "Адрес",
      "Приложение получает IP и устанавливает соединение с ним."
    ]
  ],
  "doh": [
    [
      "Имя",
      "Приложение просит определить IP-адрес домена."
    ],
    [
      "HTTPS",
      "DNS-клиент или локальный прокси передаёт запрос выбранному DoH-провайдеру."
    ],
    [
      "Ответ",
      "Полученный адрес возвращается приложению и может попасть в кеш."
    ]
  ],
  "tgproxy": [
    [
      "Telegram",
      "Клиент подключается к указанному локальному адресу и порту."
    ],
    [
      "Прокси",
      "TG WS Proxy устанавливает WebSocket-соединение с сервером."
    ],
    [
      "Ответ",
      "Прокси передаёт данные между Telegram и удалённым сервером."
    ]
  ],
  "system": [
    [
      "Действие",
      "Панель отправляет запрос менеджеру."
    ],
    [
      "Выполнение",
      "Менеджер выполняет системную операцию в доступном режиме с нужными правами."
    ],
    [
      "Результат",
      "Статус и журнал показывают итог операции."
    ]
  ],
  "appearance": [
    [
      "Параметры",
      "Пользователь выбирает палитру, фон, шрифт и плотность."
    ],
    [
      "Предпросмотр",
      "Панель применяет выбранные значения к элементам интерфейса."
    ],
    [
      "Сохранение",
      "Менеджер записывает настройки для следующего открытия панели."
    ]
  ],
  "monitor": [
    [
      "Соединения",
      "Windows сообщает менеджеру о видимых сетевых соединениях процессов."
    ],
    [
      "Измерение",
      "Для доступного адреса выполняется проверка ICMP. Она может не получить ответа."
    ],
    [
      "Таблица",
      "Панель показывает задержку и предполагаемый маршрут по правилам менеджера."
    ]
  ]
};

function openPageGuide() {
  const dialog=document.getElementById('page-guide');
  const detail=ZMGuideDetails[ZM.cur];
  if (!detail) return;
  document.getElementById('guide-title').textContent='Гайд · '+(document.getElementById('title').textContent || ZM.pages[ZM.cur]?.title || detail[0]);
  document.getElementById('guide-description').textContent=detail[1];
  const sections=document.getElementById('guide-sections');
  sections.replaceChildren();
  for (const [heading,body] of [['Настройка',detail[2]],['Как проверить',detail[3]],['Если возникла ошибка',detail[4]]]) {
    const section=document.createElement('section');
    const h=document.createElement('h3'), p=document.createElement('p');
    h.textContent=heading; p.textContent=body; section.append(h,p); sections.append(section);
  }
  const diagram=document.getElementById('guide-diagram');
  diagram.replaceChildren();
  (ZMGuideFlows[ZM.cur] || []).forEach(([label,body],i)=>{
    if (i) {
      const arrow=document.createElement('span');
      arrow.className='guide-arrow'; arrow.textContent='→'; arrow.setAttribute('aria-hidden','true'); diagram.append(arrow);
    }
    const node=document.createElement('div'), title=document.createElement('strong'), text=document.createElement('p');
    node.className='guide-node'; title.textContent=label; text.textContent=body; node.append(title,text); diagram.append(node);
  });
  document.getElementById('guide-tip').hidden=true;
  if (typeof ZMSelect!=='undefined') ZMSelect.close();
  if (!dialog.open) dialog.showModal();
  dialog.scrollTop=0;
  document.getElementById('guide-close').focus({preventScroll:true});
}

document.getElementById('guide-open').addEventListener('click',openPageGuide);
document.getElementById('guide-close').addEventListener('click',()=>document.getElementById('page-guide').close());
const guideDialog=document.getElementById('page-guide');
guideDialog.addEventListener('click',e=>{
  if(e.target!==e.currentTarget)return;
  const r=guideDialog.getBoundingClientRect();
  if(e.clientX<r.left||e.clientX>r.right||e.clientY<r.top||e.clientY>r.bottom)guideDialog.close();
});
guideDialog.addEventListener('close',()=>document.getElementById('guide-open').focus({preventScroll:true}));

Object.assign(ZMGuideFlows,{"notifications":[["Опрос","Открытая панель периодически получает состояние менеджера."],["Изменение","Панель сравнивает доступные значения с предыдущими."],["История","События сохраняются в браузере этой панели."]]});
