# Docker Compose deployment

This deployment layer targets the current `main` architecture. It runs PostgreSQL, Redis, the Go Backend, the Node Agent, an Agent SQLite migration step, and the Vite static Web image.

## First start

Copy `.env.example` to `.env` and replace every `replace-with-*` value with a secret generated outside the repository. Keep `BASHART_GRANT_KEYS` and `BASHART_DESCRIPTOR_KEY` unchanged when restarting the same data volumes.

```powershell
Copy-Item .env.example .env
docker compose config
docker compose build
docker compose up -d
docker compose ps
```

The Backend applies its embedded PostgreSQL migrations during startup. `agent-migrate` applies the Agent schema to the dedicated Agent SQLite volume before the Agent starts.

The Web image keeps the Vite `/assets/` static path. API calls under `/api/identity/`, `/api/assets/`, `/api/billing/`, and `/api/admin/` are rewritten to the current Backend routes. Other `/api/` paths keep their `/api/` prefix.

## Smoke checks

```powershell
Invoke-WebRequest http://localhost:3000/ -UseBasicParsing
docker compose exec backend wget -qO- http://127.0.0.1:8080/healthz
docker compose logs --tail=200 backend agent agent-migrate
```

The Agent private listener binds to the container's first private IPv4 address. The current Agent configuration accepts loopback or private addresses and rejects a wildcard bind address. Compose therefore exports the selected address to the Agent process at startup and keeps the listener internal to the Compose network.

## Data and migration boundaries

- `postgres-data` stores Backend data.
- `redis-data` stores Redis AOF data.
- `backend-data` stores local object data under `/data/objects`.
- `agent-data` stores the Agent SQLite database and Agent work root.
- Backend migration runs in the Backend process.
- Agent migration runs in the one-shot `agent-migrate` service.
- The Web gateway rewrites `/api/identity`, `/api/assets`, `/api/billing`, and selected `/api/admin` calls to the current Backend route layout. Static Vite files continue to use `/assets/`.

The legacy `CANVAS_*` environment variables, legacy `migrate-schema` service, legacy docs service, and legacy `/api/health/ready` endpoint do not apply to this Compose file.

## Production boundary

This file is a source-build Compose baseline. It does not publish images, perform host upgrades, or alter an existing production database. Before a production cutover, use a separate Compose overlay with pinned image digests, PostgreSQL backups, a separate Agent migration role, external object storage, SMTP/OIDC secrets, and an explicit rollback plan.

SSE handlers clear the server-level write deadline before sending the stream and apply a 30-second deadline to each actual frame write. The related Canvas and Agent Gateway regression tests cover a server write timeout shorter than the idle interval.
