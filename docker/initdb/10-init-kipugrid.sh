# Inicialización de una base de datos nueva (PostgreSQL 17).
# Lo ejecuta la imagen oficial de Postgres la primera vez que arranca con el volumen
# vacío (punto de entrada /docker-entrypoint-initdb.d). Crea el rol de aplicación sin
# privilegios y aplica, en orden alfabético, todas las migraciones de ./migrations.
#
# El cuerpo se ejecuta en un subshell para no alterar las opciones de shell del punto
# de entrada, tanto si el script se invoca como si se «sourcea».

(
  set -euo pipefail
  export LC_ALL=C

  : "${KIPU_APP_DB_USER:=kipu_app}"
  if [ -z "${KIPU_APP_DB_PASSWORD:-}" ]; then
    echo "ERROR: la variable KIPU_APP_DB_PASSWORD es obligatoria para crear el rol de aplicación." >&2
    false
  fi

  MIGRATIONS_DIR="${KIPU_MIGRATIONS_DIR:-/docker-entrypoint-migrations.d}"
  if [ ! -d "${MIGRATIONS_DIR}" ]; then
    echo "ERROR: no existe el directorio de migraciones ${MIGRATIONS_DIR}." >&2
    false
  fi

  PSQL_ARGS=(--username "${POSTGRES_USER}" --dbname "${POSTGRES_DB}" --no-psqlrc --set ON_ERROR_STOP=1)

  # 1) Rol de aplicación: LOGIN, sin SUPERUSER, sin BYPASSRLS y sin rol de creación.
  #    El nombre y la clave viajan como variables de psql (nunca se interpolan a mano).
  EXISTE="$(psql "${PSQL_ARGS[@]}" --tuples-only --no-align --set "app_role=${KIPU_APP_DB_USER}" <<'SQL'
SELECT 1 FROM pg_catalog.pg_roles WHERE rolname = :'app_role';
SQL
)"
  if [ "${EXISTE}" != "1" ]; then
    psql "${PSQL_ARGS[@]}" \
      --set "app_role=${KIPU_APP_DB_USER}" \
      --set "app_password=${KIPU_APP_DB_PASSWORD}" <<'SQL'
CREATE ROLE :"app_role"
  LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT NOREPLICATION NOBYPASSRLS
  PASSWORD :'app_password';
SQL
    echo "Rol de aplicación ${KIPU_APP_DB_USER} creado."
  else
    echo "El rol de aplicación ${KIPU_APP_DB_USER} ya existe: no se modifica."
  fi

  # 2) Migraciones en orden; cada archivo se aplica dentro de una única transacción.
  for MIGRACION in "${MIGRATIONS_DIR}"/*.sql; do
    echo "Aplicando migración: $(basename "${MIGRACION}")"
    psql "${PSQL_ARGS[@]}" --single-transaction --file "${MIGRACION}"
  done

  echo "Inicialización de KipuGrid completada."
)
