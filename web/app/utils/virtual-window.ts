export interface VirtualWindow {
  start: number
  end: number
  offset: number
  totalHeight: number
}

/**
 * Calcula la ventana de filas visibles para un grid virtualizado de altura fija.
 * El resultado incluye un margen de filas extra (overscan) para que el scroll no
 * muestre huecos.
 */
export function computeVirtualWindow(
  rowCount: number,
  scrollTop: number,
  viewportHeight: number,
  rowHeight: number,
  overscan = 6,
): VirtualWindow {
  const safeRowHeight = Math.max(1, rowHeight)
  const safeTotal = Math.max(0, rowCount)
  const top = Math.max(0, scrollTop)
  const height = Math.max(0, viewportHeight)
  const start = Math.min(safeTotal, Math.max(0, Math.floor(top / safeRowHeight) - overscan))
  const end = Math.min(safeTotal, Math.max(start, Math.ceil((top + height) / safeRowHeight) + overscan))
  return {
    start,
    end,
    offset: start * safeRowHeight,
    totalHeight: safeTotal * safeRowHeight,
  }
}
