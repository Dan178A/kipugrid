-- KipuGrid — aislamiento multi-tenant: RLS forzada y rol de aplicación.
--
-- Requiere que el rol de aplicación kipu_app exista (lo crea docker/initdb al
-- inicializar la base de datos, o `go run ./cmd/migrate`). El rol es LOGIN, sin
-- SUPERUSER, sin BYPASSRLS y no es dueño de ninguna tabla: por eso las políticas
-- se aplican siempre, incluso aunque el motor llegara a ejecutar como dueño
-- (FORCE ROW LEVEL SECURITY).
--
-- Archivo idempotente: puede reaplicarse sobre una base de datos ya inicializada.
-- Los avisos de los DROP ... IF EXISTS se silencian para no ensuciar la bitácora.
SET LOCAL client_min_messages = WARNING;

-- ---------------------------------------------------------------------------
-- 1) RLS habilitada y forzada en TODAS las tablas
-- ---------------------------------------------------------------------------

DO $$
DECLARE
  tabla TEXT;
BEGIN
  FOR tabla IN
    SELECT c.relname
    FROM pg_catalog.pg_class c
    JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
    WHERE n.nspname = 'core' AND c.relkind = 'r'
  LOOP
    EXECUTE format('ALTER TABLE core.%I ENABLE ROW LEVEL SECURITY', tabla);
    EXECUTE format('ALTER TABLE core.%I FORCE ROW LEVEL SECURITY', tabla);
  END LOOP;
END
$$;

-- ---------------------------------------------------------------------------
-- 2) Funciones auxiliares de las políticas
-- ---------------------------------------------------------------------------

-- Rol que tiene el usuario de la transacción actual dentro de una organización.
-- Devuelve NULL si no pertenece a ella o si no hay contexto de usuario.
CREATE OR REPLACE FUNCTION core.member_role(p_org_id UUID) RETURNS TEXT
LANGUAGE sql STABLE
AS $$
  SELECT m.role
  FROM core.membership m
  WHERE m.org_id = p_org_id AND m.user_id = core.current_user_id();
$$;

-- Comprobación de privilegio para las dos funciones de resolución previa a la
-- sesión que se crean a continuación. Falla de forma explícita (y sin aplicar nada,
-- porque el archivo corre en una transacción) si el rol que migra no supera la RLS.
DO $$
BEGIN
  IF NOT EXISTS (
    SELECT 1 FROM pg_catalog.pg_roles
    WHERE rolname = current_user AND (rolsuper OR rolbypassrls)
  ) THEN
    RAISE EXCEPTION
      'KipuGrid: el rol "%" que aplica las migraciones debe ser SUPERUSER o tener BYPASSRLS para ser dueño de core.login_lookup y core.session_resolve (todas las tablas usan FORCE ROW LEVEL SECURITY).',
      current_user;
  END IF;
END
$$;

-- Resolución previa a la sesión: devuelve las credenciales de una cuenta a partir
-- del correo, para que la API pueda verificar la clave (Argon2id).
-- Se invoca sin contexto de usuario, por lo que debe ser SECURITY DEFINER. Como todas
-- las tablas tienen FORCE ROW LEVEL SECURITY, el dueño de la tabla también está sujeto
-- a las políticas: solo un dueño superusuario o con BYPASSRLS puede resolver estas
-- consultas. Ese requisito se comprueba justo antes de crear las funciones.
CREATE OR REPLACE FUNCTION core.login_lookup(p_email TEXT)
RETURNS TABLE (user_id UUID, password_hash TEXT, is_active BOOLEAN)
LANGUAGE plpgsql STABLE SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
  RETURN QUERY
  SELECT u.id, u.password_hash, u.is_active
  FROM core.user_account u
  WHERE u.email = lower(p_email);
END;
$$;

-- Resolución previa a la sesión: devuelve el usuario y la vigencia de una sesión
-- activa (no revocada, no caducada, de una cuenta activa) a partir del hash del
-- token. Mismo endurecimiento que core.login_lookup.
CREATE OR REPLACE FUNCTION core.session_resolve(p_token_hash TEXT)
RETURNS TABLE (user_id UUID, expires_at TIMESTAMPTZ)
LANGUAGE plpgsql STABLE SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
  RETURN QUERY
  SELECT s.user_id, s.expires_at
  FROM core.auth_session s
  JOIN core.user_account u ON u.id = s.user_id AND u.is_active
  WHERE s.token_hash = lower(p_token_hash)
    AND s.revoked_at IS NULL
    AND s.expires_at > now();
