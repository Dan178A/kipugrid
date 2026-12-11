<p align="center">
  <img src="./assets/banner.svg" alt="KipuGrid Banner" width="100%" />
</p>

<p align="center">
  <img src="https://img.shields.io/badge/Go-1.23+-E5C158?style=flat-square&logo=go&logoColor=0A0907" alt="Go" />
  <img src="https://img.shields.io/badge/PostgreSQL-17_RLS-161410?style=flat-square&logo=postgresql&logoColor=E5C158" alt="PostgreSQL" />
  <img src="https://img.shields.io/badge/Nuxt-4_Vue_3-161410?style=flat-square&logo=nuxtdotjs&logoColor=E5C158" alt="Nuxt 4" />
  <a href="https://github.com/Dan178A/kipugrid/actions/workflows/ci.yml">
    <img src="https://github.com/Dan178A/kipugrid/actions/workflows/ci.yml/badge.svg" alt="CI" />
  </a>
</p>

---

### El problema
Equipos operativos en clínicas, talleres, constructoras y distribuidoras gestionan su día a día en hojas de cálculo compartidas donde cualquiera puede borrar filas, no existe aislamiento real entre clientes o sucursales y programar una pantalla CRUD por cada módulo nuevo frena el producto.

### Qué resuelve KipuGrid
**KipuGrid** reemplaza los CRUDs repetitivos con **una única interfaz genérica guiada por catálogo** en PostgreSQL. Registrar una entidad con sus campos tipados en el catálogo basta para tener pantalla, y las vistas declaradas en el catálogo (`grid`, `board`, `summary`) determinan cómo se presenta cada conjunto de datos, mientras que el motor de base de datos garantiza el aislamiento multi-cliente mediante **`FORCE ROW LEVEL SECURITY`**.

---

## Arquitectura

```mermaid
flowchart LR
  U[Nuxt 4 + Vue 3] -->|HTTPS + Cookie HttpOnly| API[Go API - chi]
  API --> AUTH[Auth Argon2id + Sesiones]
  AUTH --> CAT[Motor de Catálogo]
  AUTH --> QRY[Query Compiler Whitelist]
  CAT --> TX[WithTenantTx: SET LOCAL app.current_user_id]
  QRY --> TX
  TX --> PG[(PostgreSQL 17 - FORCE RLS)]
```

### Capacidades implementadas
- **Aislamiento en motor de BD:** todas las tablas de `core` tienen `ENABLE` + `FORCE ROW LEVEL SECURITY`; la API se conecta con el rol `kipu_app` (`LOGIN`, sin `SUPERUSER`, sin `BYPASSRLS` y sin ser dueño de tablas).
- **`WithTenantTx`:** cada operación abre una transacción y fija `app.current_user_id` con `set_config(..., true)` (ámbito local a la transacción), por lo que dos peticiones concurrentes nunca comparten contexto.
- **Autenticación:** contraseñas Argon2id, sesiones opacas en cookie `HttpOnly` (`SameSite=Lax`), hash SHA-256 del token en la base de datos y expiración configurable.
- **Catálogo dinámico:** entidades, campos tipados (`text`, `number`, `date`, `boolean`, `enum`, `relation`) y vistas (`grid`, `board`, `summary`) persistidos en PostgreSQL.
- **Motor de consultas:** filtros y ordenamientos compilados contra la whitelist de `core.field_def`; operadores `eq`, `contains`, `gt`, `lt`, `in`; paginación *keyset*; rechazo explícito de campos, operadores o valores desconocidos. El cliente nunca envía SQL.
- **Edición y captura:** lectura paginada, inserción validada por tipo, `PATCH` parcial y endpoint de estudio de esquema reservado al rol `admin`.
- **UI Nuxt 4:** `GridRenderer` virtualizado con edición inline y *debounce*, `FormRenderer` generado desde el catálogo, TanStack Query y estado de vista en la URL (`?entity=&view=&cursor=&sort=&filter=&capture=1`).

---

