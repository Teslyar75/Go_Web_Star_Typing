# Дорожная карта: Star Typing на чистом Go

Цель — одна Go-кодовая база ядра и три продуктовых оболочки, которые стыкуются с тем же API и той же SQLite-базой `star_typing.db`.

## Карта репозиториев

| Репозиторий | Роль |
|---|---|
| **[Go_Web_Star_Typing](https://github.com/Teslyar75/Go_Web_Star_Typing)** (этот) | **Ядро и edge-сервер**: HTTPS, лимиты, бэкапы, strangler-fig прокси, Stage N API на Go, общая схема БД. Отсюда же пока собираются веб- и десктоп-команды `startyping serve` / `startyping desktop`. |
| **[Web_Star_Typing_GO_Version](https://github.com/Teslyar75/Web_Star_Typing_GO_Version)** | Продуктовая **веб**-оболочка на Go (фронт + деплой). Будет тянуть ядро модулем/`replace` или копией пакетов `internal/store`, `internal/api`, `internal/authjwt`. |
| **[Star_Typing_GO_Version](https://github.com/Teslyar75/Star_Typing_GO_Version)** | Продуктовая **десктоп**-оболочка (нативное окно + офлайн). Тот же бэкенд ядра, UI в окне приложения. |
| **[GO_New_MyLingoStar-](https://github.com/Teslyar75/GO_New_MyLingoStar-)** | Go-версия мобильного модуля **MyLingoStar** (эталон UI/логики: [New_MyLingoStar](https://github.com/Teslyar75/New_MyLingoStar)). В вебе/десктопе модуль живёт в отсеке «Иностранные языки»; отдельно — как приложение. |
| [Wed_Star_Typing_Version](https://github.com/Teslyar75/Wed_Star_Typing_Version) | Текущий Python/React эталон контрактов API. |
| [My_Stamina](https://github.com/Teslyar75/My_Stamina) | Десктопный Python-эталон (PIN, словари, языки). |

Пока три Go-продукта пустые — **источник правды по ядру Stage 1 — этот репозиторий**. Позже пакеты ядра выносятся без ломки контрактов.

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

PDF/upload/bilingual/glue-fix пока **не** в Go — при включённом Python уходят туда; в `PURE_GO=1` отвечают 501.

## Как запускать

### Веб (с Python, как раньше + ядро Go)

```bash
# startyping.env: WEB_DIR, STAMINA_DIR, DATABASE=…/star_typing.db
go run ./cmd/startyping serve
```

Перенесённые адреса обслуживает Go; остальные — процессы Python.

### Веб / локально без Python (только Stage 1)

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
3. **Ядро в `internal/`** — `store` / `authjwt` / `textproc` / `api` без привязки к HTTP-edge. Веб-edge (`gate`, `workers`, `backup`) остаётся здесь; десктоп и MyLingo могут импортировать только ядро.
4. **MyLingoStar** — тот же `/api` и JWT (`st_token` / Bearer). В полном сервере подключается через `APPS=localhost:5173=apps/mylingo`; cookie на портах приложений отбрасываются (см. ARCHITECTURE.md). Go-модуль позже переедет в `GO_New_MyLingoStar-`, а в отсеке «Иностранные языки» останется встраивание той же сборки.
5. **Strangler fig** — новый отсек сначала живёт в Python, потом адрес попадает в `api.Handles` и перестаёт проксироваться.

## Пошаговый перенос оставшихся отсеков

| Stage | Отсек | Основные префиксы | Заметки |
|---|---|---|---|
| **1** ✅ | Пилоты, печать, тексты/полка | `/api/pilots`, `/api/sessions`, `/api/texts`, `/api/library` | этот PR |
| **2** | Журнал, миссии, прогресс тренажёров | `/api/journal`, `/api/missions`, `/api/lounge` (progress) | общая статистика пилота |
| **3** | Языки EN/DE/FR/ES/IT + путь | `/api/languages/*`, `/api/path`, drills | стык с My_Stamina dictionaries; точка входа **MyLingoStar** |
| **4** | Скорочтение / читалка | `/api/speedread`, `/api/reader` | |
| **5** | Радио | `/api/radio` | долгие внешние запросы уже помечены в gate |
| **6** | Отдых / IT / Терраформер | `/api/lounge`, `/api/lab`, `/api/terraformer` | |
| **7** | Документы и слайды | `/api/docs`, `/api/slides` | квота уже считает эти таблицы |
| **8** | Орион / Эфир (comm) | `/api/orion`, `/api/comm` | |
| **9** | Каталог, импорт, TTS, аккаунты v1 | `/api/catalog`, `/api/import`, `/api/tts`, `/api/v1` | |
| **10** | Вынос оболочек | репозитории Web / Desktop / MyLingo | ядро → общий Go-модуль или git subtree |

## Мобильный модуль MyLingoStar

- Эталон: `New_MyLingoStar` (Expo/React Native web export).
- Go-цель: `GO_New_MyLingoStar-`.
- В полном Star Typing модуль вшит в отсек «Иностранные языки» и ходит на тот же `/api` (пилоты, языки, журнал).
- После Stage 3 языковое API на Go позволит модулю работать без Python; до этого — прокси или 501 в Pure Go.

Пакет-заготовка под будущий вынос: `internal/mylingo` (контракты и точки расширения без дублирования пилотов/JWT).

## Режим Pure Go vs гибрид

| | `PURE_GO=0` (по умолчанию) | `PURE_GO=1` / `startyping desktop` |
|---|---|---|
| Stage 1 API | Go | Go |
| Остальной `/api` | Python workers | HTTP 501 `not_migrated` |
| Статика | `WEB_DIR/frontend/dist` | dist или встроенная заглушка |
| БД | та же `star_typing.db` | та же |
