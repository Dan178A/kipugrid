<p align="center">
  <img src="./assets/banner.svg" alt="KipuGrid Banner" width="100%" />
</p>

<p align="center">
  <img src="https://img.shields.io/badge/Go-1.23+-E5C158?style=flat-square&logo=go&logoColor=0A0907" alt="Go" />
  <img src="https://img.shields.io/badge/PostgreSQL-17_RLS-161410?style=flat-square&logo=postgresql&logoColor=E5C158" alt="PostgreSQL" />
  <img src="https://img.shields.io/badge/Nuxt-4_Vue_3-161410?style=flat-square&logo=nuxtdotjs&logoColor=E5C158" alt="Nuxt 4" />
</p>

---

### El problema
Equipos operativos en clínicas, talleres, constructoras y distribuidoras gestionan su día a día en hojas de cálculo compartidas donde cualquiera puede borrar filas, no existe aislamiento real entre clientes o sucursales y programar una pantalla CRUD por cada módulo nuevo frena el producto.

### Qué resuelve KipuGrid
**KipuGrid** reemplaza los CRUDs repetitivos con **una única interfaz genérica guiada por catálogo** en PostgreSQL. Crear una tabla, cambiar columnas o habilitar una vista nueva equivale a registrar metadatos, mientras que el motor de base de datos garantiza el aislamiento multi-cliente mediante **`FORCE ROW LEVEL SECURITY`**.

---

## Arquitectura

```mermaid
flowchart LR
  U[Nuxt 4 + Vue 3] -->|HTTPS + Cookie HttpOnly| API[Go API - chi]
  API --> AUTH[Auth Argon2id]
  AUTH --> CAT[Motor de Catálogo]
  AUTH --> QRY[Query Compiler Whitelist]
  CAT --> TX[WithTenantTx: SET LOCAL app.current_user_id]
  QRY --> TX
  TX --> PG[(PostgreSQL 17 - FORCE RLS)]
```

### Capacidades clave
- **Aislamiento en motor de BD:** Cada transacción ejecuta `SET LOCAL app.current_user_id` bajo un rol sin privilegios (`kipu_app`).
- **Compilador de consultas seguro:** El cliente nunca envía SQL; los filtros (`?sort=&filter=&cursor=`) se validan contra `core.field_def`.
- **Paginación *keyset* + Modo Captura:** Edición rápida tipo hoja de cálculo con estado sincronizado en la URL.
- **Esquema extensible:** Entidades, campos tipados y vistas (`grid`, `board`, `summary`) persistidos en catálogo.

---

## Estructura del proyecto

```text
kipugrid/
├─ api/                  # Backend Go 1.23+ (cmd/server, internal/)
├─ migrations/           # Esquema PostgreSQL 17 con FORCE RLS
├─ web/                  # Frontend Nuxt 4 + Vue 3 + TanStack Query
├─ assets/               # Identidad visual
└─ docker-compose.yml    # PostgreSQL 17 listo para desarrollo
```

## Inicio rápido

```bash
# 1. Levantar PostgreSQL 17
docker compose up -d

# 2. Iniciar API Go
cd api && go run ./cmd/server

# 3. Iniciar Frontend Nuxt 4
cd web && pnpm install && pnpm dev
```
