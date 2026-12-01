# Zapret Manager для Windows

Неофициальный порт [Zapret Manager by StressOzz](https://github.com/StressOzz/Zapret-Manager) (OpenWrt: консольное меню `zms` + LuCI-панель) на Windows.
Один `ZapretManager.exe` без зависимостей: служба Windows + веб-панель на `127.0.0.1` + консольное меню.

> Обход DPI-блокировок (YouTube, Discord, сайты, игры), шифрованный DNS, hosts, прокси для Telegram, AmneziaWG/WARP и выборочный VPN — всё в одной панели, как на роутере.

> Разработка: [`AGENTS.md`](AGENTS.md) — маршрутизация «задача → модуль → файлы» для ИИ-агентов, [`docs/modules.md`](docs/modules.md) — карта модулей и контракты, [`docs/adaptive-core.md`](docs/adaptive-core.md) — диагностика блокировок и адаптивное ядро.

| Claude | ULTRAKILL |
|---|---|
| ![Claude](docs/screenshots/claude-zapret.png) | ![ULTRAKILL](docs/screenshots/ultrakill-zapret.png) |

| Дашборд | ULTRAKILL: шкала стиля |
|---|---|
| ![Дашборд](docs/screenshots/dashboard.png) | ![ULTRAKILL: дашборд](docs/screenshots/ultrakill-dashboard.png) |

## Возможности

| Раздел | Что делает | Как устроено на Windows |
|---|---|---|
| **Zapret** | стратегии v1–v10, Flowseal, YouTube (Yv) и gVideo, QUIC, Discord (Dv1–17), игры (Gv1–4, Xtreme), списки РКН, `--wssize`, `#nochange`, редактор, порты из стратегии с откатом при сбое | `winws.exe` (bol-van/zapret) + WinDivert; формат стратегий совместим с роутером (импорт/экспорт) |
| **Тест и автоподбор** | перебор стратегий на заблокированных сайтах, свои домены и стратегии, ежедневный автоподбор: лидер перепроверяется дважды, применяется только заметно лучший, журнал и вердикт IP/DNS | встроенный тестер и планировщик службы |
| **Списки** | исключения (с автообновлением), свой список, YouTube/Google; списки стратегий скачиваются из первоисточников, встроенный набор — запасной | `%ProgramData%\ZapretManager\lists` |
| **Zapret2** | winws2 с lua-стратегиями; редактор списка стратегий (включение, порядок, поиск, стандартный набор, откат конфигурации), карточка «Блобы» (проверка и докачка из 4 источников), порты из стратегии | bol-van/zapret2 |
| **Hosts** | готовые блоки (ИИ-сервисы, Instagram, Telegram Web, Spotify…), GeoHide EU/US и MALW с суточным автообновлением, редактор; блоки пользователя переживают замену списков | `drivers\etc\hosts` |
| **DNS over HTTPS** | каталог из 30 серверов по типам фильтрации и гео-группа, свои серверы (до 12); отказоустойчивая цепочка: до 3 запасных, автопереключение с бэкоффом и самовыключение, если не отвечает никто; Bootstrap DNS; принудительный DNS | свой DoH-прокси на `127.0.0.1:53` (Win10/11) или встроенный DoH Windows 11 |
| **TG WS Proxy** | Go (SOCKS5/MTProto) и Rust (MTProto + FakeTLS + SOCKS5), «Параметры запуска», ссылки `tg://`, доступ из локальной сети и «Из интернета» с проверками (DNS, публичный IP, CGNAT, порт, брандмауэр), рестарт каждого прокси | Windows-сборки проектов d0mhate и valnesfjord |
| **AmneziaWG** | туннели, бесплатный WARP с маскировкой (Jc/Jmin/Jmax, I1, SIP-звонки), автоподбор точки входа, автопочинка WARP: ротация точек, новые ключи с третьей попытки, журнал, пропуск по туннелям | клиент amneziawg-windows |
| **ByeTube** | YouTube через ByeDPI, 6 пресетов, подбор стратегии, ежедневный автоподбор по расписанию с журналом | `ciadpi.exe` + PAC-файл |
| **Steer / Forkozz / Mixomo** | сервисы через WARP, секции с подписками (включая формат Happ) и интерфейсами, цепочки выходов между секциями, «Мои списки» (свои каталоги) и Tachyon Lists, «Убрать из Авто», «Проверить всё», информация подписки (трафик, срок), ночные обновления списков | один движок **mihomo** в режиме TUN |
| **Резервные копии** | копии настроек `.zmb`: именные и автоматические перед рискованными действиями (хранится 5), предпросмотр различий перед восстановлением; токен панели в копию не входит | zip с манифестом в папке данных |
| **Платформа** | дашборд с журналом событий, глобальный тумблер «Всё напрямую», ночные автообновления панели и компонентов с журналом, окно «Что нового» после обновления | планировщик службы |
| **Обновление** | кнопка «Обновить» прямо в панели: скачивает новую версию с GitHub Releases, подменяет exe и перезапускает службу; обновление компонентов из таблицы версий | |
| **Конфликты** | находит другой zapret / GoodbyeDPI (процессы и службы Flowseal и др.) и предлагает отключить одной кнопкой | службы → ручной запуск, процессы останавливаются |
| **Система** | QUIC-блок в брандмауэре, IPv6, Expert mode, зеркала GitHub, версии компонентов, списки и блобы, журналы, полное удаление | |

Оформление: **Claude** (светлая/тёмная/как в системе) и **ULTRAKILL** — интерфейс в стиле меню игры: инверсия выбранного пункта, терминальные карточки с красной полосой заголовка, глитч-заголовки, сканлайны, сегментные шкалы HP и выносливости, шкала стиля D → ULTRAKILL с бонусами за действия, свой фоновый арт под тёмной вуалью; шрифты VCR OSD Mono и Pixelify Sans. Арты игры по кнопке скачиваются из Steam на ваш ПК (в репозиторий не входят).

**Профили стилей**: текущий вид — стиль интерфейса и все картинки скина — сохраняется под именем внутри приложения и применяется в один клик; профили входят в резервные копии настроек.

![Профили стилей](docs/screenshots/style-presets.png)

## Установка

1. Скачайте `ZapretManager.exe` из [Releases](../../releases) (или соберите сами).
2. Запустите — Windows спросит права администратора. Программа скопирует себя в `%ProgramData%\ZapretManager`, зарегистрирует службу и откроет панель.
3. На вкладке **Zapret** нажмите «Установить и настроить» — поставится winws, стратегия v7, блоки hosts и игровая стратегия.

Команды: `ZapretManager.exe open | menu | status | install | uninstall | run`.
Удаление: «Система → Удалить Zapret Manager полностью» — DNS, прокси и правила брандмауэра возвращаются как было.

## Если Windows Defender блокирует установку

ZapretManager.exe не подписан, при установке копирует себя
в `%ProgramData%\ZapretManager` и регистрирует службу, которая загружает
драйвер WinDivert (winws). Защитник Windows может принять это за вирус
или потенциально нежелательное ПО: установка останавливается на шаге
«Запускаем службу», а служба не стартует с ошибкой 225.

Что делать:

1. Откройте **Безопасность Windows → Защита от вирусов и угроз →
   Журнал защиты**, найдите заблокированный `ZapretManager.exe`
   и выберите **Разрешить**.
2. Добавьте папку `%ProgramData%\ZapretManager` в исключения:
   **Защита от вирусов и угроз → Управление настройками →
   Исключения → Добавить папку**.
3. Запустите установку ещё раз от имени администратора.

Это ложное срабатывание: программа открыта (исходники — в этом репозитории),
сеть трогает только winws/WinDivert для обхода DPI, панель слушает только
`127.0.0.1`.

## Сборка

```bash
GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o ZapretManager.exe ./cmd/zapret-manager
```

Разработка на Linux: `go run ./cmd/zapret-manager run` — dev-режим, системные действия Windows имитируются, панель на `http://127.0.0.1:17580` (токен — `devroot/state/token`).

Тесты совместимости с роутером (стратегии сравниваются байт-в-байт с оригинальными shell-функциями):

```bash
ZM_FS_DIR=… ZM_FS_REF=… go test ./internal/zapret -run FlowsealParity
ZM_BASE=$(mktemp -d) ZM_OFFLINE=1 ZM_HARNESS=… ZM_YT=… ZM_FS_REF=… go test ./internal/zapret -run RouterParity
ZM_MIHOMO=/path/to/mihomo go test ./internal/routing -run GenerateValid
```

## Безопасность

Панель слушает только `127.0.0.1`, вход по токену из файла, доступного лишь администраторам; проверка `Host` (DNS-rebinding), `SameSite=Strict` + заголовок `X-ZM` против CSRF. Все дочерние процессы привязаны к Job Object — если служба упадёт, winws/mihomo завершатся вместе с ней.

## Благодарности и лицензии

- **StressOzz** — автор [Zapret Manager](https://github.com/StressOzz/Zapret-Manager): логика, наборы стратегий v1–v10/Dv/Gv, блоки hosts и идеи этого порта. Это неофициальный порт; если автор против — свяжитесь, всё поправим.
- [bol-van/zapret](https://github.com/bol-van/zapret), [zapret2](https://github.com/bol-van/zapret2), [Flowseal/zapret-discord-youtube](https://github.com/Flowseal/zapret-discord-youtube), [hufrea/byedpi](https://github.com/hufrea/byedpi), [MetaCubeX/mihomo](https://github.com/MetaCubeX/mihomo), [amnezia-vpn](https://github.com/amnezia-vpn), [itdoginfo/allow-domains](https://github.com/itdoginfo/allow-domains), [Internet-Helper/GeoHideDNS](https://github.com/Internet-Helper/GeoHideDNS), TG WS Proxy от d0mhate и valnesfjord — компоненты скачиваются с их релизов при установке.
- Шрифты: VCR OSD Mono (Riciery Leal, бесплатный), Pixelify Sans (SIL OFL 1.1, `internal/web/ui/fonts/OFL-PixelifySans.txt`).
- ULTRAKILL — товарный знак New Blood Interactive / Arsi «Hakita» Patala. Скин — фанатское оформление, игровые арты в проект не входят.
- Собственный код проекта — лицензия MIT (см. `LICENSE`).

---

🤖 Проект полностью сгенерирован с помощью [Claude](https://claude.ai) (Claude Code, модель Claude Opus) по заданию автора репозитория.
