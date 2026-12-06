# KipuGrid

Workspace operativo multi-tenant guiado por catálogo con aislamiento **PostgreSQL RLS**, backend en **Go** y frontend en **Nuxt 4 (Vue 3)**.

> Si eres un agente de IA, lee primero [AGENTS.md](./AGENTS.md) y [docs/ARCHITECTURE.md](./docs/ARCHITECTURE.md).

## Inicio Rápido
```bash
docker compose up -d
cd api && go run ./cmd/server
cd web && pnpm install && pnpm dev
```
