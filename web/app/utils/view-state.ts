export interface ViewState {
  entity: string
  view: string
  cursor: string
  sort: string
  filter: string
  capture: boolean
}

export const DEFAULT_VIEW_STATE: ViewState = {
  entity: '',
  view: '',
  cursor: '',
  sort: '-created_at',
  filter: '',
  capture: false,
}

function firstValue(value: unknown): string {
  if (Array.isArray(value)) {
    const first = value.find((item) => typeof item === 'string')
    return typeof first === 'string' ? first : ''
  }
  return typeof value === 'string' ? value : ''
}

/** Normaliza el objeto de query de la ruta a un estado de vista tipado. */
export function parseViewState(query: Record<string, unknown> | undefined | null): ViewState {
  if (!query) return { ...DEFAULT_VIEW_STATE }
  const capture = firstValue(query.capture)
  return {
    entity: firstValue(query.entity).trim(),
    view: firstValue(query.view).trim(),
    cursor: firstValue(query.cursor).trim(),
    sort: firstValue(query.sort).trim() || DEFAULT_VIEW_STATE.sort,
    filter: firstValue(query.filter).trim(),
    capture: capture === '1' || capture.toLowerCase() === 'true',
  }
}

/**
 * Convierte el estado en query params. Los campos vacíos se omiten para mantener
 * URLs limpias; capture solo aparece cuando está activo (`capture=1`).
 */
export function buildViewQuery(state: ViewState): Record<string, string> {
  const query: Record<string, string> = {}
  if (state.entity) query.entity = state.entity
  if (state.view) query.view = state.view
  if (state.cursor) query.cursor = state.cursor
  if (state.sort) query.sort = state.sort
  if (state.filter) query.filter = state.filter
  if (state.capture) query.capture = '1'
  return query
}

/**
 * Aplica un cambio de estado. Cambiar de entidad, vista, orden o filtro invalida
 * el cursor de paginación: seguir leyendo con el cursor anterior devolvería filas
 * de otra consulta.
 */
export function withViewChange(state: ViewState, changes: Partial<ViewState>): ViewState {
  const next: ViewState = { ...state, ...changes }
  const resetsCursor =
    ('entity' in changes && changes.entity !== state.entity) ||
    ('view' in changes && changes.view !== state.view) ||
    ('sort' in changes && changes.sort !== state.sort) ||
    ('filter' in changes && changes.filter !== state.filter)
  if (resetsCursor && !('cursor' in changes)) {
    next.cursor = ''
  }
  return next
}

/** Indica si el usuario puede editar filas según su rol. */
export function canEdit(role: string): boolean {
  return role === 'editor' || role === 'admin'
}

/** Indica si el usuario puede administrar el esquema. */
export function canAdmin(role: string): boolean {
  return role === 'admin'
}
