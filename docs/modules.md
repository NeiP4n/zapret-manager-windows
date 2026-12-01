# Карта модулей

Структура проекта: **одна ветка (`main`), один Go-модуль (`github.com/zapretmanager/zmwin`),
модули = пакеты**. Ветки и отдельные репозитории на модуль не используются осознанно:
ветка — это линия истории, а не единица поставки, и приложение в ней становится неполным.
Границы модулей проверяет компилятор, а не merge.

## Слои и зависимости

```
cmd/zapret-manager
  └── core ─┬─ zapret ── app, doh ── (stdlib)
            ├─ doh            osx
            ├─ routing ── awg
            ├─ tg ── sysinfo ── zapret
            ├─ byetube
            └─ web ── (все модули + evade)
cli ── web (клиент запущенной службы)
evade ── ничего из internal (независимый модуль диагностики)
```

Правило: зависимости идут **вниз**. `app` и `osx` не знают о своих потребителях; `evade`
не знает ни о чём внутри проекта (поэтому его можно тестировать и переобучать отдельно).
Если появляется импорт «вверх» — это ошибка границы, а не повод для merge.

## Модули

| Модуль | Ответственность | Ключевой контракт | Что можно менять свободно |
|---|---|---|---|
| `app` | пути (`%ProgramData%\ZapretManager`, `ZM_BASE`), `Settings`/`KV`, фоновые `Job`, загрузки, логи; резервные копии настроек `.zmb` (state\ + awg\*.conf, без токена) и журнал событий панели (300 последних) | `S()`, `Update()`, `ReloadSettings()`, `StartJob`, `P()`, `Base`, `Dev`, `CreateBackup`/`AutoBackup`/`ParseBackup`, `Event`/`Events`, `ErrDirectAll` | внутренности загрузок, формат KV, состав копии |
| `osx` | единственный Windows-слой: процессы, служба, PowerShell, firewall, Job Object | `Run`, `PS`, `ProcStart/Stop`, `Service*`, `Elevate` | всё, что не меняет сигнатуры |
| `zapret` | winws: установка, `BuildArgs`, стратегии, тестер, `RandomBody`/`ValidateBody`; тела v/Dv/YouTube/gVideo — из скачиваемых списков оригинала (StrV/StrDiscord/StrYoutube/StrGVideo), запечённые пресеты — офлайн-фолбэк; Flowseal — архив `files/Flowseal_str.zip` оригинала, репозиторий Flowseal — запасной источник | текст стратегии в формате роутера (`state\strategy.txt`) | пресеты, генератор, тестер |
| `zapret2` | winws2 + lua (внутри пакета `zapret`): редактор списка профилей стратегии (вкл/порядок/поиск/счётчик, откат конфига), карточка «Блобы» (реестр из конфига оригинала, проверка и докачка из 4 источников), порты — второй контур синхронизации П4 | `List2Set`, `Blobs2Set`, `CheckBlobs2`, `SetPorts2`, `Config2Rollback` | реестр блобов, подписи профилей |
| `evade` | диагностика блокировки, план лечения, модель 26→16→3 | `Evidence`, `Classify`, `Scan`, `Plan`, `Model` | признаки, правила, веса (через `genmodel`) |
| `doh` | свой DoH-прокси на 127.0.0.1:53, смена/восстановление DNS; каталог провайдеров оригинала (30, группы и варианты фильтрации), «Свои» (до 12), автопереключение: цепочка до 3 запасных, бэкофф плохих серверов, парковка на обычный DNS, фейлсейф при включении/смене, карточка Bootstrap DNS, детект перекоса часов | `Apply`, `Shutdown`, `Watch`, `SetFailover`, `OwnSet`, `BootCheck` | провайдеры, кеш, состояние failover (KV `doh_fo`) |
| `hosts` | пресеты hosts, GeoHide/MALW, суточное автообновление списков, редактор | `Status`, `Toggle`, `ReplaceGeoHide`, `SetAuto`, `AutoTick` | блоки, парсинг |
| `tg` | TG WS Proxy (Go/Rust сборки; параметры запуска, SOCKS5 у Rust, «Из интернета») | `Install`, `Action`, `Status`, `Configure`, `CheckExt` | — |
| `awg` | AmneziaWG/WARP, I1-обфускация (для SIP — пара I1/I2 и RandomTrailers/DisableCookies), автопочинка WARP по интервалу (состояние — `state\awgfix.*`) | `InstallClient`, `Start/Stop`, `Warp*`, `FixSetMode`, `FixSetSkip`, `FixTick` | — |
| `byetube` | ByeDPI + PAC через `AutoConfigURL` | `Boot`, `Shutdown`, `PAC` | пресеты, PAC |
| `routing` | один mihomo (TUN) для Steer/Forkozz/Mixomo; каталоги списков lists.json («Мои списки», слот Tachyon), цепочки выходов (dialer-proxy), «Убрать из Авто», инфо подписок, «Проверить всё», ночное обновление списков | `Install`, `Boot`, `Stop`, `Tick`, `SetCatalogs`, `RebuildLists`, `CheckAll`, `SubInfos` | генерация конфига, правила, каталоги, цепочки |
| `sysinfo` | системная страница: сеть, QUIC, IPv6, темы | `Get`, `SetTheme`, `LanIP` | — |
| `web` | панель 127.0.0.1:17580, авторизация, JSON API, SPA; платформа (П11): «Всё напрямую», бэкап/восстановление с предпросмотром различий, карточка событий, расписание проверки версий, ночные автообновления с журналом (`logs\updates.log`), «Что нового» из releases.atom | `Serve`, `Handler`, `Token`, `Port`, `DirectSet`, `SchedTick`, `NightUpdate`, `WhatsNew` | эндпоинты, UI |
| `cli` | консольное меню — клиент API службы | `Menu`, `Status`, `Uninstall` | — |
| `core` | порядок загрузки, планировщик, `Shutdown`; при включённом «Всё напрямую» компоненты не запускаются | `Run(ctx)`, `Shutdown` | расписание |

## Как менять через ИИ

1. Назови модуль (папку) — правки не должны выходить за неё без причины.
2. Контракт модуля — экспортируемые символы из таблицы; их смена требует правки потребителей
   (обычно `web/api.go` и `core`).
3. После правки: `go vet ./...`, `GOOS=linux go vet ./...`, `go test ./...`,
   для UI — `node --check internal/web/ui/*.js`.
4. Новая системная функция → `app.StartJob` + русские ошибки, изменения обратимы
   (см. `docs/adaptive-core.md`, раздел 4).

## Когда всё-таки делить по-настоящему

Если модулю нужна **своя версия и свой релизный цикл** (например, `evade` с моделью хочется
катать отдельно) — тогда это отдельный репозиторий + `go.mod`, а не ветка. Учесть:
`internal/` нельзя использовать из другого модуля, поэтому пакет придётся перенести из
`internal/evade` в `evade` и поправить импорты в `web`.
