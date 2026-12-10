-- KipuGrid — esquema de catálogo y registro (PostgreSQL 17).
--
-- Archivo idempotente: puede reaplicarse sobre una base de datos ya inicializada.
-- Las políticas de seguridad por fila (ROW LEVEL SECURITY) y los permisos del rol
-- de aplicación se definen en 002_rls_app_role.sql.
-- Los avisos de los DROP ... IF EXISTS se silencian para no ensuciar la bitácora.
SET LOCAL client_min_messages = WARNING;

CREATE EXTENSION IF NOT EXISTS pgcrypto;

CREATE SCHEMA IF NOT EXISTS core;

-- ---------------------------------------------------------------------------
-- Identidad y tenencia
-- ---------------------------------------------------------------------------

CREATE TABLE IF NOT EXISTS core.organization (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  slug TEXT NOT NULL UNIQUE CHECK (slug ~ '^[a-z0-9][a-z0-9-]{1,62}$'),
  name TEXT NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS core.user_account (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  email TEXT NOT NULL UNIQUE CHECK (email = lower(email) AND email <> ''),
  display_name TEXT NOT NULL DEFAULT '',
  password_hash TEXT NOT NULL,
  is_active BOOLEAN NOT NULL DEFAULT true,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS core.membership (
  user_id UUID NOT NULL REFERENCES core.user_account(id) ON DELETE CASCADE,
  org_id UUID NOT NULL REFERENCES core.organization(id) ON DELETE CASCADE,
  role TEXT NOT NULL CHECK (role IN ('viewer', 'editor', 'admin')),
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  PRIMARY KEY (user_id, org_id)
);

-- ---------------------------------------------------------------------------
-- Catálogo guiado por metadatos
-- ---------------------------------------------------------------------------

CREATE TABLE IF NOT EXISTS core.entity_def (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  org_id UUID NOT NULL REFERENCES core.organization(id) ON DELETE CASCADE,
  slug TEXT NOT NULL CHECK (slug ~ '^[a-z][a-z0-9_]{0,63}$'),
  label TEXT NOT NULL,
  icon TEXT NOT NULL DEFAULT 'table',
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (org_id, slug),
  -- Clave única compuesta: permite que las tablas hijas exijan que la entidad
  -- pertenezca a la misma organización que la fila hija.
  UNIQUE (id, org_id)
);

CREATE TABLE IF NOT EXISTS core.field_def (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  org_id UUID NOT NULL,
  entity_id UUID NOT NULL,
  key TEXT NOT NULL CHECK (key ~ '^[a-z][a-z0-9_]{0,63}$'),
  label TEXT NOT NULL,
  data_type TEXT NOT NULL CHECK (data_type IN ('text', 'number', 'date', 'boolean', 'enum', 'relation')),
  config_json JSONB NOT NULL DEFAULT '{}'::jsonb,
  order_index INT NOT NULL DEFAULT 0,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (entity_id, key),
  UNIQUE (id, org_id),
  FOREIGN KEY (entity_id, org_id) REFERENCES core.entity_def(id, org_id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS core.view_def (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  org_id UUID NOT NULL,
  entity_id UUID NOT NULL,
  name TEXT NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN ('grid', 'board', 'summary')),
  config_json JSONB NOT NULL DEFAULT '{}'::jsonb,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (entity_id, name),
  UNIQUE (id, org_id),
  FOREIGN KEY (entity_id, org_id) REFERENCES core.entity_def(id, org_id) ON DELETE CASCADE
);

-- ---------------------------------------------------------------------------
-- Registros (filas genéricas; los valores viven en payload JSONB)
-- ---------------------------------------------------------------------------

CREATE TABLE IF NOT EXISTS core.record_entry (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  org_id UUID NOT NULL,
  entity_id UUID NOT NULL,
  payload JSONB NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(payload) = 'object'),
  created_by UUID REFERENCES core.user_account(id) ON DELETE SET NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  FOREIGN KEY (entity_id, org_id) REFERENCES core.entity_def(id, org_id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_record_entry_org_entity_id ON core.record_entry (org_id, entity_id, id);
-- Orden por defecto de la lectura keyset: los más recientes primero.
CREATE INDEX IF NOT EXISTS idx_record_entry_entity_created_id ON core.record_entry (entity_id, created_at, id);
CREATE INDEX IF NOT EXISTS idx_record_entry_payload_gin ON core.record_entry USING GIN (payload);

-- ---------------------------------------------------------------------------
-- Sesiones (se guarda el hash SHA-256 del token, nunca el token)
-- ---------------------------------------------------------------------------

CREATE TABLE IF NOT EXISTS core.auth_session (
  token_hash TEXT PRIMARY KEY CHECK (token_hash ~ '^[0-9a-f]{64}$'),
  user_id UUID NOT NULL REFERENCES core.user_account(id) ON DELETE CASCADE,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  expires_at TIMESTAMPTZ NOT NULL,
  revoked_at TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS idx_auth_session_user_id ON core.auth_session (user_id);

-- ---------------------------------------------------------------------------
-- Funciones auxiliares
-- ---------------------------------------------------------------------------

-- Usuario resuelto para la transacción actual (NULL si no hay contexto de usuario).
CREATE OR REPLACE FUNCTION core.current_user_id() RETURNS UUID
LANGUAGE sql STABLE
AS $$
  SELECT NULLIF(current_setting('app.current_user_id', true), '')::uuid;
$$;

-- Extrae un valor numérico de un valor JSONB textualizado sin lanzar errores:
-- devuelve NULL si el texto no es un número decimal válido.
CREATE OR REPLACE FUNCTION core.safe_num(p_value TEXT) RETURNS NUMERIC
LANGUAGE sql IMMUTABLE
AS $$
  SELECT CASE
    WHEN p_value ~ '^[+-]?([0-9]+(\.[0-9]*)?|\.[0-9]+)$' THEN p_value::numeric
    ELSE NULL
  END;
$$;

-- Extrae un booleano de un valor JSONB textualizado (NULL si no es true/false).
CREATE OR REPLACE FUNCTION core.safe_bool(p_value TEXT) RETURNS BOOLEAN
LANGUAGE sql IMMUTABLE
AS $$
  SELECT CASE
    WHEN p_value IN ('true', 'false') THEN p_value::boolean
    ELSE NULL
  END;
$$;

-- Mantine updated_at al día en cualquier actualización.
CREATE OR REPLACE FUNCTION core.touch_updated_at() RETURNS TRIGGER
LANGUAGE plpgsql
AS $$
BEGIN
  NEW.updated_at := now();
  RETURN NEW;
END;
$$;

DROP TRIGGER IF EXISTS trg_entity_def_touch ON core.entity_def;
CREATE TRIGGER trg_entity_def_touch BEFORE UPDATE ON core.entity_def
  FOR EACH ROW EXECUTE FUNCTION core.touch_updated_at();

DROP TRIGGER IF EXISTS trg_field_def_touch ON core.field_def;
CREATE TRIGGER trg_field_def_touch BEFORE UPDATE ON core.field_def
  FOR EACH ROW EXECUTE FUNCTION core.touch_updated_at();

DROP TRIGGER IF EXISTS trg_view_def_touch ON core.view_def;
CREATE TRIGGER trg_view_def_touch BEFORE UPDATE ON core.view_def
  FOR EACH ROW EXECUTE FUNCTION core.touch_updated_at();

DROP TRIGGER IF EXISTS trg_record_entry_touch ON core.record_entry;
CREATE TRIGGER trg_record_entry_touch BEFORE UPDATE ON core.record_entry
  FOR EACH ROW EXECUTE FUNCTION core.touch_updated_at();