END;
$$;

-- ---------------------------------------------------------------------------
-- 3) Políticas: sin contexto de usuario no se devuelve ninguna fila
-- ---------------------------------------------------------------------------

-- Cada usuario solo ve su propia cuenta.
DROP POLICY IF EXISTS p_user_account_self ON core.user_account;
CREATE POLICY p_user_account_self ON core.user_account
  FOR SELECT
  USING (id = core.current_user_id());

-- Cada usuario solo ve sus propias pertenencias a organizaciones.
DROP POLICY IF EXISTS p_membership_self ON core.membership;
CREATE POLICY p_membership_self ON core.membership
  FOR SELECT
  USING (user_id = core.current_user_id());

-- Una organización es visible solo para sus miembros.
DROP POLICY IF EXISTS p_organization_member_read ON core.organization;
CREATE POLICY p_organization_member_read ON core.organization
  FOR SELECT
  USING (core.member_role(organization.id) IS NOT NULL);

-- ---------------------------------------------------------------------------
-- 4) Políticas del catálogo: lectura para miembros, escritura solo para admin
-- ---------------------------------------------------------------------------

DROP POLICY IF EXISTS p_entity_def_member_read ON core.entity_def;
CREATE POLICY p_entity_def_member_read ON core.entity_def
  FOR SELECT
  USING (core.member_role(entity_def.org_id) IS NOT NULL);

DROP POLICY IF EXISTS p_entity_def_admin_insert ON core.entity_def;
CREATE POLICY p_entity_def_admin_insert ON core.entity_def
  FOR INSERT
  WITH CHECK (core.member_role(org_id) = 'admin');

DROP POLICY IF EXISTS p_entity_def_admin_update ON core.entity_def;
CREATE POLICY p_entity_def_admin_update ON core.entity_def
  FOR UPDATE
  USING (core.member_role(entity_def.org_id) = 'admin')
  WITH CHECK (core.member_role(org_id) = 'admin');

DROP POLICY IF EXISTS p_field_def_member_read ON core.field_def;
CREATE POLICY p_field_def_member_read ON core.field_def
  FOR SELECT
  USING (core.member_role(field_def.org_id) IS NOT NULL);

DROP POLICY IF EXISTS p_field_def_admin_insert ON core.field_def;
CREATE POLICY p_field_def_admin_insert ON core.field_def
  FOR INSERT
  WITH CHECK (core.member_role(org_id) = 'admin');

DROP POLICY IF EXISTS p_field_def_admin_update ON core.field_def;
CREATE POLICY p_field_def_admin_update ON core.field_def
  FOR UPDATE
  USING (core.member_role(field_def.org_id) = 'admin')
  WITH CHECK (core.member_role(org_id) = 'admin');

DROP POLICY IF EXISTS p_view_def_member_read ON core.view_def;
CREATE POLICY p_view_def_member_read ON core.view_def
  FOR SELECT
  USING (core.member_role(view_def.org_id) IS NOT NULL);

-- ---------------------------------------------------------------------------
-- 5) Políticas de registros: lectura para miembros, escritura para editor/admin
-- ---------------------------------------------------------------------------

DROP POLICY IF EXISTS p_record_entry_member_read ON core.record_entry;
CREATE POLICY p_record_entry_member_read ON core.record_entry
  FOR SELECT
  USING (core.member_role(record_entry.org_id) IS NOT NULL);

DROP POLICY IF EXISTS p_record_entry_editor_insert ON core.record_entry;
CREATE POLICY p_record_entry_editor_insert ON core.record_entry
  FOR INSERT
  WITH CHECK (core.member_role(org_id) IN ('editor', 'admin'));

DROP POLICY IF EXISTS p_record_entry_editor_update ON core.record_entry;
CREATE POLICY p_record_entry_editor_update ON core.record_entry
  FOR UPDATE
  USING (core.member_role(record_entry.org_id) IN ('editor', 'admin'))
  WITH CHECK (core.member_role(org_id) IN ('editor', 'admin'));