## Inicio rápido

Requisitos: Docker, Go 1.23+, Node 24 y pnpm 9.

```bash
# 1. Configura las claves locales (el archivo .env está ignorado por git)
cp .env.example .env
# edita KIPU_DB_PASSWORD, KIPU_APP_DB_PASSWORD y KIPU_SEED_PASSWORD

# 2. Levanta PostgreSQL 17 en el puerto 5435
docker compose up -d

# 3. Aplica migraciones y crea el rol kipu_app (idempotente)
cd api
go run ./cmd/migrate

# 4. Datos de demostración (opcional)
go run ./cmd/seed

# 5. API en http://127.0.0.1:8183
go run ./cmd/server
```

En otra terminal:

```bash
cd web
pnpm install
pnpm dev
```

Abre **http://localhost:3103**. Usuarios sembrados (la contraseña es el valor de
`KIPU_SEED_PASSWORD`):

| Correo | Organización | Rol |
| --- | --- | --- |
| `ana@kipugrid.test` | Andes Salud | admin |
| `bruno@kipugrid.test` | Andes Salud | editor |
| `viewer@kipugrid.test` | Andes Salud | viewer |
| `carla@kipugrid.test` | Taller Norte | admin |

> El volumen de PostgreSQL conserva los datos entre reinicios. Los scripts de
> inicialización solo se ejecutan con un volumen vacío; para recrear la base:
> `docker compose down -v && docker compose up -d`.

---

## API v1

| Método | Ruta | Descripción |
| --- | --- | --- |
| `POST` | `/api/v1/auth/login` | Inicia sesión y emite la cookie `HttpOnly`. |
| `POST` | `/api/v1/auth/logout` | Revoca la sesión actual. |
| `GET` | `/api/v1/auth/me` | Usuario y organizaciones visibles. |
| `GET` | `/api/v1/orgs/{orgSlug}/catalog` | Entidades, campos y vistas de la organización. |
| `GET` | `/api/v1/orgs/{orgSlug}/entities/{entitySlug}/rows` | Filas con cursor keyset, `limit`, `sort` y `filter`. |
| `POST` | `/api/v1/orgs/{orgSlug}/entities/{entitySlug}/rows` | Inserta una fila validada contra el catálogo. |
| `PATCH` | `/api/v1/orgs/{orgSlug}/entities/{entitySlug}/rows/{rowId}` | Edición parcial. |
| `POST` | `/api/v1/orgs/{orgSlug}/studio/entities` | Crea o edita entidad y campos (solo `admin`). |

### Sintaxis de consultas

- Ordenamiento: `sort=-created_at` (descendente) o `sort=nombre,-edad`.
- Filtros: `filter=estado:eq:abierto,edad:gt:30,nombre:contains:ana`.
- Listas: `filter=estado:in:baja|media|alta`.
- Paginación: usa el valor opaco de `next_cursor` como `cursor`; no se interpreta en el cliente.

Los valores viajan como parámetros de PostgreSQL. Las claves se validan contra el
catálogo y los operadores contra el tipo del campo.

---

## Variables de entorno

| Variable | Uso |
| --- | --- |
| `KIPU_DB_PASSWORD` | Contraseña del rol propietario/superusuario del contenedor. |
| `KIPU_APP_DB_PASSWORD` | Contraseña del rol de aplicación `kipu_app`. |
| `PORT` | Puerto de la API (por defecto `8183`). |
| `KIPU_DB_HOST`, `KIPU_DB_PORT`, `KIPU_DB_NAME` | Conexión (por defecto `127.0.0.1:5435/kipugrid`). |
| `KIPU_DB_APP_USER`, `KIPU_DB_APP_PASSWORD` | Credenciales de ejecución de la API. |
| `KIPU_DB_ADMIN_USER`, `KIPU_DB_ADMIN_PASSWORD` | Solo para `cmd/migrate` y `cmd/seed`. |
| `KIPU_SESSION_TTL_HOURS` | Vigencia de sesión (por defecto 168 h). |
| `KIPU_COOKIE_SECURE` | `true` en producción con HTTPS. |
| `KIPU_ALLOWED_ORIGINS` | Orígenes CORS separados por comas. |
| `KIPU_SEED_PASSWORD` | Contraseña de los usuarios de demostración. |
| `TEST_ADMIN_DATABASE_URL` | URL del rol administrador para tests de integración. |
| `TEST_APP_DATABASE_URL` | URL del rol `kipu_app` para tests de integración. |

