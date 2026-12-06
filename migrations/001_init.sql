-- KipuGrid Clean-Room Schema (PostgreSQL 17)
CREATE EXTENSION IF NOT EXISTS pgcrypto;

CREATE SCHEMA IF NOT EXISTS core;

CREATE TABLE core.organization (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  slug TEXT NOT NULL UNIQUE,
  name TEXT NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE core.user_account (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  email TEXT NOT NULL UNIQUE,
  password_hash TEXT NOT NULL,
  is_active BOOLEAN NOT NULL DEFAULT true,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE core.membership (
  user_id UUID NOT NULL REFERENCES core.user_account(id) ON DELETE CASCADE,
  org_id UUID NOT NULL REFERENCES core.organization(id) ON DELETE CASCADE,
  role TEXT NOT NULL CHECK (role IN ('viewer', 'editor', 'admin')),
  PRIMARY KEY (user_id, org_id)
);

CREATE TABLE core.entity_def (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  org_id UUID NOT NULL REFERENCES core.organization(id) ON DELETE CASCADE,
  slug TEXT NOT NULL,
  label TEXT NOT NULL,
  icon TEXT NOT NULL DEFAULT 'table',
  UNIQUE (org_id, slug)
);

CREATE TABLE core.field_def (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  org_id UUID NOT NULL REFERENCES core.organization(id) ON DELETE CASCADE,
  entity_id UUID NOT NULL REFERENCES core.entity_def(id) ON DELETE CASCADE,
  key TEXT NOT NULL,
  label TEXT NOT NULL,
  data_type TEXT NOT NULL CHECK (data_type IN ('text', 'number', 'date', 'boolean', 'enum', 'relation')),
  config_json JSONB NOT NULL DEFAULT '{}'::jsonb,
  order_index INT NOT NULL DEFAULT 0,
  UNIQUE (entity_id, key)
);

CREATE TABLE core.view_def (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  org_id UUID NOT NULL REFERENCES core.organization(id) ON DELETE CASCADE,
  entity_id UUID NOT NULL REFERENCES core.entity_def(id) ON DELETE CASCADE,
  name TEXT NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN ('grid', 'board', 'summary')),
  config_json JSONB NOT NULL DEFAULT '{}'::jsonb
);

CREATE TABLE core.record_entry (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  org_id UUID NOT NULL REFERENCES core.organization(id) ON DELETE CASCADE,
  entity_id UUID NOT NULL REFERENCES core.entity_def(id) ON DELETE CASCADE,
  payload JSONB NOT NULL DEFAULT '{}'::jsonb,
  created_by UUID REFERENCES core.user_account(id),
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_record_entry_org_entity_id ON core.record_entry (org_id, entity_id, id);
CREATE INDEX idx_record_entry_payload_gin ON core.record_entry USING GIN (payload);

-- Helper para obtener el usuario actual de sesión
CREATE OR REPLACE FUNCTION core.current_user_id() RETURNS UUID AS $$
  SELECT NULLIF(current_setting('app.current_user_id', true), '')::uuid;
$$ LANGUAGE sql STABLE;

-- Políticas RLS estrictas
ALTER TABLE core.entity_def ENABLE ROW LEVEL SECURITY;
ALTER TABLE core.entity_def FORCE ROW LEVEL SECURITY;
CREATE POLICY p_entity_org ON core.entity_def
  USING (EXISTS (
    SELECT 1 FROM core.membership m
    WHERE m.org_id = entity_def.org_id AND m.user_id = core.current_user_id()
  ));

ALTER TABLE core.field_def ENABLE ROW LEVEL SECURITY;
ALTER TABLE core.field_def FORCE ROW LEVEL SECURITY;
CREATE POLICY p_field_org ON core.field_def
  USING (EXISTS (
    SELECT 1 FROM core.membership m
    WHERE m.org_id = field_def.org_id AND m.user_id = core.current_user_id()
  ));

ALTER TABLE core.view_def ENABLE ROW LEVEL SECURITY;
ALTER TABLE core.view_def FORCE ROW LEVEL SECURITY;
CREATE POLICY p_view_org ON core.view_def
  USING (EXISTS (
    SELECT 1 FROM core.membership m
    WHERE m.org_id = view_def.org_id AND m.user_id = core.current_user_id()
  ));

ALTER TABLE core.record_entry ENABLE ROW LEVEL SECURITY;
ALTER TABLE core.record_entry FORCE ROW LEVEL SECURITY;
CREATE POLICY p_record_org ON core.record_entry
  USING (EXISTS (
    SELECT 1 FROM core.membership m
    WHERE m.org_id = record_entry.org_id AND m.user_id = core.current_user_id()
  ));
