# Дорожная карта: Star Typing на чистом Go

Цель — одна Go-кодовая база ядра и три продуктовых оболочки, которые стыкуются с тем же API и той же SQLite-базой `star_typing.db`.

## Карта репозиториев

| Репозиторий | Роль |
|---|---|
| **[Go_Web_Star_Typing](https://github.com/Teslyar75/Go_Web_Star_Typing)** (этот) | **Ядро и edge-сервер**: HTTPS, лимиты, бэкапы, strangler-fig прокси, Stage N API на Go, общая схема БД. Отсюда же пока собираются веб- и десктоп-команды `startyping serve` / `startyping desktop`. |
| **[Web_Star_Typing_GO_Version](https://github.com/Teslyar75/Web_Star_Typing_GO_Version)** | Продуктовая **веб**-оболочка на Go (фронт + деплой). Получит ядро на Stage 10, когда пакеты `internal/store`, `internal/api`, `internal/authjwt` будут вынесены в общий модуль. |
| **[Star_Typing_GO_Version](https://github.com/Teslyar75/Star_Typing_GO_Version)** | Продуктовая **десктоп**-оболочка (нативное окно + офлайн). Тот же бэкенд ядра, UI в окне приложения. |
| **[GO_New_MyLingoStar-](https://github.com/Teslyar75/GO_New_MyLingoStar-)** | Go-версия мобильного модуля **MyLingoStar** (эталон UI/логики: [New_MyLingoStar](https://github.com/Teslyar75/New_MyLingoStar)). В вебе/десктопе модуль живёт в отсеке «Иностранные языки»; отдельно — как приложение. |
| [Wed_Star_Typing_Version](https://github.com/Teslyar75/Wed_Star_Typing_Version) | Текущий Python/React эталон контрактов API. |
| [My_Stamina](https://github.com/Teslyar75/My_Stamina) | Десктопный Python-эталон (PIN, словари, языки). |

Пока три Go-продукта пустые — **источник правды по ядру Stage 1–9 — этот репозиторий**. Позже пакеты ядра выносятся без ломки контрактов.

```
                    ┌─────────────────────────────┐
                    │  internal/store + api + …   │  ← общее ядро
                    │  star_typing.db (SQLite)    │
                    └─────────────┬───────────────┘
           ┌──────────────────────┼──────────────────────┐
           ▼                      ▼                      ▼
   Web_Star_Typing_GO     Star_Typing_GO_Version   GO_New_MyLingoStar-
   (браузер / HTTPS)      (окно + localhost)       (модуль / app)
           │                      │                      │
           └────────── APPS=… /api тот же ───────────────┘
```

## Что уже на чистом Go (Stage 1)

| Область | Эндпоинты | Пакеты |
|---|---|---|
| Пилоты и вход | `/api/pilots/*`, `POST /api/integration/desktop-ticket` | `internal/api`, `internal/authjwt`, `internal/store` |
| Сессии печати и сводка | `/api/sessions`, `/summary`, `/reset` | `internal/api`, `internal/store` |
| Тексты (ядро) | `POST/GET /api/texts`, content/prepared/segments, `prepare-text` | `internal/api`, `internal/store`, `internal/textproc` |
| Библиотека / полка | `/api/library/*` | `internal/api`, `internal/store` |
| Изоляция владельца | колонка `texts.owner_id` + `pilot_texts` | безопасная миграция в `store.Migrate` |
| Strangler fig | перенесённое → Go; иначе → Python; без Python → **501** с `not_migrated` | `internal/gate` |
| Десктоп-режим | `startyping desktop` (Pure Go + UI) | `cmd/startyping`, `internal/desktop` |

## Stage 2 — журнал, миссии, портал и прогресс ✅

| Область | Маршруты |
|---|---|
| Журнал занятий | `POST /api/journal`, `GET /api/journal/days` |
| Миссии | `GET /api/missions`, `POST /api/missions/{mission_id}/claim`, `GET /api/missions/drills`, `POST /api/missions/drills/{mission_id}/start`, `…/complete`, `GET /api/missions/key-errors`, `POST /api/missions/repair/start` |
| Портал | `GET /api/portal/stats`, `POST /api/portal/started`, `POST /api/portal/results`, `PUT /api/portal/mt-user`, `POST /api/portal/mt-sync` |
| Прогресс тренажёров | `GET /api/lounge/trainers/{trainer}/progress`, `…/lessons`, `…/lessons/{lesson_id}`, `POST …/lessons/{lesson_id}/done`, `GET …/references`, `GET/POST /api/lounge/scores` |
| Достижения | `GET/POST /api/achievements`, `POST /api/achievements/check`, `PUT /api/achievements/rating`, `GET /api/achievements/data` |
| Импорт текстов | `POST /api/texts/upload`, `/extract`, `/bilingual`, `/glue-fix`, `/pdf/preview`, `/pdf/import` |

`POST /api/sessions` сохраняет статистику клавиш, пишет занятие в журнал и отмечает выполненные миссии.
Подготовка текста исправляет склеенные слова по встроенным словарям, а `prepare-text` сообщает о таких исправлениях.
Книги читаются из txt, html, epub, fb2 и PDF. PDF разбирается собственным кодом на Go; на сложной вёрстке пробелы и колонтитулы могут отличаться от pypdf.

## Stage 3 — иностранные языки и MyLingoStar ✅

| Область | Маршруты |
|---|---|
| Каталог и интерфейс | `GET /api/languages`, `/api/ui-languages`, `/api/i18n/{code}` |
| Языки EN/DE/FR/ES/IT | все `/api/languages/{code}/*`: профиль, наборы, CEFR, поиск, отметки, практика, слово дня, повторение (SRS), склад, грамматика, прогресс, настройки, чтение, книга, списки |
| Английский курс | все `/api/english/*`: словарь и наборы, карточки и SRS, склад, списки, журнал, настройки, книга, словообразование, грамматика, CEFR, глаголы и спряжение, фразовые глаголы, задания практики |
| Путь обучения | `GET /api/languages/{code}/path`, `GET …/path/{level}/{n}`, `GET …/card`, `POST …/result` |
| Тренажёры языка | `GET /api/languages/{code}/drills`, `GET …/drills/{name}`, `POST …/drills/{name}/answer` |
| Обмен с модулем и десктопом | `GET/POST /api/integration/path`, `GET/POST /api/integration/sync` |
| Карточки для печати | `GET /api/typing-cards/{code}` |
| Перевод и партнёры | `POST /api/localize`, `GET/POST /api/courses/partners`, `DELETE /api/courses/partners/{partner_id}` |
| Цитата дня | `GET /api/quotes/daily`, `GET /api/quotes/translate` |

Отдельного адреса `/api/path` в эталоне нет: путь обучения живёт в `/api/languages/{code}/path`, а его прогресс синхронизируется через `/api/integration/path`.
Полный список перенесённых маршрутов Stage 2–3 проверяет тест `internal/api/coverage_test.go`.

Словари, грамматика и курсы встроены в бинарник (`internal/content/data`, около 17 МБ), поэтому языковой отсек работает без My_Stamina и без сети.
Переводы в ответах `/api/english`, `/api/languages/{code}` и `/api/typing-cards/{code}` подстраиваются под язык интерфейса (`X-UI-Lang` или cookie `st_ui_lang`). `TRANSLATE_OFFLINE=1` отключает сетевой перевод.

Ограничения Stage 3:

- `POST /api/english/asr` оценивает варианты распознавания, присланные клиентом в поле `alternatives`. Серверного распознавания звука нет, поэтому `GET /api/english/asr/status` отвечает `ok: false`.
- Ошибки валидации 422 возвращают строку в поле `detail`.

## Stage 4 — скорочтение и читалка ✅

| Область | Маршруты |
|---|---|
| Результаты скорочтения | `POST/GET /api/speedread/results` |
| Перевод слов / кадров | `GET /api/reader/word-tr`, `POST /api/reader/word-tr-batch` |
| Двуязычный просмотр | `GET /api/reader/{text_id}/bilingual` |
| Фоновый перевод сегментов | `POST /api/reader/translate`, `GET /api/reader/translate/status` |

Результаты скорочтения пишутся в `speed_results` с изоляцией по `pilot_id` и дают XP (+3 для `rsvp`, +2 иначе). Читалка использует `translations` и ACL текстов (`CanRead` / `CanWrite`); позиция чтения уже в `/api/library/{text_id}/position` (Stage 1).

## Stage 5 — радиорубка ✅

| Область | Маршруты |
|---|---|
| Now playing (ICY) | `GET /api/radio/nowplaying` |
| Каталог станций | `GET /api/radio/stations/top`, `/stations/search` |
| Метаданные | `GET /api/radio/meta/countries`, `/languages`, `/tags` |
| Избранное пилота | `GET/PUT /api/radio/favs` |

Избранное хранится в `pilot_radio_favs` (до 40 станций, полная замена списка). Внешние запросы к Radio Browser и ICY идут с таймаутами; ICY защищён от SSRF (`host_is_public`). Префикс `/api/radio` помечен как long в `gate`.

## Stage 6 — отдых, IT-тренажёры, лаборатория, терраформер ✅

| Область | Маршруты |
|---|---|
| Терминал Linux/Docker/PowerShell | `GET/POST /api/lounge/terminal/{kind}/state\|reference\|exec\|reset` |
| Лаборатория | `GET /api/lab/visual`, `/fragment`, `/neighborhood`, `/meta`; snapshot + NDJSON stream |
| Терраформер | `GET /api/terraformer`, `PUT /blueprint`, `PUT /choice` |

Симуляторы терминала живут в `internal/term` (без CGO). Прогресс — `terminal_progress` с `owner_key` (`pilot:{id}` / `guest`). Лаборатория строит граф из уже перенесённых таблиц пилота. Терраформер хранит чертёж и выбор робота в `terraformer_state` / `terraformer_archive`.

Полный список маршрутов Stage 4–6 проверяет тест `TestStage46Coverage`.

## Stage 7 — документы и слайды ✅

| Область | Маршруты |
|---|---|
| Документы пилота | `GET/POST /api/docs`, шаблоны, импорт, CRUD, корзина, версии, экспорт txt/md/html/docx/stdoc |
| Свои фото | `GET/POST /api/slides`, порядок, правка, удаление, JPEG `image`/`thumb` |
| Слайдшоу | `GET /api/slideshow/providers`, `/images`, `POST /unsplash/track` |
| Цитата дня | `GET /api/quotes/daily`, `GET /api/quotes/translate` (уже были на Stage 3) |

Документы и слайды изолированы по `pilot_id`. Экспорт и импорт документов сделаны на чистом Go без CGO. Квота уже считает `pilot_docs`, `pilot_doc_versions` и `pilot_slides`.

## Stage 8 — Орион и Эфир ✅

| Область | Маршруты |
|---|---|
| Эфир экипажа | `GET/POST /api/comm`, `GET /unread`, `POST /read` |
| Борткомпьютер Орион | все `/api/orion/*`: конфиг, режим, чат, история, задачи, предложения, агенты, админка, health |

Эфир — общая лента инстанса; гости получают 401. История Ориона изолирована по `pilot_id`. Ключи BYO приходят в заголовках и на сервере не хранятся. OpenCode ходит на `ORION_OPENCODE_URL` с таймаутом. Серверного Vosk нет, поэтому `/api/orion/asr` отвечает 503, а статус — `ok: false`.

## Stage 9 — каталог, импорт, TTS, аккаунты, учитель ✅

| Область | Маршруты |
|---|---|
| Каталог книг | `/api/catalog/gutenberg/*`, `/api/catalog/bilinguis/*` |
| Импорт пилота | `/api/import/preview\|commit\|from-desktop\|push\|export` |
| Озвучка | `GET /api/tts/voices`, `GET /api/tts` с дисковым кэшем mp3 |
| Обновления и гид | `/api/updates/*`, `/api/guide/*`, `/api/meta` |
| Аккаунты v1 | `/api/v1/auth/*`, `/api/v1/me/summary`, `/api/v1/leaderboard`, `/api/v1/github*` |
| Кабинет учителя | все `/api/teacher/*`, группы, коды, домашние задания, отчёты, дайджест |
| Перенос и портал | `/api/migrate/*`, `GET /api/portal`, `/creds`, `/sync`, `/result` |

`GET /api/tts` синтезирует речь клиентом Edge TTS на чистом Go и кладёт mp3 в `TTS_CACHE_DIR` или `data/tts`. Если сети нет, сервер отвечает 503, и клиент переходит на Web Speech. Каталог проверяет URL на SSRF. После Stage 9 `api.Handles` закрывает все маршруты эталона `Wed_Star_Typing_Version` и маршруты MyLingoStar, включая TTS, каталог и кабинет учителя. Проверки: `TestStage79Coverage`, `TestWedAPICoverage`, `TestMyLingoRoutes`.

Ограничения Stage 7–9:

- Распознавание речи Ориона, как и английский ASR, не поднимает Vosk/CGO.
- Применение обновлений зависит от локального моста `WEB_UPDATE_URL`; без него статус честно сообщает `bridge_down`.
- Импорт `.stpilot` переносит профиль, XP, PIN и тексты полки; полный разбор всех JSON-прогрессов десктопа можно наращивать без смены контракта.

## Как запускать

### Веб (с Python, как раньше + ядро Go)

```bash
# startyping.env: WEB_DIR, STAMINA_DIR, DATABASE=…/star_typing.db
go run ./cmd/startyping serve
```

Перенесённые адреса обслуживает Go; остальные — процессы Python.

### Веб / локально без Python (Stage 1–9)

```bash
PURE_GO=1 go run ./cmd/startyping serve
# или WORKERS=0 и PURE_GO=1 в startyping.env
```

Нужен `frontend/dist` (иначе — встроенная заглушка Stage 1).

### Десктоп (офлайн)

```bash
go run ./cmd/startyping desktop
```

Поднимает локальный сервер на `LISTEN` (по умолчанию `127.0.0.1:8090`), открывает системный браузер. Нативное окно (WebView/Wails) — отдельный шаг в `Star_Typing_GO_Version`, без CGO в CI ядра.

Опционально: `DESKTOP_DATA_DIR` — каталог профилей My_Stamina для `login-desktop` / `desktop-ticket`.

### Проверки

```bash
go test ./...
CGO_ENABLED=0 go build -trimpath -o dist/ ./cmd/...
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -o dist/startyping.exe ./cmd/startyping
```

## Принципы стыковки продуктов

1. **Один контракт API** — JSON как у Wed_Star_Typing_Version; клиенты (React, tkinter→webview, MyLingoStar) не ветвятся «под Go».
2. **Одна схема SQLite** — только аддитивные миграции (`ALTER … ADD`, `CREATE IF NOT EXISTS`). Поле `texts.owner_id` не ломает старые базы.
3. **Ядро в `internal/`** — `store` / `authjwt` / `textproc` / `content` / `mylingo` / `api` без привязки к HTTP-edge. Веб-edge (`gate`, `workers`, `backup`) остаётся здесь. Пакеты `internal/` нельзя импортировать из других модулей, поэтому Stage 10a открывает то же ядро через публичные фасады `pkg/startyping`, `pkg/desktop` и `pkg/mylingo`.
4. **MyLingoStar** — тот же `/api` и JWT (`st_token` / Bearer). В полном сервере подключается через `APPS=localhost:5173=apps/mylingo`; cookie на портах приложений отбрасываются (см. ARCHITECTURE.md). Go-модуль позже переедет в `GO_New_MyLingoStar-`, а в отсеке «Иностранные языки» останется встраивание той же сборки.
5. **Strangler fig** — новый отсек сначала живёт в Python, потом адрес попадает в `api.Handles` и перестаёт проксироваться. Маршруты Stage 2+ регистрируются вызовом `on(method, pattern, handler)` в `internal/api` и автоматически учитываются в `api.Handles`.

## Пошаговый перенос оставшихся отсеков

| Stage | Отсек | Основные префиксы | Заметки |
|---|---|---|---|
| **1** ✅ | Пилоты, печать, тексты/полка | `/api/pilots`, `/api/sessions`, `/api/texts`, `/api/library` | выполнено |
| **2** ✅ | Журнал, миссии, портал, прогресс тренажёров | `/api/journal`, `/api/missions`, `/api/portal`, `/api/lounge/trainers`, `/api/lounge/scores`, `/api/achievements`, импорт `/api/texts` | выполнено |
| **3** ✅ | Языки EN/DE/FR/ES/IT + путь | `/api/languages/*`, `/api/english/*`, `/api/languages/{code}/path`, `/api/integration/*`, `/mobile-module/` | выполнено; точка входа **MyLingoStar** |
| **4** ✅ | Скорочтение / читалка | `/api/speedread`, `/api/reader` | выполнено |
| **5** ✅ | Радио | `/api/radio` | выполнено; long в gate |
| **6** ✅ | Отдых / IT / Терраформер | `/api/lounge/terminal`, `/api/lab`, `/api/terraformer` | выполнено |
| **7** ✅ | Документы и слайды | `/api/docs`, `/api/slides`, `/api/slideshow`, `/api/quotes` | выполнено; изоляция по пилоту |
| **8** ✅ | Орион / Эфир (comm) | `/api/orion`, `/api/comm` | выполнено; long в gate |
| **9** ✅ | Каталог, импорт, TTS, аккаунты v1, учитель | `/api/catalog`, `/api/import`, `/api/tts`, `/api/v1`, `/api/teacher` | выполнено; дыр в эталоне нет |
| **10a** ✅ | Публичные пакеты `pkg/` | `pkg/startyping`, `pkg/desktop`, `pkg/mylingo` | оболочки импортируют ядро как обычный Go-модуль |
| **10** | Вынос оболочек | репозитории Web / Desktop / MyLingo | продукты подключают `pkg/` этого модуля |

## Stage 10a — публичные пакеты `pkg/` ✅

Три продуктовых репозитория подключают этот модуль и импортируют фасады, без копирования `internal/` и без обхода правила `internal/`:

```
go get github.com/Teslyar75/Go_Web_Star_Typing@latest
```

| Пакет | Для кого | Точка входа |
|---|---|---|
| `github.com/Teslyar75/Go_Web_Star_Typing/pkg/startyping` | `Web_Star_Typing_GO_Version` | `Open`, `Handler`, `Close`, `ServeWeb` |
| `github.com/Teslyar75/Go_Web_Star_Typing/pkg/desktop` | `Star_Typing_GO_Version` | `Start` (`127.0.0.1:0`), `URL`, `Shutdown`, `Run` |
| `github.com/Teslyar75/Go_Web_Star_Typing/pkg/mylingo` | `GO_New_MyLingoStar-` | `Routes`, `ProtocolVersion`, `NewHandler`, `Serve` |

`Options` берёт те же переменные окружения, что и `internal/config`: `DATABASE`, `DATA_DIR`, `WEB_DIR`, `MOBILE_MODULE_DIR`, `DESKTOP_DATA_DIR`, `TTS_CACHE_DIR`, `LISTEN`, `SECRET_KEY`. Фасады всегда работают в режиме чистого Go, открывают `star_typing.db`, применяют аддитивные миграции и раздают `/api`, статику и `/mobile-module/`. Команда `startyping serve` / `desktop` не меняется: HTTPS, Python workers, бэкапы и прокси остаются в `cmd/startyping`.

Веб-оболочка:

```go
err := startyping.ServeWeb(ctx, startyping.Options{
    Database: "data/star_typing.db",
    DistDir:  "frontend/dist",
    Listen:   "127.0.0.1:8090",
})
```

Десктоп (нативное окно WebView2 / Wails само ходит на `URL()`):

```go
srv, err := desktop.Start(ctx, desktop.Options{
    DataDir: dataDir,
    Listen:  "127.0.0.1:0",
})
url := srv.URL()
defer srv.Shutdown(ctx)
```

MyLingoStar:

```go
h, closeFn, err := mylingo.NewHandler(mylingo.Options{
    Database:  "data/star_typing.db",
    MobileDir: "mobile-module",
})
defer closeFn()
```

Проверки фасадов: `pkg/startyping`, `pkg/desktop`, `pkg/mylingo` (`go test ./pkg/...`).

## Мобильный модуль MyLingoStar

- Эталон: `New_MyLingoStar` (Expo/React Native web export).
- Go-цель: `GO_New_MyLingoStar-`.
- В полном Star Typing модуль открывается в отсеке «Иностранные языки» по адресу `/mobile-module/` и ходит на тот же `/api` с токеном Bearer.
- Сборка модуля берётся из `MOBILE_MODULE_DIR`, иначе из `WEB_DIR/frontend/dist/mobile-module` или `WEB_DIR/frontend/public/mobile-module`.

Пакет `internal/mylingo` содержит:

- раздачу сборки модуля и разбор сообщений протокола v1 между модулем и программой;
- список учебных маршрутов клиента `mylingo.Routes`; тест проверяет, что все они обслуживаются Go;
- логику «Пути» обучения и языковых тренажёров (диктант, род, звуки, значения, повторение вслух).

Учебная часть модуля, озвучка `/api/tts`, каталог `/api/catalog/gutenberg` и кабинет учителя `/api/teacher` работают на чистом Go.

## Режим Pure Go vs гибрид

| | `PURE_GO=0` (по умолчанию) | `PURE_GO=1` / `startyping desktop` |
|---|---|---|
| Stage 1–9 API | Go | Go |
| Неизвестный `/api` | Python workers | HTTP 501 `not_migrated` |
| Статика | `WEB_DIR/frontend/dist` | dist или встроенная заглушка |
| БД | та же `star_typing.db` | та же |
