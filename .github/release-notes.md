## Выбор сервера в терминале на Windows, Linux и macOS

Скачайте файл своей платформы из **Assets** и сверьте SHA-256 с `SHA256SUMS.txt`.

| Платформа | Файл | Режим |
| --- | --- | --- |
| Windows x64 | `incy-cli.exe` | Системный VPN или локальный прокси через INCY Desktop |
| Linux x64 | `incy-cli-linux-amd64` | Локальный прокси Desktop или общий шлюз |
| Linux ARM64, включая Raspberry Pi | `incy-cli-linux-arm64` | Локальный прокси Desktop или общий шлюз |
| macOS Apple Silicon | `incy-cli-darwin-arm64` | Системный VPN приложения INCY для iPhone/iPad или прокси Desktop |

На Windows запустите EXE. На Linux и macOS переименуйте файл в `incy-cli`, выполните `chmod +x ./incy-cli` и запустите `./incy-cli`. Выберите сервер стрелками и нажмите **Enter**. **q** закрывает интерфейс с сохранением подключения.

## Что нового с v0.1.0

- **Linux:** общий шлюз для приложений и Docker с выбором серверов Hysteria2, VLESS и групп `leastPing`. `incy-cli gateway sync HOST` переносит список с Desktop на доверенный SSH-хост. Перед сменой сервера клиент проверяет HTTPS. При переключении кратковременно прерываются соединения всех приложений шлюза.
- **macOS:** выбор сервера мобильного INCY одним нажатием Enter. Приложение перезапускается в фоне. Команда `mobile off` отключает системный VPN INCY.
- **Desktop:** поиск `/`, избранное `f` и `v`, сортировка по задержке `s`, выбор правил `t`, квота подписки и время подключения. На Windows в режиме TUN отображается скорость.
- **Подписки Desktop:** `sub refresh --dry-run` показывает изменения, `sub refresh` создаёт резервную копию и обновляет базу. Перед обновлением закройте Desktop и отключите соединение CLI.
- **Обновление клиента:** `update` проверяет версию, `update --install` скачивает файл для вашей платформы и сверяет SHA-256, `update --rollback` возвращает предыдущую версию. Копия службы Windows обновляется отдельно.

Для режима Desktop нужна установка INCY с подпиской. Общий шлюз Linux требует библиотек ядра и настройки systemd. На Linux через прокси работают только настроенные приложения. Поддержка Linux и macOS экспериментальная.

[Инструкция и команды](https://github.com/rraild/incy-cli/blob/v0.2.0/README.md) · [Настройка шлюза Linux и Docker](https://github.com/rraild/incy-cli/blob/v0.2.0/examples/gateway/README.md)
