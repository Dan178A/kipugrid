import { describe, expect, it } from 'vitest'
import {
  DEFAULT_VIEW_STATE,
  buildViewQuery,
  canAdmin,
  canEdit,
  parseViewState,
  withViewChange,
} from '../../app/utils/view-state'

describe('parseViewState', () => {
  it('devuelve valores por defecto sin query', () => {
    expect(parseViewState(undefined)).toEqual(DEFAULT_VIEW_STATE)
    expect(parseViewState({})).toEqual(DEFAULT_VIEW_STATE)
  })

  it('lee y normaliza los parámetros de la URL', () => {
    const state = parseViewState({
      entity: 'pacientes',
      view: 'Listado',
      cursor: 'abc',
      sort: '-edad',
      filter: 'activo:eq:true',
      capture: '1',
    })
    expect(state).toEqual({
      entity: 'pacientes',
      view: 'Listado',
      cursor: 'abc',
      sort: '-edad',
      filter: 'activo:eq:true',
      capture: true,
    })
  })

  it('acepta capture=true y valores en arrays', () => {
    const state = parseViewState({ entity: ['a', 'b'], capture: ['true'] })
    expect(state.entity).toBe('a')
    expect(state.capture).toBe(true)
  })

  it('ignora valores que no son strings y recorta espacios', () => {
    const state = parseViewState({ entity: 42, view: '  hola  ', sort: '' })
    expect(state.entity).toBe('')
    expect(state.view).toBe('hola')
    expect(state.sort).toBe(DEFAULT_VIEW_STATE.sort)
  })
})

describe('buildViewQuery', () => {
  it('omite campos vacíos y solo emite capture cuando está activo', () => {
    expect(buildViewQuery({ ...DEFAULT_VIEW_STATE, entity: '', view: '' })).toEqual({
      sort: '-created_at',
    })
    expect(
      buildViewQuery({ ...DEFAULT_VIEW_STATE, entity: 'x', view: 'v', cursor: 'c', filter: 'f', capture: true }),
    ).toEqual({ entity: 'x', view: 'v', cursor: 'c', sort: '-created_at', filter: 'f', capture: '1' })
  })
})

describe('withViewChange', () => {
  it('invalida el cursor al cambiar de vista, orden o filtro', () => {
    const base = { ...DEFAULT_VIEW_STATE, cursor: 'cursor-viejo' }
    expect(withViewChange(base, { view: 'Otra' }).cursor).toBe('')
    expect(withViewChange(base, { sort: 'nombre' }).cursor).toBe('')
    expect(withViewChange(base, { filter: 'x:eq:y' }).cursor).toBe('')
    expect(withViewChange(base, { entity: 'otra' }).cursor).toBe('')
  })

  it('conserva el cursor si se cambia capture o se envía uno nuevo', () => {
    const base = { ...DEFAULT_VIEW_STATE, cursor: 'c1' }
    expect(withViewChange(base, { capture: true }).cursor).toBe('c1')
    expect(withViewChange(base, { view: 'Otra', cursor: 'c2' }).cursor).toBe('c2')
  })
})

describe('permisos de rol', () => {
  it('editor y admin pueden editar; solo admin administra', () => {
    expect(canEdit('admin')).toBe(true)
    expect(canEdit('editor')).toBe(true)
    expect(canEdit('viewer')).toBe(false)
    expect(canAdmin('admin')).toBe(true)
    expect(canAdmin('editor')).toBe(false)
  })
})
