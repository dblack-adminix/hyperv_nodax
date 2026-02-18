# NODAX Hyper-V Borg

Полнофункциональная система управления, бэкапирования и мониторинга виртуальных машин Hyper-V.
Работает как десктопное GUI-приложение, консольный сервер или Windows-служба.

---

## Возможности

### Управление ВМ
- Просмотр всех виртуальных машин Hyper-V в реальном времени
- Запуск, остановка, перезагрузка ВМ
- Создание новых ВМ (Deploy) с настройкой CPU, RAM, дисков, сетевых адаптеров
- Переименование ВМ
- Удаление ВМ
- Создание снимков (Snapshots)
- Детальная информация: uptime, поколение, версия, путь, диски, сетевые адаптеры, снимки

### Бэкапы
- Ручной бэкап любой ВМ в указанную директорию
- Автоматический бэкап по расписанию (cron-синтаксис с секундами)
- Поддержка архиваторов: ZIP и 7z
- Настраиваемый уровень сжатия (0-9)
- Ротация бэкапов — автоудаление старых копий (RetentionCount)
- Восстановление ВМ из архива (.zip / .7z)
- Загрузка бэкапов на S3-совместимое хранилище (MinIO, Yandex S3, AWS S3)
- Ротация архивов на S3 (S3RetentionCount)

### Мониторинг и Health Check
- Мониторинг хоста: CPU, RAM, диски, uptime
- Фоновые проверки здоровья каждые 30 секунд:
  - Свободное место на всех дисках
  - Доступность S3 хранилища
  - Статус Windows-службы NODAX
  - Доступность API сервера
  - Работоспособность Hyper-V
- Telegram-алерты при обнаружении проблем и при восстановлении

### Уведомления (Telegram)
- Успешные бэкапы
- Ошибки бэкапов
- Загрузка на S3 / ошибки S3
- Ротация архивов на S3
- Восстановление ВМ
- Действия с ВМ (Start/Stop/Restart)
- Health Check алерты
- Режим "только ошибки" (TelegramOnlyErrors)

### Интеграция с Grafana
- Prometheus-совместимый endpoint `/api/v1/metrics`
- JSON log stream для Grafana Infinity / JSON datasource
- Без авторизации — Grafana скрейпит напрямую

### UI
- Современный дизайн с тёмной темой
- Мгновенная загрузка — данные кэшируются в localStorage
- Фильтрация ВМ по имени и состоянию
- Управление Windows-службой из GUI
- Отображение статуса хоста (CPU/RAM/диски/uptime)
- Health Check виджет на дашборде

---

## Архитектура

### 3 режима работы

| Режим | Запуск | Описание |
|-------|--------|----------|
| **GUI** | `nodax.exe` | Десктопное приложение (Wails) с встроенным API сервером |
| **Server** | `nodax-server.exe` | Консольный сервер без GUI |
| **Windows Service** | `sc start NODAXHyperVBorg` | Фоновая Windows-служба |

### Технологический стек

**Backend:**
- Go 1.24
- Wails v2.11 (десктопный фреймворк)
- BoltDB (bbolt) — встроенная key-value БД (`antigravity.db`)
- robfig/cron/v3 — планировщик задач
- AWS Signature V4 — подпись запросов к S3 (без SDK)

**Frontend:**
- React 18 + TypeScript
- Vite (сборка)
- CSS Variables (тёмная тема)

---

## Структура проекта

