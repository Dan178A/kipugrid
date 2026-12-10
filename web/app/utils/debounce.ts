export interface DebouncedFunction<Args extends unknown[]> {
  (...args: Args): void
  cancel(): void
  flush(): void
  pending(): boolean
}

/**
 * Debounce mínimo con cancelación y flush. Se usa para edición inline: cada célula
 * programa un PATCH y solo se envía el último valor tras el periodo de calma.
 */
export function debounce<Args extends unknown[]>(
  callback: (...args: Args) => void,
  waitMs: number,
): DebouncedFunction<Args> {
  let timer: ReturnType<typeof setTimeout> | null = null
  let lastArgs: Args | null = null

  const invoke = () => {
    timer = null
    const args = lastArgs
    lastArgs = null
    if (args) callback(...args)
  }

  const debounced = ((...args: Args) => {
    lastArgs = args
    if (timer) clearTimeout(timer)
    timer = setTimeout(invoke, Math.max(0, waitMs))
  }) as DebouncedFunction<Args>

  debounced.cancel = () => {
    if (timer) clearTimeout(timer)
    timer = null
    lastArgs = null
  }

  debounced.flush = () => {
    if (!timer) return
    clearTimeout(timer)
    invoke()
  }

  debounced.pending = () => timer !== null

  return debounced
}
