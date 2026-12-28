# incy-cli · руководство для агента

Цель проекта — подключать весь компьютер к VPN из терминала Windows. Пользователь выбирает сервер в TUI и может закрыть окно, сохранив подключение. Базовая версия этого описания — [v0.1.0](https://github.com/rraild/incy-cli/releases/tag/v0.1.0), коммит `4a584d5`. Если код изменился, сверь поведение с текущей веткой и тестами.

## Первые шаги

1. Уточни задачу по последнему сообщению пользователя. Описанные ниже идеи и команды сами по себе не дают разрешения на установку, изменение сети или публикацию.
2. Проверь `git status -sb`, `git log -3 --oneline` и `git remote get-url origin`. Сохрани чужие незакоммиченные правки. Прочитай [README.md](README.md) и нужные части кода по карте ниже.
3. Если CLI уже установлен, проверь `incy-cli --version`, `incy-cli status`, `incy-cli service status` и `incy-cli route`. Статус службы `stopped` в покое нормален. Для проверки своей сборки указывай явный путь к EXE.
4. **Не отключай активный VPN пользователя.** Если работает GUI, оставь его подключённым. Когда понадобится реальный TUN, сообщи пользователю, что именно проверять. Он сам отключит GUI, запустит CLI и сообщит результат. Не завершай процессы INCY, не останавливай штатную службу и не меняй системные маршруты вручную.
5. Не публикуй базу, `FullConfig`, ссылки и ключи подписок, содержимое профилей, токены, личные пути и сырые логи. `sub` показывает короткий ID, `sub add` и `import` не повторяют ссылку. В старых версиях возможен вывод URL. Для тестов используй вымышленные серверы и домены.

## Карта проекта

Модуль Go `incy-cli`. Основная платформа — Windows x64. Пользователю нужен INCY Desktop с подпиской, ядром и геоданными. Релиз содержит один клиентский EXE. Windows-служба запускается из отдельной копии этого же EXE. На Linux и macOS есть код прокси с cgo, его работа на этих системах не подтверждена.

| Файл или пакет | Что искать |
|---|---|
| [main.go](main.go), [internal/cli/cli.go](internal/cli/cli.go) | `main` → `cli.Run`, коды возврата, `usage`, `Version`. Без аргументов в TTY открывается TUI, при перенаправлении вывода печатается справка. |
| [internal/cli/tui.go](internal/cli/tui.go), [render.go](internal/cli/render.go) | `tuiModel`, `cmdTUI`, `newTUI`, `parseKeys`, `toggleConnect`, `pingAll`, `refreshStatus`, `loadRouting`, `reload`, `frame`, `fit`. Платформенный ввод и размеры окна в `tui_*.go`. |
| [internal/cli/match.go](internal/cli/match.go), [ls.go](internal/cli/ls.go) | `resolveServer` без запроса читает `selectedServerId`. `matchServer` ищет ID или префикс от 8 символов, точное имя, затем подстроку имени или адреса. `cmdUse` меняет выбор в Desktop. |
| [internal/cli/on.go](internal/cli/on.go), [off.go](internal/cli/off.go), [status.go](internal/cli/status.go) | Подключение из команды и TUI сходится в `connect`. Остановка и статус учитывают службу и отдельный процесс. |
| [internal/cli/route.go](internal/cli/route.go), [ping.go](internal/cli/ping.go), [doctor.go](internal/cli/doctor.go) | Проверка правил, измерение задержки, диагностика зависимостей. В выводе `doctor` проверь сами поля, часть ошибок выводится при коде возврата 0. |
| [internal/incydb](internal/incydb), [internal/prefs](internal/prefs), [internal/paths](internal/paths) | `paths.Detect` находит каталоги. `incydb.Open` копирует SQLite вместе с WAL/SHM во временный каталог. `Servers` и `Subscriptions` читают копию (необязательные колонки старой схемы подставляются), `Close` удаляет её. [write.go](internal/incydb/write.go) — запись только для `sub refresh`: `OpenForWrite`, `Backup` через `VACUUM INTO`, `RefreshSubscriptions` одной транзакцией. `prefs.Load`, `View` и `SetString` работают с настройками Desktop. Сохраняй неизвестные поля. |
| [internal/cli/sub.go](internal/cli/sub.go), [sub_refresh.go](internal/cli/sub_refresh.go), [importcmd.go](internal/cli/importcmd.go), [internal/deep](internal/deep), [internal/subs](internal/subs) | Список подписок из БД. Добавление и импорт вызывают `deep.Open` и передают ссылку Desktop через схему `incy://`. `sub refresh` сам скачивает и разбирает подписку (`subs.Fetch`, `subs.ParseResponse`), собирает `fullConfigJson` (`subs.BuildFullConfig`) и пишет базу после проверки, что `incy`/`incy-worker` и CLI не запущены. |
| [internal/bridge](internal/bridge) | Взаимодействие с DLL, сборка конфигурации Xray, TUN, маршрутизация, служба и демон. Подробности ниже. |
| [tools](tools) | `classdump` и `peexport` помогают исследовать сигнатуры JNA и экспорты DLL при несовместимости версий. Для обычной сборки их запуск не нужен. |

## От выбора сервера до подключения

```text
cmdOn / tuiModel.toggleConnect
  └─ connect → LoadRouting → проверки профиля и активного подключения
      └─ bridge.Spawn
          ├─ Windows TUN со службой → startService → __service → tunnelHandler.Execute
          ├─ Windows TUN без службы → elevateDaemon → __daemon → DaemonMain
          └─ --proxy → __daemon → DaemonMain
```

- `connect` проверяет конфликт с GUI и для TUN вызывает `CheckProfile` до остановки старого подключения. При смене сервера есть перерыв в работе VPN. Повторный `on` с тем же сервером и режимом может вернуть текущий статус. Enter на активном сервере в TUI отключает его.
- [config.go](internal/bridge/config.go) собирает конфигурацию через `BuildConfig`. `rebindInbounds` оставляет локальные SOCKS5 и HTTP на `127.0.0.1` без пароля. `PickPorts` пробует пару 10808/10809, запасная пара 20808/20809. Не открывай эти порты на всех интерфейсах.
- [tun.go](internal/bridge/tun.go) добавляет `tun-in` с распознаванием HTTP, TLS и QUIC. Правило виртуального DNS `198.18.0.2:53` должно идти раньше правил частных сетей. [tun_windows.go](internal/bridge/tun_windows.go) загружает Wintun, проверяет адаптер `incy-cli` и четыре маршрута /1 через него. Адаптер GUI называется `tun_incy`. Открытый порт прокси сам по себе ничего не говорит о системном TUN.
- [bridge.go](internal/bridge/bridge.go) определяет интерфейс `Core`. Порядок работы — `Open` → `SetAssetsPath` → `Start` → `Stop` → `Close`. В [win.go](internal/bridge/win.go) сохраняй инициализацию `IncycoreInitMemory` и разрешение функций через `FindProc` при вызове. Ранее кэширование указателей приводило к сбоям. Один процесс должен запускать только один экземпляр ядра.
- [daemon.go](internal/bridge/daemon.go) управляет отдельным процессом. `ReadStatus` сначала проверяет службу, затем `daemon.json`. `Send` передаёт команды `status`, `ping`, `stop` по локальному TCP с токеном. Внутренние режимы `__daemon`, `__service` и `__probe` не предназначены для обычного запуска.

## Где лежат данные Windows

| Путь | Назначение |
|---|---|
| `%LOCALAPPDATA%\incy\incy.db` | Серверы, подписки и поле `fullConfigJson`. Исходную БД не редактируй вручную; единственная штатная запись — `sub refresh` через `incydb.OpenForWrite` при закрытом Desktop и отключённом CLI. |
| `%LOCALAPPDATA%\incy-cli\backups\` | Резервные копии `incy-<дата-время>.db`, создаваемые `sub refresh` перед изменением базы. |
| `%APPDATA%\incy\preferences.json` | Выбор сервера, профиля и другие настройки GUI. |
| `%APPDATA%\incy\routing\<id>.json` | Профиль, уже загруженный и нормализованный Desktop. |
| `%LOCALAPPDATA%\incy\geo_profiles\<каталог>\`, `%LOCALAPPDATA%\incy\geo\` | Файлы `geoip.dat` и `geosite.dat`. |
| `%ProgramFiles%\INCY\app\resources\bin\` | `incycore.dll` и `wintun.dll`. Для TUN проверяются системные каталоги Program Files, включая x86. Пользовательский путь `--core` доступен в режиме прокси. |
| `%LOCALAPPDATA%\incy-cli\` | `daemon.json` с токеном и `daemon.log`. |
| `%ProgramFiles%\Incy CLI\` | `incy-cli-service.exe`, `profiles.json`, геоданные и временный `current.json` при активной службе. |
| `%LOCALAPPDATA%\Programs\incy-cli\incy-cli.exe` | Клиент, устанавливаемый через `install.ps1`. |

## Служба и права

`IncyCliTunnel` — служба проекта, которая запускается по требованию от LocalSystem. `IncyTunnel` принадлежит Desktop. Обычные подключения через установленную службу не требуют повторного UAC. В отсутствие службы Windows запрашивает повышение прав при запуске TUN.

1. [service_install_windows.go](internal/bridge/service_install_windows.go) обрабатывает `service install|refresh|remove|status|check`. Установка, обновление профилей и удаление требуют штатного согласия администратора. Не отключай UAC и не ослабляй ACL.
2. [service_profiles_windows.go](internal/bridge/service_profiles_windows.go) создаёт копию через `snapshotProfiles`. Ключ привязан к ID сервера, исходной конфигурации и выбранным правилам. После применения правил `approveProfile` и `safeSettings` отбирают допустимые конфигурации. Часть серверов может быть пропущена.
3. [service_windows.go](internal/bridge/service_windows.go) проверяет выбор через `CheckProfile` и `serviceRequest`. Для подключения клиент передаёт через диспетчер служб ключ и два разных порта от 1024 до 65535. Служба читает защищённую копию. Сохраняй это ограничение. Не передавай произвольные JSON, команды, пути к DLL или пользовательским файлам в процесс LocalSystem.
4. Если изменились правила, геоданные или сервер, проверь `route`. При устаревшем ключе и отключённом CLI пользователь может выполнить `service refresh` или нажать **i → Enter**. Клавиша **r** лишь перечитывает данные интерфейса. Обновление профилей не заменяет EXE службы.
5. Если менялся сам обработчик службы, проверь совместимость со старой копией. Для замены исполняемого файла предусмотрены удаление службы и повторная установка из новой сборки. Это отдельное действие с подтверждением пользователя.

## Как работают правила

[LoadRouting и RoutingProfile.Apply](internal/bridge/routing.go) читают `routingProfilesEnabled` и `selectedProfileId`. Для встроенных `default`, `bypass_lan`, `bypass_cn` и выключенных профилей остаются правила сервера. Отсутствие выбранного пользовательского файла вызывает ошибку. CLI ожидает JSON, сохранённый Desktop, и не скачивает профиль по исходной ссылке.

- `RoutingProfile.GeoDir` сверяет контрольные суммы пары геофайлов, если они заданы. Без них `Paths.GeoDir` предпочитает самый свежий набор профиля, затем общий кэш и каталог ядра.
- `destinations` связывает `direct` с `freedom`, `block` с `blackhole`, а VPN с `proxy` либо исходным `balancerTag`. Сохраняй балансировщики. `configureDNS` задаёт выбор DNS и правила для его тегов. Поддерживаются DoH, UDP и TCP. FakeDNS и DoT пока не поддерживаются.
- `Apply` учитывает `RouteOrder`, домены, IP, `DomainStrategy`, `bypassPrivateIPs` и `DnsHosts`. `GlobalProxy=true` задаёт VPN для оставшегося трафика. Явные исключения продолжают действовать.
- Демон применяет правила при запуске. Для службы они применяются при создании защищённой копии. Если меняешь смысл правил, проверь обе ветки и версию в `RoutingProfile.Key`, чтобы старая копия не считалась актуальной.
- [ProbeRoute](internal/bridge/route_probe.go) запускает локальную модель маршрутизации с тремя выходами на loopback и стратегией `AsIs`. `route example.org` проверяет имя без DNS, `route 192.0.2.1` — IPv4 отдельно. Нужен загруженный пользовательский профиль. Результат не доказывает, какой путь использовал браузер. В TUN имя может быть скрыто, тогда важны правила IP и маршрут по умолчанию. `status --ip` показывает внешний IP только для запроса к httpbin.org.

## Интерфейс и задержка

Для новой клавиши обнови `tuiKey`, `parseKeys`, обработчик в `cmdTUI`, подсказки в `frame` и [render_test.go](internal/cli/render_test.go). Стрелки перемещают курсор, Enter переключает подключение, **p** проверяет задержку, **r** перечитывает список, **i** управляет установкой или обновлением профилей службы, **q** и Esc закрывают интерфейс с сохранением VPN. **/** открывает поиск по имени, адресу, протоколу и ID, **f** добавляет или убирает сервер из избранного (`%LOCALAPPDATA%\incy-cli\tui.json`), **v** показывает только избранные, **s** сортирует по пингу (серверы без результата внизу), **t** выбирает профиль маршрутизации из `%APPDATA%\incy\routing` и записывает `routingProfilesEnabled`/`selectedProfileId` в `preferences.json` Desktop. Выделение хранится по ID сервера, представление `view` ссылается на индексы `servers`, поэтому фильтр, сортировка и результаты пинга не сдвигают выбранный сервер. Клавиши-команды работают и в русской раскладке.

В подключённом состоянии TUI раз в тик читает счётчики байт адаптера `incy-cli` (`bridge.InterfaceBytes`, `GetIfEntry2Ex`) и показывает скорость TUN, время с `Status.StartedAt` и порты; в режиме прокси скорости нет. Под списком выводится трафик и срок подписки из полей `subscriptions.userInfoUpload/Download/Total/Expire` (байты и unix-секунды или миллисекунды). Для старой схемы без этих колонок `Subscriptions` может вернуть ошибку — TUI её игнорирует и просто не показывает квоту.

Цикл TUI опрашивает состояние каждые 400 мс. Меняй модель в этом цикле. `pingAll` последовательно проверяет серверы в фоновой горутине и возвращает результаты через канал. При добавлении поиска или сортировки сопоставляй результаты с устойчивым ID сервера. Сейчас используется индекс, поэтому перезагрузка списка во время замеров ограничена. `fit` убирает управляющие символы и учитывает ширину графем через `uniseg`.

У `cmdPing` при активном CLI замер идёт через HTTP-прокси текущего подключения. Без подключения используется `PingConfig`. Для него и для `pingAll` нужны `SetAssetsPath` и `StripInbounds`. Значение 10000 мс обычно означает отсутствие результата. Проверь занятые порты и набор геоданных. Эти пробы читают сохранённый конфиг сервера и не заменяют проверку новых правил через `route`.

## Сборка и проверки

В корне репозитория запусти PowerShell 7. В `go.mod` указан Go 1.26.0, для воспроизведения релиза v0.1.0 используй Go 1.27.5 на Windows x64.

```powershell
$env:CGO_ENABLED = '0'
go version
go test -count=1 ./...
go vet ./...
go build -trimpath -o .\dist\incy-cli-dev.exe .
.\dist\incy-cli-dev.exe --version
.\dist\incy-cli-dev.exe status
.\dist\incy-cli-dev.exe service status
.\dist\incy-cli-dev.exe route
```

Обычная сборка выводит `dev`. При ошибке сборки не используй старый бинарник как доказательство успеха. Применяй `gofmt` к изменённым файлам Go. После изменений проверь `git diff --check`.

| Что изменилось | Минимальная проверка |
|---|---|
| TUI | `go test ./internal/cli -run 'TestFrames|TestKeys|TestInstallAction'`. Проверь узкое окно, кириллицу, эмодзи, выход с сохранением VPN. |
| Правила и DNS | `go test ./internal/bridge -run TestRouting`. Проверь обычный и балансируемый сервер, приоритеты, несовпадение геоданных и устаревший ключ. |
| TUN и служба | `go test ./internal/bridge -run 'TestBuildModes|TestRejectInvalidProfile|TestSplitRoutes|TestService|TestProfileApproval'`. Для установленной остановленной службы `service check` кратковременно запускает самопроверку без VPN. Она проверяет загрузку библиотек и сборку конфигураций, без проверки трафика. |
| Реальный прокси | `.\smoke.ps1 -Incy .\dist\incy-cli-dev.exe` подключается к реальному серверу, делает внешние запросы и останавливает тестовый прокси. Запускай только при свободном CLI и согласованной сетевой проверке. |
| Системный TUN | Пользователь сам отключает GUI, подключается в TUI, проверяет `status`, нужные сайты и отключение. После отключения проверь отсутствие маршрутов CLI. Отдельно запиши, какие проверки действительно выполнены. |
| Подписки | `go test ./internal/subs ./internal/incydb ./internal/cli -run 'TestDecode|TestParse|TestFetch|TestSubscriptions|TestRefresh|TestBackup|TestSelectSub|TestRunSub'`. Тесты используют вымышленные ссылки и локальный `httptest`; реальную подписку не проверяй при активном GUI. |

## Git и выпуск версии

Рабочая ветка — `main`, репозиторий — [rraild/incy-cli](https://github.com/rraild/incy-cli). Добавляй в индекс только относящиеся к задаче файлы. Сверяй `git diff --cached --stat`, `git diff --cached --check` и сам diff. Коммиты и теги подписывай. Если подпись недоступна, сообщи об этом и сохрани изменения. Не отключай подпись.

При согласованной публикации отправляй только `main` командой `git push --no-follow-tags origin main:main`. Проверяй подпись конкретного коммита на GitHub из PowerShell.

```powershell
$sha = git rev-parse HEAD
gh api "repos/rraild/incy-cli/commits/$sha" --jq '.commit.verification.verified'
```

- [install.ps1](install.ps1) собирает клиент из исходников, заменяет локальный EXE и меняет пользовательский PATH. Не запускай для обычной проверки сборки.
- [scripts/release.ps1](scripts/release.ps1) принимает `-Version vX.Y.Z` с числовыми компонентами. Скрипт проверяет модули, тесты, vet, встраивает версию и создаёт `dist/incy-cli.exe` и `dist/SHA256SUMS.txt`.
- Только для согласованного выпуска обнови [заметки](.github/release-notes.md), проверь новый номер и целевой коммит, создай подписанный тег через `git tag -s` и отправь только этот тег. [GitHub Actions](.github/workflows/release.yml) запускается при отправке тега вида `v*.*.*`. Обычный push в main релиз не создаёт.
- Дождись успеха задач `build` и `publish`, проверь [Releases](https://github.com/rraild/incy-cli/releases), оба файла, SHA-256 скачанного EXE и `--version`. Подпись GitHub Verified относится к коммиту или тегу. У файла EXE отдельный механизм подписи Windows.

## Обновление подписки

Сначала проверяй `sub refresh` на тестовой базе. Даже `--dry-run` отправляет запрос провайдеру: не запускай его на реальной подписке без согласия. `PreviewSubscriptions` выполняет SQL на временной копии с откатом. При `--dry-run` исходная база не открывается на запись и резервная копия не создаётся. Обычное обновление требует `--replace-groups` при удалении групп Desktop и `--allow-partial` при пропуске ссылок. Эти флаги независимы. Ошибка загрузки, HTTP 206 или пустой список серверов отменяют запись с любыми флагами. При неоднозначном имени или префиксе указывай номер из `sub`.

`incy-cli sub refresh [all|<n>|<id-prefix>|<name>]` в [sub_refresh.go](internal/cli/sub_refresh.go) работает без Desktop и без deeplink (в приложении нет ссылки обновления подписки). Сначала проверяются `guiRunning` (`incy.exe`, `incy-worker.exe` через Toolhelp32 в `gui_windows.go`) и `bridge.ReadStatus()` (активное подключение CLI); затем выбранные подписки скачиваются `subs.Fetch` (UA `INCY/1.0 (Desktop)`, fallback-хосты из `fallbackHostsCsv`, ошибки без пути и query) и разбираются `subs.ParseResponse` (plain/base64/gzip, префиксы `base64:`, `gzip:` и их комбинации; ссылки VLESS, Trojan, Shadowsocks без плагинов, Hysteria2/hy2, VMess, SOCKS5; JSON-конфиг отклоняется). `subs.BuildFullConfig` собирает конфигурацию в структуре Desktop (`fullConfigJson`): плоские `settings` без `servers`/`vnext`, DNS `dns_out` (`77.88.8.8`/`8.8.8.8` DoH), `hosts`, правила `geosite`/`geoip`, `direct`/`block`/`proxy`; Hysteria2 кладёт obfs в `finalmask`. Если хоть одна подписка не скачалась или не собралась, база не меняется.

Перед записью `Backup` резервирует новое имя через `O_EXCL` и создаёт снимок `VACUUM INTO` в `%LOCALAPPDATA%\incy-cli\backups`. Внутри транзакции `RefreshSubscriptions` повторно проверяет URL, `isEnabled`, `lastUpdated`, `serversCount` и наличие групп (`routing.balancers` с элементами). Затем заменяет серверы выбранных подписок. Для совпавших записей сохраняются ID и `createdAt`; `latency`/`lastConnected`/`isActive` сбрасываются. Группы можно восстановить обновлением в Desktop. CLI обновляет квоту и метаданные провайдера при их наличии, `lastUpdated` и `serversCount` — всегда. Если установлена служба, CLI напоминает про `incy-cli service refresh`.

## Обновление клиента

`incy-cli update` в [update.go](internal/cli/update.go) читает последний релиз через GitHub API, сравнивает тег `vX.Y.Z` с `cli.Version` (`dev` считается старее любого релиза) и без флагов только проверяет обновление. `--install` скачивает `incy-cli.exe` и `SHA256SUMS.txt`, сверяет SHA-256, создаёт временный файл рядом с целевым EXE и заменяет его, сохраняя предыдущий как `incy-cli.exe.old`; переименование работающего EXE разрешено Windows и Unix, активный демон продолжает работать до переподключения. `--rollback` меняет EXE с `.old` местами. Служба использует отдельную копию EXE в Program Files и автоматически не обновляется. Команда не публикует и не трогает пользовательские данные INCY.

## Как передать результат

Укажи изменённые файлы и поведение, хеш коммита, выполненные проверки, известные ограничения и необходимость обновлять профиль или саму службу. Если реальный TUN не проверялся, скажи об этом явно. Изменения пользовательских команд отражай в справке и README.