```
hyperv_nodax/
├── main.go                    # Точка входа (GUI режим, Wails)
├── app.go                     # Wails-биндинги, логика приложения
├── wails.json                 # Конфигурация Wails
├── go.mod / go.sum            # Go зависимости
│
├── core/
│   ├── service.go             # Hyper-V: Get/Start/Stop/Restart/Deploy/Delete/Rename VM
│   ├── backup.go              # Бэкап: Export-VM + ZIP/7z архивирование, восстановление
│   ├── health.go              # Health Check: диски, S3, служба, API, Hyper-V
│   ├── notify.go              # Telegram уведомления
│   └── s3.go                  # S3 загрузка (path-style, AWS v4 signature)
│
├── storage/
│   └── db.go                  # BoltDB: Settings, OperationLog, Schedule, LogStats
│
├── api/
│   └── server.go              # REST API сервер (порт 9000), Prometheus metrics
│
├── cmd/
│   ├── server/
│   │   └── main.go            # Standalone сервер / Windows Service
│   └── tray/
│       └── main.go            # Tray-приложение
│
├── frontend/
│   ├── src/
│   │   ├── App.tsx            # Главный React компонент
│   │   ├── App.css            # Стили
│   │   └── components/
│   │       ├── Settings.tsx   # Страница настроек
│   │       └── ActivityLog.tsx # Журнал операций
│   └── wailsjs/               # Авто-сгенерированные Wails биндинги
│
├── build/bin/                  # Скомпилированные бинарники
├── install_service.ps1         # Установка Windows-службы
└── uninstall_service.ps1       # Удаление Windows-службы
```

---

## Установка и запуск

### Требования

- **Windows 10/11 / Windows Server 2016+** с включённым Hyper-V
- **Go 1.24+** — https://golang.org/dl/
- **Node.js 18+** — https://nodejs.org/
- **Wails CLI** — `go install github.com/wailsapp/wails/v2/cmd/wails@latest`

### Сборка

```powershell
# Установка зависимостей
go mod download
cd frontend && npm install && cd ..

# Сборка GUI-приложения
wails build -clean

# Сборка серверного бинарника
go build -o build/bin/nodax-server.exe ./cmd/server
```

Результат: `build/bin/nodax.exe` (GUI) и `build/bin/nodax-server.exe` (сервер).

### Запуск

```powershell
# GUI режим (от имени Администратора)
.\build\bin\nodax.exe

# Консольный сервер
.\build\bin\nodax-server.exe

# Установка Windows-службы (от имени Администратора)
powershell -ExecutionPolicy Bypass -File install_service.ps1

# Удаление Windows-службы
powershell -ExecutionPolicy Bypass -File uninstall_service.ps1
```

### Разработка

```powershell
# Hot-reload (от имени Администратора)
wails dev
```

---

## REST API

API сервер запускается на порту, указанном в настройках (по умолчанию `9000`).
Авторизация: заголовок `X-API-Key` (настраивается в Settings).

### Публичные endpoints (без авторизации)

| Метод | Путь | Описание |
|-------|------|----------|
| GET | `/api/v1/status` | Статус сервера (версия, хост, время) |
| GET | `/api/v1/settings` | Текущие настройки |
| GET | `/api/v1/metrics` | Prometheus-метрики для Grafana |
| GET | `/api/v1/logs/stream` | JSON-логи для Grafana |
| GET | `/api/v1/loki/ready` | Loki readiness check |

### Защищённые endpoints (требуют X-API-Key)

#### Виртуальные машины

| Метод | Путь | Описание |
|-------|------|----------|
| GET | `/api/v1/vms` | Список всех ВМ |
| POST | `/api/v1/vm/{name}/action` | Действие с ВМ (`{"action": "start\|stop\|restart"}`) |
| GET | `/api/v1/vm/{name}/detail` | Детальная информация о ВМ |
| POST | `/api/v1/vm/{name}/backup` | Запуск бэкапа (`{"destination": "D:\\Backups"}`) |
| POST | `/api/v1/vm/{name}/rename` | Переименование (`{"newName": "..."}`) |
| POST | `/api/v1/vm/{name}/snapshot` | Создание снимка (`{"snapshotName": "..."}`) |
| POST | `/api/v1/vm/{name}/delete` | Удаление ВМ |
| POST | `/api/v1/vm/deploy` | Создание новой ВМ |
| POST | `/api/v1/vm/restore` | Восстановление ВМ из архива |