-- ---------------------------------------------------------------------------
-- 6) Políticas de sesiones: cada usuario solo administra sus propias sesiones
-- ---------------------------------------------------------------------------

DROP POLICY IF EXISTS p_auth_session_self_read ON core.auth_session;
CREATE POLICY p_auth_session_self_read ON core.auth_session
  FOR SELECT
  USING (user_id = core.current_user_id());

DROP POLICY IF EXISTS p_auth_session_self_insert ON core.auth_session;
CREATE POLICY p_auth_session_self_insert ON core.auth_session
  FOR INSERT
  WITH CHECK (user_id = core.current_user_id());

DROP POLICY IF EXISTS p_auth_session_self_update ON core.auth_session;
CREATE POLICY p_auth_session_self_update ON core.auth_session
  FOR UPDATE
  USING (user_id = core.current_user_id())
  WITH CHECK (user_id = core.current_user_id());

-- ---------------------------------------------------------------------------
-- 7) Permisos mínimos del rol de aplicación kipu_app
-- ---------------------------------------------------------------------------

-- Punto de partida limpio (idempotente aunque el esquema evolucione).
REVOKE ALL ON ALL TABLES IN SCHEMA core FROM kipu_app;
REVOKE ALL ON ALL FUNCTIONS IN SCHEMA core FROM kipu_app;
REVOKE ALL ON ALL SEQUENCES IN SCHEMA core FROM kipu_app;

GRANT USAGE ON SCHEMA core TO kipu_app;

-- Identidad y tenencia: solo lectura.
GRANT SELECT (id, email, display_name, is_active, created_at) ON core.user_account TO kipu_app;
GRANT SELECT (user_id, org_id, role, created_at) ON core.membership TO kipu_app;
GRANT SELECT (id, slug, name, created_at) ON core.organization TO kipu_app;

-- Catálogo: lectura para todos; escritura (limitada a etiquetas, icono y campos)
-- solo para administradores, que es a quien las políticas se lo permiten.
GRANT SELECT ON core.entity_def TO kipu_app;
GRANT INSERT (org_id, slug, label, icon) ON core.entity_def TO kipu_app;
GRANT UPDATE (label, icon, updated_at) ON core.entity_def TO kipu_app;

GRANT SELECT ON core.field_def TO kipu_app;
GRANT INSERT (org_id, entity_id, key, label, data_type, config_json, order_index) ON core.field_def TO kipu_app;
GRANT UPDATE (label, data_type, config_json, order_index, updated_at) ON core.field_def TO kipu_app;

GRANT SELECT ON core.view_def TO kipu_app;

-- Registros: lectura para todos; escritura solo de los valores (ni org_id,
-- entity_id ni created_by son modificables por la API).
GRANT SELECT, INSERT ON core.record_entry TO kipu_app;
GRANT UPDATE (payload, updated_at) ON core.record_entry TO kipu_app;

-- Sesiones: la API crea y revoca; nunca borra.
GRANT SELECT, INSERT ON core.auth_session TO kipu_app;
GRANT UPDATE (revoked_at) ON core.auth_session TO kipu_app;

-- Funciones: las auxiliares y las dos de resolución previa a la sesión.
REVOKE ALL ON FUNCTION core.current_user_id() FROM PUBLIC;
REVOKE ALL ON FUNCTION core.safe_num(TEXT) FROM PUBLIC;
REVOKE ALL ON FUNCTION core.safe_bool(TEXT) FROM PUBLIC;
REVOKE ALL ON FUNCTION core.member_role(UUID) FROM PUBLIC;
REVOKE ALL ON FUNCTION core.login_lookup(TEXT) FROM PUBLIC;
REVOKE ALL ON FUNCTION core.session_resolve(TEXT) FROM PUBLIC;

GRANT EXECUTE ON FUNCTION core.current_user_id() TO kipu_app;
GRANT EXECUTE ON FUNCTION core.safe_num(TEXT) TO kipu_app;
GRANT EXECUTE ON FUNCTION core.safe_bool(TEXT) TO kipu_app;
GRANT EXECUTE ON FUNCTION core.member_role(UUID) TO kipu_app;
GRANT EXECUTE ON FUNCTION core.login_lookup(TEXT) TO kipu_app;
GRANT EXECUTE ON FUNCTION core.session_resolve(TEXT) TO kipu_app;
