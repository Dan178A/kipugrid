import { describe, expect, it } from 'vitest'
import { decodeCursor, encodeCursor } from '../../app/utils/cursor'

const ID = 'e8ca074e-0960-4bbd-918a-fe13243dfd02'

describe('cursor keyset', () => {
  it('codifica y decodifica valores con acentos', () => {
    const encoded = encodeCursor({ v: ['Lucía', '42'], id: ID })
    expect(encoded).not.toContain('=')
    expect(encoded).not.toContain('+')
    expect(encoded).not.toContain('/')
    expect(decodeCursor(encoded)).toEqual({ v: ['Lucía', '42'], id: ID })
  })

  it('preserva valores nulos', () => {
    const encoded = encodeCursor({ v: [null, 'texto'], id: ID })
    expect(decodeCursor(encoded)).toEqual({ v: [null, 'texto'], id: ID })
  })

  it('rechaza cursores malformados sin lanzar excepciones', () => {
    expect(decodeCursor('')).toBeNull()
    expect(decodeCursor('!!!no-base64!!!')).toBeNull()
    expect(decodeCursor(encodeCursor({ v: [], id: 'no-uuid' }))).toBeNull()
    expect(decodeCursor(btoa('esto no es json'))).toBeNull()
  })

  it('rechaza payloads con tipos inesperados', () => {
    const invalidValues = btoa(JSON.stringify({ v: [42], id: ID }))
    expect(decodeCursor(invalidValues)).toBeNull()
    const notArray = btoa(JSON.stringify({ v: 'x', id: ID }))
    expect(decodeCursor(notArray)).toBeNull()
    const tooMany = btoa(JSON.stringify({ v: Array(17).fill('x'), id: ID }))
    expect(decodeCursor(tooMany)).toBeNull()
  })
})
