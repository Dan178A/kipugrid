-- KipuGrid — funciones de conversión segura para el motor de consultas.
--
-- Los filtros y ordenamientos se compilan contra columnas del catálogo, pero el
-- contenido de payload puede venir de datos antiguos o migraciones externas. Estas
-- funciones convierten texto a tipos sin lanzar excepciones: devuelven NULL cuando
-- el valor no tiene el formato esperado, de modo que una fila malformada nunca
-- rompe la consulta de toda la tabla.
--
-- Archivo idempotente. Los avisos de los DROP ... IF EXISTS se silencian.
SET LOCAL client_min_messages = WARNING;

-- Fecha ISO (YYYY-MM-DD) válida o NULL.
CREATE OR REPLACE FUNCTION core.safe_date(p_value TEXT) RETURNS DATE
LANGUAGE plpgsql IMMUTABLE
AS $$
BEGIN
  IF p_value IS NULL OR p_value !~ '^\d{4}-\d{2}-\d{2}$' THEN
    RETURN NULL;
  END IF;
  RETURN p_value::date;
EXCEPTION WHEN others THEN
  RETURN NULL;
END;
$$;

-- Marca de tiempo ISO-8601 (con o sin zona) válida o NULL.
CREATE OR REPLACE FUNCTION core.safe_timestamptz(p_value TEXT) RETURNS TIMESTAMPTZ
LANGUAGE plpgsql IMMUTABLE
AS $$
BEGIN
  IF p_value IS NULL OR p_value = '' THEN
    RETURN NULL;
  END IF;
  RETURN p_value::timestamptz;
EXCEPTION WHEN others THEN
  RETURN NULL;
END;
$$;

-- Permisos del rol de aplicación para las nuevas funciones auxiliares.
REVOKE ALL ON FUNCTION core.safe_date(TEXT) FROM PUBLIC;
REVOKE ALL ON FUNCTION core.safe_timestamptz(TEXT) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION core.safe_date(TEXT) TO kipu_app;
GRANT EXECUTE ON FUNCTION core.safe_timestamptz(TEXT) TO kipu_app;

-- Las claves del payload no pueden colisionar con columnas base de record_entry:
-- el compilador las interpreta como columnas propias y el resultado sería ambiguo.
ALTER TABLE core.field_def DROP CONSTRAINT IF EXISTS field_def_key_not_reserved;
ALTER TABLE core.field_def
  ADD CONSTRAINT field_def_key_not_reserved
  CHECK (key NOT IN ('id', 'created_at', 'updated_at'));
