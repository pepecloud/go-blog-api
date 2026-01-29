## Go Blog API (net/http only)

Полноценный REST API блога на чистом Go (стандартная библиотека). Включает CRUD постов, пагинацию, фильтр по тегу, rate limit, метрики, middleware, graceful shutdown и health-check. Готов к деплою на Render/Fly.io или любой другой хостинг.

### Запуск
- Требуется Go 1.23+
- `go run main.go` (порт `:8080` по умолчанию, можно переопределить `ADDR=127.0.0.1:8081 go run main.go`)

### Эндпоинты
- `GET /health` — health check
- `GET /api/posts?page=1&limit=10` — список постов (пагинация, сортировка по дате)
- `GET /api/posts/{id}` — пост по ID (uuid из ответа или числовой internal ID)
- `POST /api/posts` — создать пост `{"title":"...", "content":"...", "tags":["go"], "author":"you"}`
- `PUT /api/posts/{id}` — обновить пост (любые поля)
- `DELETE /api/posts/{id}` — удалить пост
- `GET /api/posts/tag/{tag}` — посты по тегу

### Curl примеры
```bash
# Создать пост
curl -X POST http://localhost:8080/api/posts \
  -H "Content-Type: application/json" \
  -d '{"title":"Go REST API", "content":"Hello world!", "tags":["go","api"], "author":"alice"}'

# Получить все посты (пагинация)
curl "http://localhost:8080/api/posts?page=1&limit=5"

# Получить пост по ID
curl "http://localhost:8080/api/posts/1"

# Фильтр по тегу
curl "http://localhost:8080/api/posts/tag/go"

# Обновить пост
curl -X PUT http://localhost:8080/api/posts/1 \
  -H "Content-Type: application/json" \
  -d '{"title":"Updated title","tags":["go","api","v2"]}'

# Удалить пост
curl -X DELETE http://localhost:8080/api/posts/1
```

### Архитектура
- `main.go` — сервер, маршрутизация, graceful shutdown, сборка middleware.
- `handlers/` — обработчики запросов, middleware (CORS, logging, rate limit, recovery, request ID, метрики).
- `store/` — in-memory хранилище с mutex и atomic counter.
- `types/` — модели и envelope-структуры ответов.

### Middleware и особенности
- Logging с захватом статуса и размера ответа.
- Request ID (X-Request-ID).
- CORS (`*`) + preflight.
- Rate limiting 100 req/min по IP (Retry-After).
- Panic recovery (500).
- Метрики в памяти (total + per-path).
- Content-Type JSON `application/json; charset=utf-8`.
- Таймаут каждого хендлера 30s.
- Graceful shutdown на SIGINT/SIGTERM.

### Тесты и качество
- 100% покрытие: `go test ./...`
- Форматирование: `gofmt -w .`
- Линтеры: проект проходит `golangci-lint` (нет внешних зависимостей).

### Деплой
- Render/Fly.io: запускайте процесс `go run main.go` или собирайте бинарь `go build -o app` и запускайте `./app`.
- Конфигурируйте порт через `ADDR`.

### Swagger-like описание
- Все эндпоинты возвращают JSON `Envelope { data, error, meta }`.
- Пагинация: `meta.page`, `meta.limit`, `meta.total`.
- Ошибки: коды 400/404/429/500 с `{"error": "...", "meta": {"total":0}, "data": {"requestId": "<id>"}}`.
- Пост: `{ id, title, content, tags[], createdAt, updatedAt, author }`.

### Скриншоты
- Добавьте ваши снимки тестовых запросов в `docs/screenshot-*.png` (папка не обязательна для работы API).