#### Хост и мониторинг

| Метод | Путь | Описание |
|-------|------|----------|
| GET | `/api/v1/host/info` | Информация о хосте (CPU, RAM, диски, uptime) |
| GET | `/api/v1/health` | Health Check отчёт |

#### Бэкапы

| Метод | Путь | Описание |
|-------|------|----------|
| GET | `/api/v1/backups/list?dir=...` | Список архивов в директории |
| GET | `/api/v1/backups/logs` | Логи бэкапов (текстовый файл) |

#### Расписания

| Метод | Путь | Описание |
|-------|------|----------|
| GET | `/api/v1/schedules` | Список расписаний |
| POST | `/api/v1/schedules` | Создать расписание |
| PUT | `/api/v1/schedules/{id}` | Обновить расписание |
| DELETE | `/api/v1/schedules/{id}` | Удалить расписание |

#### Настройки и логи

| Метод | Путь | Описание |
|-------|------|----------|
| POST | `/api/v1/settings` | Сохранить настройки |
| GET | `/api/v1/logs` | Последние 100 записей журнала |
| GET | `/api/v1/logs/count` | Количество записей в журнале |
| POST | `/api/v1/logs/purge` | Очистить журнал |

---

## Интеграция с Grafana

### Prometheus метрики

**Endpoint:** `GET http://<host>:9000/api/v1/metrics`

Настройка Prometheus datasource в Grafana:
```yaml
scrape_configs:
  - job_name: 'nodax'
    scrape_interval: 15s
    metrics_path: '/api/v1/metrics'
    static_configs:
      - targets: ['<server-ip>:9000']
```

#### Доступные метрики

**Хост:**
| Метрика | Описание |
|---------|----------|
| `nodax_host_cpu_usage_percent` | Загрузка CPU хоста (%) |
| `nodax_host_ram_total_bytes` | Общий объём RAM (байт) |
| `nodax_host_ram_used_bytes` | Занятая RAM (байт) |
| `nodax_host_ram_usage_percent` | Загрузка RAM (%) |
| `nodax_host_uptime_seconds` | Uptime хоста (секунды) |
| `nodax_vm_count` | Общее количество ВМ |
| `nodax_vm_running` | Количество запущенных ВМ |

**Диски:**
| Метрика | Labels | Описание |
|---------|--------|----------|
| `nodax_disk_total_gb` | `drive` | Размер диска (GB) |
| `nodax_disk_free_gb` | `drive` | Свободное место (GB) |
| `nodax_disk_usage_percent` | `drive` | Занято (%) |

**Виртуальные машины:**
| Метрика | Labels | Описание |
|---------|--------|----------|
| `nodax_vm_cpu_usage` | `vm` | CPU использование ВМ (%) |
| `nodax_vm_memory_bytes` | `vm` | Выделенная память ВМ (байт) |
| `nodax_vm_state` | `vm` | Состояние (1=running, 0=stopped) |

**Health Check:**
| Метрика | Labels | Описание |
|---------|--------|----------|
| `nodax_health_overall` | — | Общий статус (0=ok, 1=warning, 2=error) |
| `nodax_health_check` | `name` | Статус компонента (0/1/2) |

**Логи и статистика:**
| Метрика | Labels | Описание |
|---------|--------|----------|
| `nodax_logs_total` | — | Общее кол-во записей в журнале |
| `nodax_logs_by_type` | `type` | Кол-во записей по типу (Backup, Start, Stop...) |
| `nodax_logs_by_status` | `status` | Кол-во записей по статусу (Success, Failed) |
| `nodax_errors_last_1h` | — | Ошибки за последний час |
| `nodax_backups_last_24h` | — | Бэкапы за последние 24 часа |

**Расписания:**
| Метрика | Описание |
|---------|----------|
| `nodax_schedules_total` | Общее количество расписаний |
| `nodax_schedules_active` | Активных расписаний |

