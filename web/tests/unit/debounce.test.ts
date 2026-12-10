import { afterEach, describe, expect, it, vi } from 'vitest'
import { debounce } from '../../app/utils/debounce'

describe('debounce', () => {
  afterEach(() => {
    vi.useRealTimers()
  })

  it('solo invoca la última llamada tras el periodo de calma', () => {
    vi.useFakeTimers()
    const calls: string[] = []
    const fn = debounce((value: string) => calls.push(value), 300)
    fn('a')
    fn('b')
    fn('c')
    expect(calls).toEqual([])
    vi.advanceTimersByTime(299)
    expect(calls).toEqual([])
    vi.advanceTimersByTime(1)
    expect(calls).toEqual(['c'])
  })

  it('cancel evita la llamada pendiente', () => {
    vi.useFakeTimers()
    const fn = vi.fn()
    const debounced = debounce(fn, 100)
    debounced()
    debounced.cancel()
    vi.advanceTimersByTime(500)
    expect(fn).not.toHaveBeenCalled()
    expect(debounced.pending()).toBe(false)
  })

  it('flush ejecuta de inmediato la llamada pendiente', () => {
    vi.useFakeTimers()
    const fn = vi.fn()
    const debounced = debounce(fn, 100)
    debounced('valor')
    expect(debounced.pending()).toBe(true)
    debounced.flush()
    expect(fn).toHaveBeenCalledWith('valor')
    vi.advanceTimersByTime(500)
    expect(fn).toHaveBeenCalledTimes(1)
  })
})
