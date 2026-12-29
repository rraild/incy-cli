# Общий шлюз INCY на Linux

Один пользовательский сервис запускает ядро INCY. На каждый Compose-проект
нужен один `relay` в сети приложения. Пароль и библиотеки остаются на хосте.
Если шлюз недоступен, `relay` закрывает новые соединения. У шлюза нет прямого
выхода для трафика приложений. Начальный профиль использует Hysteria2 с TLS.

## Установка

Скопируй сборку для своей архитектуры в `~/.local/bin/incy-cli` с правами
`755`, а из того же выпуска INCY Desktop — `libincycore.so` и `libxray_ffi.so`
в `~/.local/lib/incy-cli`. Следующие команды выполняй из `examples/gateway`:

```sh
install -d -m 700 ~/.config/incy-gateway ~/.local/state/incy-gateway/socket
mkdir -p ~/.config/systemd/user
install -m 644 incy-gateway.service ~/.config/systemd/user/
(umask 077; touch ~/.config/incy-gateway/server.json)
chmod 600 ~/.config/incy-gateway/server.json
```

Заполни `~/.config/incy-gateway/server.json` в редакторе. Не передавай пароль
через аргументы команды и не добавляй файл в Git. Пример с вымышленными данными:

```json
{"server":"vpn.example.test","port":443,"password":"example-only"}
```

Если имя сертификата отличается от `server`, укажи его в поле `sni`.

```sh
systemctl --user daemon-reload
systemctl --user enable --now incy-gateway.service
~/.local/bin/incy-cli gateway --check --socket "$HOME/.local/state/incy-gateway/socket/proxy.sock"
```

Для запуска при загрузке без входа в систему проверь `loginctl show-user
"$USER" -p Linger`. При необходимости администратор может включить этот
режим командой `loginctl enable-linger USER` для нужного пользователя.

## Приложения

Для локальных клиентов, если порт `127.0.0.1:18081` свободен:

```sh
install -m 644 incy-relay.service ~/.config/systemd/user/
systemctl --user daemon-reload
systemctl --user enable --now incy-relay.service
~/.local/bin/incy-cli relay --check
curl -q --noproxy '' --proxy socks5h://127.0.0.1:18081 -I https://example.org
curl -q --noproxy '' --proxy http://127.0.0.1:18081 -I https://example.org
```

Для Docker скопируй сервис `vpn` из [compose.yaml](compose.yaml) в каждый
проект и подключи его к сети приложения. При необходимости задай `INCY_UID`
и `INCY_GID` по `id -u` и `id -g` владельца сокета. Пример рассчитан на Docker
без переназначения UID. При монтировании каталога сокет можно пересоздать без
перезапуска контейнера. Не добавляй `ports` или `network_mode: host`: флаг
`--container` открывает прокси без пароля на всех IPv4-интерфейсах контейнера.
К этой сети должны иметь доступ только доверенные приложения.

Укажи в приложении `socks5h://vpn:18081` или `http://vpn:18081` и настрой
`NO_PROXY` для внутренних адресов. Сохрани правила отдельных приложений, если
им нужен прокси только для некоторых запросов. Для ожидания готовности добавь
в сервис приложения `depends_on: {vpn: {condition: service_healthy}}`.

## Проверка и смена сервера

Для выбора из списка установи актуальный клиент на обоих компьютерах.
На компьютере с Desktop выполни `incy-cli gateway sync user@host`. Используй
только доверенный хост: SSH передаёт параметры доступа ко всем серверам из
локальной базы. Команда запускает на Linux `~/.local/bin/incy-cli gateway import`
и передаёт список через стандартный ввод. Хост должен быть в `known_hosts`,
а SSH должен работать без интерактивного ввода. Список хранится в
`~/.config/incy-gateway/servers.json` (права `600`). Синхронизация заменяет
только список, текущий `server.json` и работающий сервис сохраняются.

Поддерживаются Hysteria2 TLS, VLESS TCP Reality, VLESS XHTTP TLS и группы
`leastPing` с одним префиксом. Для группы шлюз сам создаёт правила и проверяет
задержку через `www.gstatic.com/generate_204`. Отдельные участники, которых нет
в основном списке, появляются в конце с именем группы и номером. Неподдерживаемый
профиль отменяет синхронизацию. После изменений в Desktop повтори `gateway sync`.

В терминале Linux запусти `incy-cli`, выбери строку стрелками и нажми Enter.
Или используй `incy-cli ls` и `incy-cli on 3`. Клиент запускает временное ядро
с отдельным приватным сокетом и проверяет HTTPS к `www.gstatic.com/generate_204`.
Если проверка не прошла, прежнее подключение остаётся. При успехе клиент заменяет
`server.json` выбранным профилем и перезапускает пользовательскую службу.
Если запуск, проверка SOCKS5 или повторная проверка HTTPS не удалась, CLI пытается восстановить старый
файл и снова запустить службу. Сохрани копию начального файла в закрытом
каталоге перед переходом на новый формат, если планируешь откат версии CLI.
`r` обновляет список, `q` и Esc закрывают TUI без остановки шлюза.

`gateway --check` и `relay --check` проверяют ответ SOCKS5 до ядра. Доступ
к провайдеру проверяй отдельным HTTPS-запросом через нужный прокси. Для смены
сервера обнови `server.json` и выполни `systemctl --user restart incy-gateway`.
Текущие соединения прервутся, новые пойдут через обновлённый шлюз. При замене
самого бинарника перезапусти службы и пересоздай сервис `vpn` в каждом проекте
командой `docker compose up -d --no-deps --force-recreate --wait vpn`: Docker
может сохранить старый файл в привязке.
