export type DataType = 'text' | 'number' | 'date' | 'boolean' | 'enum' | 'relation'

export interface FieldConfig {
  required?: boolean
  options?: string[]
  [key: string]: unknown
}

export interface FieldDef {
  id: string
  key: string
  label: string
  data_type: DataType
  config: FieldConfig
  order_index: number
}

export interface ViewDef {
  id: string
  name: string
  kind: string
  config: { columns?: string[]; [key: string]: unknown }
}

export interface EntityDef {
  id: string
  slug: string
  label: string
  icon: string
  fields: FieldDef[]
  views: ViewDef[]
}

export interface OrgDef {
  slug: string
  name: string
  role: 'viewer' | 'editor' | 'admin' | string
}

export interface CatalogResponse {
  org: OrgDef
  entities: EntityDef[]
}

export interface RowRecord {
  id: string
  payload: Record<string, unknown>
  created_at: string
  updated_at: string
}

export interface RowsResponse {
  rows: RowRecord[]
  next_cursor?: string
}

export interface SessionUser {
  id: string
  email: string
  display_name: string
}

export interface SessionOrganization {
  slug: string
  name: string
  role: string
}

export interface SessionResponse {
  user: SessionUser
  organizations: SessionOrganization[]
}
