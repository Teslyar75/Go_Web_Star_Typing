# Star Typing — сервер (Go-ядро)

Программа на Go для [сайта Star Typing](https://github.com/Teslyar75/Wed_Star_Typing_Version): HTTPS, раздача фронта,
лимиты, бэкапы. **Stage 1–9** работают на чистом Go: пилоты, печать, тексты, языки, документы и слайды, Орион и Эфир, каталог книг, импорт, озвучка TTS, аккаунты v1 и кабинет учителя. В режиме `PURE_GO=1` и `startyping desktop` веб-эталон и MyLingoStar обслуживаются без Python. Неизвестный `/api` по-прежнему может уйти в Python (strangler fig) или вернуть 501.

Связанные Go-оболочки: [веб](https://github.com/Teslyar75/Web_Star_Typing_GO_Version),
[десктоп](https://github.com/Teslyar75/Star_Typing_GO_Version),
[MyLingoStar](https://github.com/Teslyar75/GO_New_MyLingoStar-). Они подключают ядро через публичные пакеты
`pkg/startyping`, `pkg/desktop` и `pkg/mylingo`. Дорожная карта — [docs/ROADMAP_GO_FULL.md](docs/ROADMAP_GO_FULL.md).

**Интерфейс внутри.** Сайт Wed_Star_Typing_Version и мобильный модуль New_MyLingoStar лежат в `internal/site/dist` и встраиваются в программу. Там же мобильное радио и проигрыватель «Радиорубки» читалка «Скорочтения» и справочник «Курсов» (`/radio-module/`, `/player-module/`, `/reader-module/`, `/courses-module/`). Обновить: `scripts/update-site.sh <Wed_Star_Typing_Version> <New_MyLingoStar> [My_Lab_Star_GO]`. Озвучка — через `edge-tts` (`EDGE_TTS`, папка `tools`, `.venv` десктопа или `PATH`).

## На своём компьютере (Windows)

1. Положите `startyping.exe` и файлы из `deploy/windows` в одну папку;
   `launch.example.json` переименуйте в `launch.json` и впишите свои приложения.
2. Скопируйте `startyping.env.example` в `startyping.env`, укажите в нём `WEB_DIR` и `STAMINA_DIR`
   (для гибрида с Python) или `PURE_GO=1` для ядра без Python.
3. Соберите сайт: `npm ci` и `npm run build` в папке `frontend` клона веб-версии.
4. Запустите `start.cmd` — сайт откроется по адресу http://127.0.0.1:8090.
   Либо только ядро: `startyping desktop`.

Ярлыки делаются из `launch.ps1`: `-App имя` открывает приложение из `launch.json`, `-Menu` показывает окно
с выбором сервера и кнопками приложений; `-Stop` останавливает новый.

База здесь своя, в папке `data`; строка `DATABASE` в настройках подключает уже существующую. Чтобы начать с копии, остановите сервер и выполните
`startyping restore путь\star_typing_web.db` — исходный файл не меняется.

## В интернете

Нужны сервер с Ubuntu 24.04 (от 4 ядер и 8 ГБ памяти) и домен, направленный на его адрес; порты 80 и 443 открыты.

```bash
curl -fsSLO https://raw.githubusercontent.com/Teslyar75/Go_Web_Star_Typing/main/deploy/linux/install.sh
```

```bash
sudo DOMAIN=star.example.com bash install.sh
```

Повторный запуск обновляет всё до свежей версии и перед перезапуском делает копию базы.
Настройки — `/opt/startyping/startyping.env`, все строки объяснены в `startyping.env.example`.
После правки: `sudo systemctl restart startyping`.

Дальше настройте два места, без которых сервер не считается надёжным:

- `BACKUP_COMMAND` — отправка копий на другой компьютер: копия на том же диске не спасёт, если пропадёт сервер;
- внешнее наблюдение (любая служба проверки сайтов) за `https://ваш-домен/healthz`: `ok` — всё в порядке,
  иначе не отвечает база, процесс или давно не было копии, либо кончается диск. Подробности — в журнале.

## Команды

| Команда | Что делает |
|---|---|
| `startyping` / `serve` | веб-сервер (гибрид Go+Python или `PURE_GO=1`) |
| `startyping desktop` | офлайн: Pure Go + открытие UI |
| `startyping check` | проверить настройки |
| `startyping backup` | копия базы |
| `startyping verify файл.db` | проверить файл базы |
| `startyping restore файл` | восстановить базу из копии |

## Проверка

```bash
go test ./...
```

Нагрузка и «ученик не видит чужого» на живом сервере с **пробной** базой и `NO_LIMITS=1`:

```bash
go run ./cmd/loadtest -users 600
```

```bash
go run ./cmd/isolation
```

Устройство — [ARCHITECTURE.md](ARCHITECTURE.md), решения — [DECISIONS.md](DECISIONS.md),
план переноса — [docs/ROADMAP_GO_FULL.md](docs/ROADMAP_GO_FULL.md).
