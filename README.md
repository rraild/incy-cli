# incy-cli

Терминальный клиент INCY для Windows, Linux и macOS на Apple Silicon.
Использует ядро, базу серверов и геоданные установленного INCY Desktop.
После добавления подписки подключаться можно из терминала при закрытом Desktop.

| Платформа | Файл | Режим |
|---|---|---|
| Windows x64 | [`incy-cli.exe`](https://github.com/rraild/incy-cli/releases/latest/download/incy-cli.exe) | Системный TUN с `wintun.dll` или локальный прокси |
| Linux x64 | [`incy-cli-linux-amd64`](https://github.com/rraild/incy-cli/releases/latest/download/incy-cli-linux-amd64) | Локальный прокси или общий шлюз, экспериментально |
| Linux ARM64 | [`incy-cli-linux-arm64`](https://github.com/rraild/incy-cli/releases/latest/download/incy-cli-linux-arm64) | Локальный прокси или общий шлюз, экспериментально |
| macOS Apple Silicon | [`incy-cli-darwin-arm64`](https://github.com/rraild/incy-cli/releases/latest/download/incy-cli-darwin-arm64) | Системный VPN приложения для iPhone/iPad или локальный прокси Desktop, экспериментально |

[Контрольные суммы SHA-256](https://github.com/rraild/incy-cli/releases/latest/download/SHA256SUMS.txt) · [Все релизы](https://github.com/rraild/incy-cli/releases)

## Быстрый старт: Windows

**[Скачать incy-cli.exe для Windows x64](https://github.com/rraild/incy-cli/releases/latest/download/incy-cli.exe)** · [Все релизы и SHA-256](https://github.com/rraild/incy-cli/releases)

1. Установи INCY Desktop, добавь подписку и дождись загрузки серверов.
2. Отключи VPN в графическом приложении и открой скачанный EXE двойным щелчком.
3. По желанию нажми `i`, затем Enter и подтверди установку службы Windows.
   Это позволит подключаться без повторного запроса UAC. Если служба уже
   установлена, этот шаг не нужен.
4. Выбери сервер стрелками ↑ и ↓ и нажми Enter.
5. Нажми Enter на активном сервере для отключения или `q` для выхода с сохранением подключения.

Для команд в PowerShell из папки с файлом используй `.\incy-cli.exe status --ip`.
Программа запускается без Go и Git. Установка службы не добавляет EXE в PATH.

## macOS: INCY для iPhone или iPad

Если уже пользуешься мобильным INCY на Mac с Apple Silicon, оставь его
установленным. В приложении выбери сервер и разреши создание VPN-профиля
macOS. Для управления этим профилем достаточно `incy-cli-darwin-arm64`.
После проверки SHA-256 переименуй файл в `incy-cli` и выполни:

```sh
chmod +x ./incy-cli
./incy-cli mobile status   # состояние и счётчики трафика, если доступны
./incy-cli mobile tui      # управление системным VPN
./incy-cli mobile open     # открыть мобильное приложение
./incy-cli mobile on       # запросить подключение выбранного в приложении сервера
./incy-cli mobile off      # запросить отключение VPN приложения
```

Без базы Desktop, переопределений `INCY_*_DIR` и активного демона CLI команды
`./incy-cli` и `./incy-cli status` автоматически используют мобильный режим.
В TUI выбери сервер стрелками и нажми **Enter один раз**. INCY перезапустится
в фоне и подключит выбранный сервер. При переключении VPN ненадолго прервётся.
Повторный Enter на уже подключённом сервере оставит соединение как есть.
Для отключения перейди на верхнюю строку «Управление VPN» и нажми Enter дважды.
Esc отменяет подтверждение, `o` открывает INCY, `r` обновляет список,
`q` закрывает интерфейс с сохранением подключения. Работает русская раскладка.

`mobile on` и `mobile off` отправляют запрос через `scutil` по идентификатору
профиля INCY. Проверь результат через `mobile status`. Команда `mobile status --ip`
при активном VPN показывает IP запроса к httpbin.org с системной маршрутизацией.
Обычные `on` и `off` относятся к локальному прокси CLI. Мобильный режим
использует VPN самого приложения, локальные порты SOCKS5 и HTTP не открывает.
Активный Tailscale (`io.tailscale.ipn.macos` или `io.tailscale.ipn.macsys`)
не блокирует запуск INCY в CLI. Клиент управляет только профилем INCY.
Маршрутизация и DNS при совместной работе зависят от настроек обоих приложений.

### Выбор сервера из терминала

Мобильное приложение хранит список серверов и подписки отдельно от Desktop.
`./incy-cli mobile ls` и TUI читают локальный список INCY для iPhone/iPad.
В мобильном режиме также работает `./incy-cli ls`. Звёздочка отмечает выбор
в приложении. Пинг берётся из последнего сохранённого замера. `r` перечитывает
список и выбор. `mobile ls --json` возвращает имя, протокол, признак выбора
и доступную задержку. Клиент читает `saved_configs.json` без изменений.

Переключение проверено с мобильным INCY 2.7.6 и серверами подписки с полной
конфигурацией. CLI закрывает приложение, останавливает прежний туннель,
обновляет `selected_config_id.json` и `selected_config_fingerprint.json`
в общей папке INCY и запускает `incy://connect` в фоне. CLI проверяет
состояние VPN и имя сервера в конфигурации системного профиля. Доступность
сайтов при этом не проверяется. При сбое запуска CLI пытается восстановить
прежний выбор и подключение. Формат файлов внутренний и может измениться.

`./incy-cli mobile pick` открывает INCY на Mac. Выбери сервер в самом
приложении. В TUI то же самое делает клавиша `o`. Открытие окна не отправляет запросов
на подключение или отключение VPN.

Apple «Команды» могут сохранить команду, даже если macOS не находит действие
INCY «Подключить к серверу». Это наблюдалось с INCY 2.7.6 для iPhone на M4 Pro.
Если действие доступно, `./incy-cli mobile pick --shortcut` запускает ранее
созданную команду `INCY Выбрать сервер` с параметром «Спрашивать каждый раз».
Это экспериментальный режим. Выбор сервера может сразу переключить VPN.

Чтобы подключаться по имени
прямо из терминала, создай в Apple «Командах» быструю команду с действием INCY
для подключения к конкретному серверу, выбери сервер и назови команду,
например, `INCY: Стокгольм`.

```sh
./incy-cli mobile shortcuts
./incy-cli mobile on Стокгольм
```

`mobile shortcuts` и TUI показывают созданные команды с префиксом `INCY: `.
Используй его только для доверенных команд: CLI запускает всю команду по
точному имени, без проверки её действий. Для обновления подписок и изменения
правил используй приложение. В INCY 2.7.6 на M4 Pro проверены чтение статуса,
счётчиков и работа TUI. Отправка запросов на переключение VPN и запуск
конкретной быстрой команды проверены на имитации ответов macOS.

## Быстрый старт: локальный прокси Desktop на Linux и macOS

Установи [INCY Desktop](https://github.com/INCY-DEV/incy-platforms/releases)
для своей архитектуры и добавь подписку. Для Linux нужна система с glibc.
На Mac с Apple Silicon выбери `incy-macos-arm64.dmg`. Для локального прокси
нужны `libincycore.dylib` и база серверов Desktop.

Для сборки из исходников выполни в корне репозитория с Go 1.26 или новее:

```sh
CGO_ENABLED=0 go build -trimpath -o incy-cli .
```

Если используешь готовую сборку, переименуй файл из таблицы в `incy-cli`.
После проверки SHA-256 выполни из каталога с программой:

```sh
chmod +x ./incy-cli
./incy-cli doctor
./incy-cli ls
./incy-cli
```

Выбери сервер и нажми Enter. Клавиша `q` оставляет прокси в фоне.
Для подключения из командной строки есть `./incy-cli on`, для остановки —
`./incy-cli off`. **Только приложения, настроенные на прокси, используют
соединение CLI.** Системные маршруты не меняются. Узнай порты через
`./incy-cli status`. Пример с обычным портом SOCKS5 и разрешением имён
через прокси: `curl --proxy socks5h://127.0.0.1:10808 https://example.org`.
Служба Windows и клавиша `i` на этих платформах недоступны.

На Linux CLI ищет базу в `~/.local/share/incy`, настройки в `~/.config/incy`
(учитывает `XDG_DATA_HOME` и `XDG_CONFIG_HOME`), библиотеку `libincycore.so`
в том числе в `/opt/incy/lib/app/resources/bin`. На macOS данные обычно лежат
в `~/Library/Application Support/incy`, а `libincycore.dylib` — внутри
`/Applications/INCY.app`. Если `doctor` показывает `MISSING`, можно задать
абсолютные пути к каталогам:

- `INCY_DATA_DIR` — `incy.db`, `geo` и `geo_profiles`;
- `INCY_PREFS_DIR` — `preferences.json` и `routing`;
- `INCY_CORE_DIR` — каталог с библиотекой ядра. Для переносного Linux-архива,
  например: `export INCY_CORE_DIR="$HOME/incy/lib/app/resources/bin"`.
  В INCY Desktop 3.9.12 оставь рядом `libincycore.so` и `libxray_ffi.so`.
  Если второй библиотеки нет, `doctor` найдёт ядро, но покажет `load: FAIL`.

Состояние CLI и избранное хранятся в `~/.cache/incy-cli` на Linux
(`XDG_CACHE_HOME`) или `~/Library/Caches/incy-cli` на macOS. Проверка
процессов перед `sub refresh` требует `/bin/ps`. Перед записью закрой Desktop.

На Ubuntu 26.04 ARM64 проверены TUI, фоновый процесс, SOCKS5, HTTP и правила
маршрутизации с ядром INCY Desktop 3.9.12 и локальным тестовым сервером.
На той же платформе проверен общий шлюз Hysteria2 с подключением к провайдеру
через SOCKS5 и HTTP CONNECT. Linux x64 пока проверен только сборкой.

На macOS 26.6.2 (Apple M4 Pro) с ядром `2.4.5-ferrum.20` из INCY Desktop
3.9.12 проверены чтение тестовой базы, подключение и отключение через TUI,
выход с сохранением прокси, `ping` и правила `route` для доменов и IPv4.
HTTPS-запросы через SOCKS5 и HTTP CONNECT прошли на локальный тестовый сервер.
Подключение к провайдеру на Mac пока не проверялось.

## Общий прокси для Docker и приложений Linux

`incy-cli gateway` запускает общее ядро INCY с выходом через Hysteria2 или VLESS.
`incy-cli relay` передаёт TCP-соединения от приложений в его Unix-сокет.
На хосте адрес по умолчанию — `127.0.0.1:18081`, в каждом Compose-проекте —
`vpn:18081`. Настройки приложений определяют, какие запросы идут через прокси.
Системные маршруты и DNS не меняются. UDP через SOCKS5 не поддерживается.

Для этого режима достаточно библиотек ядра. База Desktop, геоданные, TUN и
права root не нужны. [Настройка systemd и Docker Compose](examples/gateway/README.md).
При стандартной установке с `~/.config/incy-gateway/server.json` (права `600`),
без базы Desktop и переопределений `INCY_*_DIR`, команда `incy-cli` открывает
список серверов общего шлюза. Изначально в нём один настроенный сервер.

Чтобы перенести список с компьютера с INCY Desktop, выполни **на этом компьютере**
`incy-cli gateway sync raspberry`, где `raspberry` — доверенный SSH-хост Linux
с установленным `~/.local/bin/incy-cli`. Для SSH нужны уже проверенный ключ
хоста и вход без запроса пароля. Команда передаёт по SSH имена и параметры
подключения, включая секреты серверов. База Desktop и ссылка подписки остаются
на исходном компьютере. После обновления списка в Desktop повтори синхронизацию.

На Linux запусти `incy-cli`, выбери сервер или группу стрелками и нажми **Enter**.
Клиент проверит HTTPS через новый профиль и перезапустит `incy-gateway.service`.
**Переключение прервёт текущие соединения всех приложений общего шлюза.**
Повторный Enter на работающем сервере оставляет подключение как есть.
`r` перечитывает список, `q` или Esc закрывает экран с сохранением подключения.
Также доступны `incy-cli ls`, `incy-cli ls --json` и `incy-cli on 3` (номер из `ls`,
имя или его уникальная часть). `*` отмечает выбранный профиль.

Раз в пять секунд TUI проверяет SOCKS5 на Unix-сокете и `127.0.0.1:18081`.
`status` и `doctor` показывают состояние этих двух точек, `status --ip`
проверяет внешний IP через локальный прокси. Команды `off`, `on --proxy`
и `tui --proxy` относятся к отдельному прокси Desktop. Для нестандартного
пути используй `gateway --check --socket PATH`.

## Управление в терминале

Enter на другом сервере останавливает прежнее подключение CLI и запускает
новое. При смене сервера есть перерыв в работе VPN. Клавиша `p` запускает
поочерёдные замеры задержки в фоне, `r` перечитывает базу, `q` и Esc
закрывают только интерфейс. TUI не меняет выбранный в GUI сервер.

Поиск и избранное в TUI:

- `/` — поиск по имени, адресу, протоколу или ID сервера. Пробелы разделяют
  слова, регистр не важен; во время ввода работают Backspace и стрелки,
  Enter оставляет фильтр, Esc сбрасывает его.
- `f` — добавить или убрать выделенный сервер из избранного. Список хранится
  в `%LOCALAPPDATA%\incy-cli\tui.json` и не меняет настройки INCY Desktop.
- `v` — показать только избранные или снова все серверы.
- `s` — сортировка по задержке (серверы без результата внизу) или обратно
  в порядке базы. Во время `p` список пересортировывается без потери
  выделенного сервера.
- `t` — выбрать профиль маршрутизации INCY из загруженных в Desktop или
  «Правила сервера (профили выключены)». Выбор записывается в
  `preferences.json` INCY, то есть меняется и для Desktop; остальные
  настройки сохраняются. Менять профиль можно только при отключённом CLI.
  Если открыт INCY Desktop, он может перезаписать выбор своими настройками.
  После смены профиля при установленной службе нажми `i`, затем Enter
  (или выполни `incy-cli service refresh`), и подключись заново.

Клавиши-команды работают и в русской раскладке (`й`, `з`, `к`, `ш`, `а`,
`м`, `ы`, `е`).

При активном подключении CLI внизу окна показываются скорость через
TUN-адаптер `incy-cli` (`↓` приём, `↑` отдача), время подключения и порты.
В режиме `--proxy` скорость не измеряется, остаются время и порты. Под
списком серверов выводится трафик и срок действия подписки подключённого
(или выделенного) сервера, если INCY сохранил данные провайдера
(`userInfoUpload/Download/Total/Expire`). При исчерпанной квоте или
истёкшем сроке эта строка подсвечивается предупреждением.

## Служба Windows

При установке Windows запрашивает подтверждение администратора. Устанавливай
службу из своей учётной записи администратора с включённым UAC. Для запуска
и остановки VPN в дальнейшем достаточно обычного терминала этой учётной
записи. В состоянии покоя `incy-cli service status` показывает `stopped`.
Служба запускается по требованию и не подключает VPN при загрузке компьютера.

| Команда | Действие |
|---|---|
| `incy-cli service install` | Установить службу и сохранить совместимые профили |
| `incy-cli service status` | Проверить состояние и количество профилей |
| `incy-cli service check` | Проверить остановленную службу, загрузку библиотек и сборку конфигураций без запуска VPN |
| `incy-cli service refresh` | Обновить профили и геоданные после изменения подписки |
| `incy-cli service remove` | Удалить службу и её копию профилей |

**Перед обновлением или удалением** отключи CLI командой `incy-cli off`.
Обновление профилей и удаление требуют подтверждения администратора.
Обновление пользовательского клиента через `install.ps1` не заменяет
исполняемый файл службы. Чтобы заменить его, удали службу, обнови клиент
и выполни `incy-cli service install` снова.

Служба `IncyCliTunnel` работает от имени LocalSystem и использует библиотеки
INCY из Program Files. Для неё создаётся папка `%ProgramFiles%\Incy CLI`
с программой, геоданными и копией профилей, включая данные авторизации.
Запись разрешена SYSTEM и администраторам, чтение также разрешено
установившему службу пользователю. Выбирай только доверенные подписки.
Файлы из этой папки не следует публиковать.

Клиент передаёт диспетчеру служб Windows идентификатор версии профиля
и два порта локального прокси. Служба сверяет идентификатор с сохранённым
списком. Если провайдер сменил параметры или добавил серверы, выполни
`incy-cli service refresh`. Профили без полной конфигурации, с внешними
файлами или неподдерживаемыми параметрами при импорте пропускаются.
Штатная служба `IncyTunnel` остаётся под управлением приложения INCY.

## Маршрутизация

CLI читает выбранный в INCY Desktop профиль, скачанный вместе с подпиской.
Его имя видно в TUI. Клавиша `t` в TUI позволяет переключить загруженный
профиль или выключить профили (правила сервера), записывая выбор в
`preferences.json` INCY. Используются порядок правил, исключения по доменам
и IP, регулярные выражения, GeoSite и GeoIP, DNS и записи hosts.
Если профиль содержит контрольные суммы геоданных, оба файла должны
им соответствовать. Для встроенных режимов и при отключённых профилях
остаются правила, сохранённые в конфигурации сервера.

- `incy-cli route` показывает профиль и количество правил.
- `incy-cli route example.org` проверяет домен в локальном ядре. Результат
  `direct` означает прямое соединение, `proxy` — VPN, `block` — блокировку.
  Проверка работает без подключения к сайту и без разрешения имени в IP.
  Для проверки IP передай адрес IPv4 отдельно.
- После изменения профиля отключи соединение CLI. Если установлена служба,
  нажми **i**, затем **Enter** и подтверди обновление в Windows один раз
  либо запусти `incy-cli service refresh`. Затем подключись заново.
  Обычные подключения с актуальным профилем обходятся без UAC.

Для доменных правил в TUN ядру нужно увидеть имя сайта. Если оно скрыто
или приложение подключается по IP, могут сработать правила для IP либо
маршрут по умолчанию. Поддерживаются DNS через HTTPS, UDP и TCP.
Профили с FakeDNS и DoT пока не поддерживаются.

## Режимы

**TUN** включён по умолчанию в Windows. CLI создаёт свой адаптер
`incy-cli` и проверяет наличие двух маршрутов /1 для каждого из IPv4 и IPv6.
Адаптер GUI `tun_incy` остаётся под управлением приложения. CLI не запускает
второй TUN поверх активного VPN в GUI. Перед повторным подключением через GUI
выполни `incy-cli off`.

Настройки [TUN в Xray](https://xtls.github.io/ru/config/inbounds/tun.html)
задаются в `internal/bridge/tun.go`. Системные запросы к виртуальному
DNS-адресу направляются в DNS-модуль профиля. При отсутствии DNS в профиле
используются 1.1.1.1 и 8.8.8.8. Отдельные настройки
GUI, например kill switch и правила для приложений, CLI не переносит.
При отключении, сбое или переключении сервера трафик может идти напрямую.

**Прокси** можно выбрать через `incy-cli tui --proxy` или
`incy-cli on --proxy`. Он работает без прав администратора и не меняет
маршруты Windows. В этом режиме приложения должны явно использовать
локальный прокси. Смотри адреса в `incy-cli status`, особенно когда
порты 10808/10809 заняты приложением. CLI использует запасную пару
20808/20809. Оба режима открывают локальные SOCKS5 и HTTP на
127.0.0.1 без пароля.

## Команды

| Команда | Действие |
|---|---|
| `incy-cli` или `incy-cli tui` | Выбор сервера в терминале |
| `incy-cli ls` | Серверы и сохранённая задержка |
| `incy-cli use <сервер>` | Записать выбор в настройки INCY |
| `incy-cli on [сервер]` | Подключить по имени, части имени или префиксу ID |
| `incy-cli on --proxy [сервер]` | Запустить локальные прокси |
| `incy-cli off` | Остановить только процесс подключения CLI |
| `incy-cli status [--ip]` | Режим, адаптер, порты и по запросу внешний IP |
| `incy-cli ping [сервер]` | При работающем демоне проверить его соединение, иначе — конфигурацию сервера. Код ядра `10000` означает отсутствие замера и возвращает ошибку |
| `incy-cli sub` | Номера, названия и короткие ID подписок без ссылок |
| `incy-cli sub add <url>` | Передать ссылку в INCY Desktop |
| `incy-cli sub refresh [all\|<n>\|<id-prefix>\|<name>] [--dry-run] [--replace-groups] [--allow-partial]` | Проверить или обновить серверы и квоту подписки |
| `incy-cli import <данные>` | Передать подписку графическому приложению |
| `incy-cli update [--install|--rollback]` | Проверить или установить обновление с GitHub Releases |
| `incy-cli doctor` | Проверить установку и маршруты |

В режиме TUN команда `status --ip` обращается к `https://httpbin.org/ip`
через системную маршрутизацию, без явного прокси. В режиме прокси она
использует HTTP-порт демона. IP относится к этому конкретному запросу.

## Обновление подписки

`incy-cli sub refresh` скачивает подписку по сохранённому в базе URL и заменяет
её серверы и данные о трафике без запуска INCY Desktop. Это нужно, когда
приложение закрыто, а провайдер сменил серверы или обновил квоту. Перед
запуском закрой INCY Desktop и отключи CLI командой `incy-cli off`; при
запущенном приложении или активном подключении CLI команда отказывается
работать и ничего не меняет.

Начни с проверки одной подписки:

```powershell
incy-cli sub
incy-cli sub refresh 1 --dry-run
```

`--dry-run` обращается к провайдеру и проверяет обновление на временной копии
базы. Команда показывает, сколько записей добавится, обновится и удалится,
включая группы. Она не меняет исходную базу и не создаёт резервную копию.
`incy-cli sub refresh 1` скачает подписку заново и применит изменения.
Обычные серверы, которые исчезли из списка провайдера, будут удалены.

В двух случаях CLI по умолчанию показывает план и отменяет запись для всех
выбранных подписок. Если принимаешь последствия, добавь указанные флаги:

- `--replace-groups` разрешает удалить группы и балансировщики Desktop.
  CLI создаёт только отдельные серверы. Чтобы вернуть группы, обнови
  подписку в INCY Desktop.
- `--allow-partial` разрешает пропустить повреждённые и неподдерживаемые
  ссылки. Соответствующие старые серверы могут исчезнуть. Если не осталось
  ни одного подходящего сервера, флаг не разрешает запись.

Если есть оба риска, нужны оба флага. У каждой новой команды свой набор
разрешений. `--dry-run` сохраняет режим просмотра при любых флагах.

### Что обновляется

- Без аргумента или с `all` обновляются все включённые подписки. Можно указать
  номер из `incy-cli sub`, префикс ID от 8 символов или имя подписки. Если
  имена или префиксы совпали, укажи номер.
- Понимаются списки ссылок в открытом виде, base64 и gzip (включая префиксы
  `base64:`, `gzip:`, `base64:gzip:`, `gzip:base64:`), а также ссылки VLESS,
  Trojan, Shadowsocks (без плагинов), Hysteria2/hy2, VMess и SOCKS5. Если
  используется fallback-хост провайдера, он берётся из `fallbackHostsCsv`.
- Если хотя бы одна выбранная подписка не скачалась или не разобралась, база
  не изменяется. Перед записью создаётся резервная копия
  `%LOCALAPPDATA%\incy-cli\backups\incy-<дата-время>.db`. При совпадении имён
  добавляется номер. Копии содержат ключи доступа, не публикуй их.
- Для каждого сервера собирается конфигурация Xray. CLI старается сохранить
  ID серверов с прежним названием, чтобы они остались в избранном.
- Готовая JSON-подписка с конфигом и неполный ответ HTTP 206 отклоняются.
  `sub add` и `import` не повторяют ссылку в ответе. Учти, что сама команда
  с её аргументами может остаться в истории терминала.
- Если установлена служба `IncyCliTunnel`, после обновления подписки выполни
  `incy-cli service refresh` (или нажми **i**, затем **Enter** в TUI), иначе её
  сохранённые профили останутся прежними.

## Обновление клиента

Команда `incy-cli update` обращается к последнему опубликованному релизу
GitHub (`rraild/incy-cli`) и сравнивает его тег с версией клиента. Без
флагов (и с `--check`) она только проверяет наличие обновления и печатает
ссылку на релиз. Для сборки `dev` выводится последний тег релиза.

- `incy-cli update --install` скачивает сборку для своей ОС и архитектуры
  и `SHA256SUMS.txt`, проверяет SHA-256 и заменяет текущий файл. Если нужной
  сборки в релизе нет, обновление останавливается. Предыдущий файл сохраняется
  рядом с суффиксом `.old`. Перезапусти `incy-cli`,
  чтобы использовать новую версию; активное подключение CLI продолжит
  работать на старой версии до переподключения.
- `incy-cli update --rollback` возвращает предыдущую сборку из `.old`.
  Повторный вызов меняет файлы обратно. Если резервной копии нет, команда
  сообщает об ошибке.
- Служба `IncyCliTunnel` использует отдельную копию EXE в
  `%ProgramFiles%\Incy CLI`, поэтому обновление клиента её не заменяет.
  Чтобы обновить и службу, выполни `incy-cli service remove`, затем
  `incy-cli service install` с подтверждением UAC. Активный VPN при этом
  отключи командой `incy-cli off`.
- Команда проверяет только SHA-256 по `SHA256SUMS.txt`; подпись Windows
  скачанного файла не проверяется.

## Сборка и релизы

Для установки из исходников запусти `.\install.ps1` в PowerShell с Go в PATH.
Скрипт копирует программу в `%LOCALAPPDATA%\Programs\incy-cli` и добавляет
каталог в пользовательский PATH. В новом терминале будет доступна команда `incy-cli`.

При отправке тега вида `v0.1.0` GitHub Actions собирает четыре файла,
запускает тесты на Windows, Linux x64/ARM64 и macOS ARM64 и проверяет запуск
каждой сборки. Для проверки вызовов библиотеки в Unix тест компилирует
локальную заглушку через `cc`. После успешных проверок публикуются четыре
клиента и общий `SHA256SUMS.txt`.
Локальная сборка релиза в PowerShell 7 выполняется командой
`.\scripts\release.ps1 -Version v0.1.0`. Проверить номер версии можно
командой `.\dist\incy-cli.exe --version`.

## Проверка и диагностика

```powershell
go test ./...
go vet ./...
go build -o incy.exe .
.\smoke.ps1
```

`smoke.ps1` проверяет прокси с реальным сервером и требует отсутствия
запущенного CLI-демона. Действующий TUN приложения можно оставить включённым.
Для проверки системного TUN выполни шаги из раздела «Быстрый старт: Windows»,
затем проверь, что после `off` маршруты CLI исчезли. При ошибке службы проверь `incy-cli service status` и `incy-cli service check`.
Журнал отдельного демона находится в `%LOCALAPPDATA%\incy-cli\daemon.log`. Файл `daemon.json` содержит
токен управления, его не следует публиковать.

## How it works

### Daemon

Windows TUN uses the optional on-demand service when installed. Proxy mode
and the fallback TUN implementation spawn a detached `incy-cli __daemon` that:

1. opens the core (`bridge.Open`), sets the geo assets path, starts
   Xray with a built config;
2. listens on `127.0.0.1:<ephemeral>` for a JSON-line control protocol
   (token-authenticated: `status`, `ping`, `stop`);
3. records `daemon.json` (pid, addr, token, ports) in the state dir
   (`%LOCALAPPDATA%\incy-cli` on Windows).

`incy-cli off` sends `stop`; the daemon removes its status file and stops
the core.

### Core loading

The core is a 69 MB Go c-shared library (Xray fork). Exports are
recovered from the app's JNA bindings:

```
IncycoreInitMemory() IncycoreVersion() IncycoreSetAssetsPath(dir)
IncycoreXrayStart(cfg) IncycoreXrayStop() IncycoreXrayIsRunning()
IncycorePingProxy(timeout, addr, url, &ms)
IncycorePingConfig(cfg, timeout, url, proxyAddr, &ms)
IncycorePingConfigs(cfg, timeout, url) -> char*   (JSON result)
IncycoreFreeString(p)
```

- **Windows**: `syscall.LoadDLL` + `FindProc` **at call time**. A cached
  `*syscall.Proc` across calls crashes the DLL's Go runtime (nil deref
  in the export's second asmcgocall) — FindProc per call is the fix.
- **Linux/macOS**: `purego` uses `dlopen`/`dlsym` for the same C API.
  The client builds with `CGO_ENABLED=0` and loads the Desktop library at runtime.

### Database

Reads are done on a **copy** of `incy.db` + `-wal` + `-shm` (the GUI
holds WAL locks), opened with `modernc.org/sqlite` (pure Go, no cgo).

### Geo assets

`Paths.GeoDir()` prefers the newest `geo_profiles/<hash>/` directory —
the profile-cut `geoip.dat`/`geosite.dat` with custom categories
(`geosite:torrent`, `geosite:win-spy`, custom `geoip:direct`, …) that
the server configs' routing rules reference — then `geo/`, then the
install dir.

### Ping

The core's probe is `IncycorePingConfig` — the same one the app uses for
list latencies. Two paths:

- **No daemon** (direct): load the core in-process, `SetAssetsPath`,
  ping with the server's stored config. Works while the GUI tunnel is
  up (separate process).
- **Daemon** (tunnel up): the core is **single-instance** —
  `PingConfig` refuses to start a second one and returns a flat
  `10000` with `"config ping unavailable while VPN is running
  (single-instance core)"`. So the daemon pings **through its own HTTP
  proxy** (plain `GET` to the test URL, measured end-to-end).

Traps worth knowing:

- Ping configs must have **inbounds stripped** (`StripInbounds`): a
  probe core binding the same ports as the running core (or the GUI)
  dies with `WSAEADDRINUSE` (os error 10048) → flat 10000.
- **Assets must be set first**, or geosite rules (`geosite:win-spy`)
  fail to load → flat 10000. The error message comes back as the
  function's `char*` return (only on failure).
- `timeoutSec` is ignored by the core; 10000 is its "no result" code.
- `incy-cli ping` while the daemon is up measures the **tunnel's** server
  (same limitation as the app's list while connected).

### Deep links

`incy://` URLs for bridging to the GUI: `connect|open`, `disconnect|
close`, `toggle`, `import/{base64}`, `add/{url}`, `routing/add`, and a
`crypt1` variant. Used by `incy-cli import`.

## Tools

- `tools/classdump` — class-file parser/disassembler for the app's
  Kotlin/Compose classes (recovering the native API from JNA call
  sites); `-disasm <filter>` and `-cp` modes.
- `tools/peexport` — PE export dumper with thunk disassembly.