### JSON логи для Grafana

**Endpoint:** `GET http://<host>:9000/api/v1/logs/stream`

Используйте плагин **Grafana Infinity** или **JSON API datasource**.

**Параметры запроса:**
| Параметр | По умолчанию | Описание |
|----------|-------------|----------|
| `limit` | 200 | Макс. количество записей |
| `since` | 24h | Период (`1h`, `12h`, `24h`, `168h`) |
| `type` | — | Фильтр по типу (`Backup`, `Start`, `Stop`, `SCHEDULER`...) |
| `status` | — | Фильтр по статусу (`Success`, `Failed`) |

**Пример:** `http://server:9000/api/v1/logs/stream?since=1h&status=Failed`

**Формат ответа:**
```json
[
  {
    "timestamp": "2026-02-10T08:30:00+03:00",
    "level": "error",
    "type": "Backup",
    "vm": "DC-01",
    "message": "Export-VM failed: disk not found",
    "status": "Failed"
  }
]
```

---

## Настройки (Settings)

| Параметр | Тип | Описание |
|----------|-----|----------|
| `Mode` | string | Режим: `standalone` / `remote` |
| `ApiKey` | string | Ключ авторизации API (авто-генерация при пустом) |
| `ServerPort` | string | Порт API сервера (по умолчанию `9000`) |
| `Theme` | string | Тема: `dark` / `light` |
| `RetentionCount` | int | Кол-во бэкапов на ВМ (ротация) |
| `Archiver` | string | Архиватор: `zip` / `7z` |
| `CompressionLevel` | int | Уровень сжатия (0=без, 5=норма, 9=ультра) |
| `BackupPath` | string | Директория бэкапов по умолчанию |
| `TelegramEnabled` | bool | Включить Telegram уведомления |
| `TelegramBotToken` | string | Токен Telegram бота |
| `TelegramChatID` | string | ID чата/канала |
| `TelegramOnlyErrors` | bool | Уведомлять только об ошибках |
| `S3Enabled` | bool | Включить загрузку на S3 |
| `S3Endpoint` | string | URL S3 API (например `https://s3api.server.com`) |
| `S3Region` | string | Регион (например `us-east-1`) |
| `S3Bucket` | string | Имя бакета |
| `S3AccessKey` | string | Access Key |
| `S3SecretKey` | string | Secret Key |
| `S3Prefix` | string | Префикс пути в бакете |
| `S3RetentionCount` | int | Кол-во архивов на S3 (ротация, 0=без ограничений) |

---

## База данных

Используется **BoltDB** (embedded key-value) — файл `antigravity.db` рядом с исполняемым файлом.

**Buckets:**
- `Config` — настройки приложения
- `Logs` — журнал операций (авто-обрезка по `LogRetentionCount`)
- `Schedules` — расписания бэкапов

---

## Решение проблем

### Ошибки "Доступ запрещён"
- Запускайте от имени Администратора
- Проверьте что Hyper-V включён: `Get-WindowsOptionalFeature -Online -FeatureName Microsoft-Hyper-V`

### Не отображаются ВМ
- Выполните `Get-VM` в PowerShell (Администратор) для проверки
- Убедитесь что служба `vmms` запущена

### БД занята (lock)
- БД (`antigravity.db`) открывается эксклюзивно
- Если служба запущена, GUI переключается в режим клиента (работает через API)
- Остановите службу перед запуском GUI в standalone режиме

### Ошибки сборки
```powershell
go mod tidy
cd frontend && rm -rf node_modules && npm install && cd ..
wails build -clean
```

### S3 ошибки
- Убедитесь что указан S3 API endpoint (не веб-консоль MinIO)
- Для MinIO обычно порт 9000 (не путать с портом NODAX API)
- Проверьте Access/Secret ключи

---

## Лицензия

MIT License
