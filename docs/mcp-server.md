# Встроенный MCP-сервер Spine

MCP-сервер (Model Context Protocol, stateless streamable HTTP — без in-memory сессий, устойчив к рестартам и нескольким репликам) встроен в процесс `spine-core` и работает на отдельном порту (`MCP_ENABLED=true`, `MCP_PORT`, по умолчанию `5060`).

## Аутентификация

Поддерживаются два способа входа для активных администраторов `spine-core`:
1. **OAuth 2.1 с PKCE (`S256`)** — для клиентов, подключающихся по URL (Claude, Antigravity, Claude Code и др.):
   - `MCP_OAUTH_ENABLED=true`, `MCP_PUBLIC_URL` (публичный URL MCP-порта), `MCP_OAUTH_ADMIN_URL` (URL веб-админки `spine-core`, где открывается `/oauth/authorize`);
   - динамическая регистрация клиента `POST /register` (RFC 7591) со stateless подписанным `client_id` (`spcl_…`), метаданные `/.well-known/oauth-protected-resource` и `/.well-known/oauth-authorization-server`, обмен токенов `POST /token` (`spo_…` / `spr_…`), отзыв `POST /revoke`;
   - список подключённых приложений и кнопка «Отключить» — в админке: **MCP → Подключённые приложения MCP (OAuth)**.
2. **Долгоживущие API-ключи (`spk_…`)**:
   - выпускаются и удаляются администратором в админке: **MCP → API-ключи MCP** (`GET/POST/DELETE /api/api-key`);
   - значение показывается один раз при создании, в БД хранится только `sha256`.

Оба типа учётных данных принимаются **только на MCP-порту** (`:5060`). Основной `/api/*` принимает только JWT-сессию входа в админку. Снятие прав администратора или блокировка пользователя мгновенно отключает все его ключи и OAuth-подключения.

## Инструменты MCP

| Инструмент | Описание |
| --- | --- |
| `list_svcs` | Список зарегистрированных маршрутов в `spine` с фильтрами (`search`, `kind`, `enabled`) и готовыми адресами для `kusec` (`spine_http_url`, `spine_grpc_addr`) |
| `get_svc` | Карточка маршрута по `id` или `alias` |
| `list_k8s_svcs` | Живые Kubernetes `Services` кластера с портами, автоопределёнными `suggested_alias`/`suggested_http_port`/`suggested_grpc_port` и флагом `registered` |
| `create_svc` | Регистрация маршрута и публикация нового `Snapshot` (для `kind="k8s"` при нулевых портах автоматически подставляет порты из k8s `Service`) |
| `create_svc_batch` | Идемпотентная пакетная регистрация нескольких маршрутов за один вызов |
| `update_svc` | Частичное обновление маршрута (по `id` или текущему `alias`) и публикация `Snapshot` |
| `delete_svc` | Удаление маршрута (по `id` или `alias`) и публикация `Snapshot` |
| `get_status` | Активная версия/хэш `Snapshot` и список подключённых подов `spine-router` со статусом синхронизации |
| `get_topology` | Сводка трафика и граф `caller → target` из Prometheus (RPS, ошибки, p50/p95/p99 `upstream_ms` и `overhead_ms`) |
| `get_traffic_series` | Временные ряды RPS и задержек из Prometheus (с фильтрами `caller`, `target`, `window`) |

## Переменные окружения `spine-core`

| Переменная | По умолчанию | Описание |
| --- | --- | --- |
| `MCP_ENABLED` | `false` | Включить MCP HTTP-сервер |
| `MCP_PORT` | `5060` | Порт MCP HTTP-сервера |
| `MCP_OAUTH_ENABLED` | `false` | Включить OAuth 2.1 на MCP-порту (требует `MCP_ENABLED=true`) |
| `MCP_PUBLIC_URL` | — | Внешний URL MCP-сервера (OAuth `issuer` и `resource`, напр. `https://spine-mcp.test.mdev.kz`) |
| `MCP_OAUTH_ADMIN_URL` | — | Внешний URL админки со страницей согласия (напр. `https://spine.test.mdev.kz`) |
| `MCP_OAUTH_REDIRECT_URIS` | Claude, Antigravity, `http://localhost`, `http://127.0.0.1` | Разрешённые `redirect_uri` через запятую (для loopback разрешён любой порт) |
| `MCP_OAUTH_ACCESS_TTL` | `1h` | Срок жизни access-токена `spo_…` |
| `MCP_OAUTH_REFRESH_TTL` | `720h` | Срок жизни refresh-токена `spr_…` |
