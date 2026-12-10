import { describe, expect, it } from 'vitest'
import { computeVirtualWindow } from '../../app/utils/virtual-window'

describe('computeVirtualWindow', () => {
  it('calcula la ventana visible con overscan', () => {
    const result = computeVirtualWindow(1000, 400, 200, 40, 2)
    expect(result.start).toBe(8) // 400/40 - 2
    expect(result.end).toBe(17) // (400+200)/40 + 2 redondeado hacia arriba
    expect(result.offset).toBe(320)
    expect(result.totalHeight).toBe(40000)
  })

  it('se limita a los extremos', () => {
    expect(computeVirtualWindow(5, 0, 100, 40, 0)).toMatchObject({ start: 0, end: 3 })
    expect(computeVirtualWindow(5, 10000, 100, 40, 6)).toMatchObject({ start: 5, end: 5 })
    expect(computeVirtualWindow(0, 10, 10, 40, 6)).toMatchObject({ start: 0, end: 0, totalHeight: 0 })
  })
})