Nunca se versionan claves reales: `.env` está en `.gitignore` y `.env.example`
solo contiene valores de ejemplo.

---

## Tests y calidad

```bash
# Backend: unitarios + integración RLS contra PostgreSQL real
cd api
go test ./...

# Los tests de integración se ejecutan si defines las URLs; si faltan, se omiten
# de forma visible. Ejemplo con la base local:
set -a && . ../.env && set +a
go test ./internal/db -v
```

La suite de integración comprueba, contra PostgreSQL real:

1. Que `kipu_app` no es `SUPERUSER`, no tiene `BYPASSRLS`, no puede crear roles/bases y no es dueño de tablas.
2. Que sin `app.current_user_id` ninguna tabla devuelve filas.
3. Que el usuario A no ve, no actualiza ni inserta datos de la organización B en catálogo, campos, vistas y registros.
4. Que transacciones concurrentes de A y B no cruzan contexto.
5. Que `WithTenantTx` exige un usuario y revierte ante error.

```bash
# Frontend: lint, typecheck, tests y build
cd web
pnpm lint
pnpm typecheck
pnpm test
pnpm build
```

Los tests de Vitest cubren el estado de vista en la URL, la decodificación defensiva
del cursor, la validación por tipo del catálogo, el *debounce* de edición y el
cálculo de la ventana virtualizada.

### Integración continua

`.github/workflows/ci.yml` ejecuta dos jobs en `ubuntu-latest`:

- **api:** `gofmt`, `go vet`, `go build`, `go run ./cmd/migrate` y `go test ./...` con un servicio `postgres:17-alpine`. Las URLs de test se definen en el workflow, por lo que los tests RLS corren de verdad.
- **web:** instalación con `--frozen-lockfile`, `lint`, `typecheck`, `test` y `build`.

---

## Estructura

```text
kipugrid/
├─ api/
│  ├─ cmd/server/          # API HTTP
│  ├─ cmd/migrate/         # rol kipu_app + migraciones
│  ├─ cmd/seed/            # datos sintéticos de demostración
│  └─ internal/
│     ├─ auth/             # Argon2id, sesiones, identidad
│     ├─ catalog/          # entidades, campos, vistas
│     ├─ db/               # pool, WithTenantTx, migrador
│     ├─ httpapi/          # rutas, middlewares, handlers
│     ├─ query/            # compilador whitelist + cursor keyset
│     └─ records/          # lectura/escritura validada
├─ migrations/             # esquema PostgreSQL 17 con FORCE RLS
├─ web/
│  ├─ app/components/      # GridRenderer, FormRenderer
│  ├─ app/pages/           # login, workspace
│  ├─ app/utils/           # estado de URL, cursor, validación, debounce
│  └─ tests/unit/          # Vitest
├─ docker/initdb/          # creación del rol de aplicación
├─ assets/banner.svg
└─ docker-compose.yml
```

---

## Seguridad

- La identidad se deriva siempre de la sesión en servidor; nunca de parámetros del cliente.
- `core.login_lookup` y `core.session_resolve` son funciones `SECURITY DEFINER` mínimas, con `search_path` fijado, para resolver credenciales antes de conocer al usuario.
- Los grants de `kipu_app` son por columna: la API no puede cambiar `org_id`, `entity_id`, `created_by` ni el token de sesión.
- Los filtros, ordenamientos y cursores se validan dos veces: al parsear y al compilar.
- Las cookies de sesión no se registran en logs y se eliminan al cerrar sesión.
