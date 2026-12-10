export interface CursorPayload {
  v: Array<string | null>
  id: string
}

const UUID_PATTERN = /^[0-9a-f]{8}-[0-9a-f]{4}-[1-5][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/i

function encodeBase64Url(value: string): string {
  const bytes = new TextEncoder().encode(value)
  let binary = ''
  for (const byte of bytes) binary += String.fromCharCode(byte)
  return btoa(binary).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '')
}

function decodeBase64Url(value: string): string {
  const normalized = value.replace(/-/g, '+').replace(/_/g, '/')
  const padding = '='.repeat((4 - (normalized.length % 4)) % 4)
  const binary = atob(normalized + padding)
  const bytes = Uint8Array.from(binary, (char) => char.charCodeAt(0))
  return new TextDecoder().decode(bytes)
}

/** Serializa un cursor keyset opaco en base64url. */
export function encodeCursor(payload: CursorPayload): string {
  return encodeBase64Url(JSON.stringify(payload))
}

/**
 * Decodifica y valida de forma defensiva el cursor devuelto por la API. Un cursor
 * malformado se trata como "sin cursor" en la UI, nunca se envía a ciegas.
 */
export function decodeCursor(raw: string | null | undefined): CursorPayload | null {
  if (!raw) return null
  try {
    const decoded = JSON.parse(decodeBase64Url(raw.trim())) as unknown
    if (!decoded || typeof decoded !== 'object') return null
    const record = decoded as Record<string, unknown>
    const values = record.v
    const id = record.id
    if (!Array.isArray(values) || typeof id !== 'string' || !UUID_PATTERN.test(id)) return null
    if (values.length > 16) return null
    const normalized: Array<string | null> = []
    for (const value of values) {
      if (value !== null && typeof value !== 'string') return null
      normalized.push(value)
    }
    return { v: normalized, id }
  } catch {
    return null
  }
}
