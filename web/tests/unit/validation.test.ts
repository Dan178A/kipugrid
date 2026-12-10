import { describe, expect, it } from 'vitest'
import type { FieldDef } from '../../app/utils/types'
import {
  coerceRecord,
  isValidIsoDate,
  validateFieldValue,
  validateRecord,
} from '../../app/utils/validation'

function field(partial: Partial<FieldDef> & Pick<FieldDef, 'key' | 'data_type'>): FieldDef {
  return {
    id: `id-${partial.key}`,
    label: partial.label ?? partial.key,
    config: partial.config ?? {},
    order_index: partial.order_index ?? 0,
    ...partial,
  }
}

const nombre = field({ key: 'nombre', data_type: 'text', config: { required: true } })
const edad = field({ key: 'edad', data_type: 'number' })
const ingreso = field({ key: 'ingreso', data_type: 'date' })
const activo = field({ key: 'activo', data_type: 'boolean' })
const estado = field({ key: 'estado', data_type: 'enum', config: { options: ['abierto', 'cerrado'] } })

describe('validateFieldValue', () => {
  it('valida texto obligatorio y opcional', () => {
    expect(validateFieldValue(nombre, 'Ana')).toBeNull()
    expect(validateFieldValue(nombre, '')).toContain('obligatorio')
    expect(validateFieldValue(edad, '')).toBeNull()
    expect(validateFieldValue(nombre, 5)).not.toBeNull()
  })

  it('acepta números y rechaza NaN, infinito y texto', () => {
    expect(validateFieldValue(edad, 42)).toBeNull()
    expect(validateFieldValue(edad, '42.5')).toBeNull()
    expect(validateFieldValue(edad, '  -3 ')).toBeNull()
    expect(validateFieldValue(edad, '4abc')).not.toBeNull()
    expect(validateFieldValue(edad, Number.NaN)).not.toBeNull()
    expect(validateFieldValue(edad, Number.POSITIVE_INFINITY)).not.toBeNull()
    expect(validateFieldValue(edad, '0x10')).not.toBeNull()
  })

  it('valida fechas ISO reales', () => {
    expect(isValidIsoDate('2026-02-28')).toBe(true)
    expect(isValidIsoDate('2024-02-29')).toBe(true)
    expect(isValidIsoDate('2026-02-31')).toBe(false)
    expect(isValidIsoDate('2026-13-01')).toBe(false)
    expect(validateFieldValue(ingreso, '2026-12-10')).toBeNull()
    expect(validateFieldValue(ingreso, '10/12/2026')).not.toBeNull()
  })

  it('valida booleanos y enumeraciones', () => {
    expect(validateFieldValue(activo, true)).toBeNull()
    expect(validateFieldValue(activo, 'false')).toBeNull()
    expect(validateFieldValue(activo, 'si')).not.toBeNull()
    expect(validateFieldValue(estado, 'abierto')).toBeNull()
    expect(validateFieldValue(estado, 'inventado')).not.toBeNull()
  })
})

describe('validateRecord', () => {
  it('acumula errores por campo', () => {
    const errors = validateRecord([nombre, edad, ingreso], { nombre: '', edad: 'x', ingreso: '2026-99-99' })
    expect(Object.keys(errors)).toEqual(['nombre', 'edad', 'ingreso'])
  })

  it('no devuelve errores con un registro válido', () => {
    expect(validateRecord([nombre, edad], { nombre: 'Ana', edad: 34 })).toEqual({})
  })
})

describe('coerceRecord', () => {
  it('convierte los valores del formulario a los tipos de la API', () => {
    const result = coerceRecord([nombre, edad, activo, ingreso], {
      nombre: 'Ana',
      edad: '34',
      activo: 'true',
      ingreso: '2026-12-10',
    })
    expect(result).toEqual({ nombre: 'Ana', edad: 34, activo: true, ingreso: '2026-12-10' })
  })

  it('omite los valores vacíos', () => {
    expect(coerceRecord([nombre, edad, activo], { nombre: '', edad: '' })).toEqual({})
  })
})
