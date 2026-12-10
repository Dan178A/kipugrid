import type { FieldDef } from './types'

const NUMBER_PATTERN = /^[+-]?(\d+(\.\d*)?|\.\d+)$/

function isEmpty(value: unknown): boolean {
  return value === null || value === undefined || value === ''
}

export function isValidIsoDate(value: string): boolean {
  const match = /^(\d{4})-(\d{2})-(\d{2})$/.exec(value)
  if (!match) return false
  const year = Number(match[1])
  const month = Number(match[2])
  const day = Number(match[3])
  if (month < 1 || month > 12 || day < 1 || day > 31) return false
  const date = new Date(Date.UTC(year, month - 1, day))
  return date.getUTCFullYear() === year && date.getUTCMonth() === month - 1 && date.getUTCDate() === day
}

/**
 * Valida un valor contra la definición tipada del catálogo. Devuelve un mensaje de
 * error legible o null si el valor es aceptable. Los campos opcionales vacíos se
 * consideran válidos; los obligatorios no.
 */
export function validateFieldValue(field: FieldDef, value: unknown): string | null {
  if (isEmpty(value)) {
    return field.config?.required ? `El campo «${field.label}» es obligatorio.` : null
  }

  switch (field.data_type) {
    case 'text':
      if (typeof value !== 'string') return `El campo «${field.label}» debe ser texto.`
      if (value.length > 5000) return `El campo «${field.label}» supera 5000 caracteres.`
      return null
    case 'relation':
      if (typeof value !== 'string' || value.trim() === '') {
        return `El campo «${field.label}» debe ser un identificador de relación.`
      }
      return null
    case 'number': {
      if (typeof value === 'number') {
        return Number.isFinite(value) ? null : `El campo «${field.label}» debe ser un número.`
      }
      if (typeof value === 'string' && NUMBER_PATTERN.test(value.trim()) && Number.isFinite(Number(value))) {
        return null
      }
      return `El campo «${field.label}» debe ser un número.`
    }
    case 'date':
      if (typeof value === 'string' && isValidIsoDate(value)) return null
      return `El campo «${field.label}» debe tener el formato AAAA-MM-DD.`
    case 'boolean':
      if (typeof value === 'boolean') return null
      if (value === 'true' || value === 'false') return null
      return `El campo «${field.label}» debe ser verdadero o falso.`
    case 'enum': {
      if (typeof value !== 'string') return `El campo «${field.label}» debe ser una opción válida.`
      const options = field.config?.options ?? []
      if (options.length > 0 && !options.includes(value)) {
        return `El campo «${field.label}» no contiene una opción permitida.`
      }
      return null
    }
    default:
      return `El tipo del campo «${field.label}» no está soportado.`
  }
}

/** Valida un registro completo y devuelve un mapa clave→mensaje. */
export function validateRecord(fields: FieldDef[], payload: Record<string, unknown>): Record<string, string> {
  const errors: Record<string, string> = {}
  for (const field of fields) {
    const error = validateFieldValue(field, payload[field.key])
    if (error) errors[field.key] = error
  }
  return errors
}

/**
 * Convierte los valores de un formulario (siempre texto o checkbox) a los tipos
 * que espera la API. Los campos vacíos se omiten salvo que sean de texto.
 */
export function coerceRecord(fields: FieldDef[], payload: Record<string, unknown>): Record<string, unknown> {
  const result: Record<string, unknown> = {}
  for (const field of fields) {
    const value = payload[field.key]
    if (isEmpty(value)) continue
    switch (field.data_type) {
      case 'number':
        result[field.key] = typeof value === 'number' ? value : Number(value)
        break
      case 'boolean':
        result[field.key] = typeof value === 'boolean' ? value : value === 'true'
        break
      default:
        result[field.key] = value
    }
  }
  return result
}
