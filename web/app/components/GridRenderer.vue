<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import type { CSSProperties } from 'vue'
import type { EntityDef, FieldDef, RowRecord } from '~/utils/types'
import { debounce } from '~/utils/debounce'
import type { DebouncedFunction } from '~/utils/debounce'
import { computeVirtualWindow } from '~/utils/virtual-window'

const props = withDefaults(
  defineProps<{
    entity: EntityDef
    rows: RowRecord[]
    columns?: string[]
    editable?: boolean
    loading?: boolean
  }>(),
  { columns: () => [], editable: false, loading: false },
)

const emit = defineEmits<{
  save: [rowId: string, key: string, value: unknown]
}>()

const ROW_HEIGHT = 44
const OVERSCAN = 6

const viewport = ref<HTMLElement | null>(null)
const scrollTop = ref(0)
const viewportHeight = ref(420)

const fields = computed<FieldDef[]>(() => {
  if (!props.columns.length) return props.entity.fields
  const allowed = new Set(props.columns)
  return props.entity.fields.filter((field) => allowed.has(field.key))
})

const gridStyle = computed<CSSProperties>(() => ({
  gridTemplateColumns: `repeat(${Math.max(1, fields.value.length)}, minmax(150px, 1fr))`,
}))

const virtual = computed(() =>
  computeVirtualWindow(props.rows.length, scrollTop.value, viewportHeight.value, ROW_HEIGHT, OVERSCAN),
)
const visibleRows = computed(() => props.rows.slice(virtual.value.start, virtual.value.end))

function measure() {
  if (viewport.value) viewportHeight.value = viewport.value.clientHeight || 420
}

onMounted(() => {
  measure()
  window.addEventListener('resize', measure)
})

const pendingSaves = new Map<string, DebouncedFunction<[string, string, unknown]>>()

function queueSave(rowId: string, key: string, value: unknown) {
  const id = `${rowId}:${key}`
  let debounced = pendingSaves.get(id)
  if (!debounced) {
    debounced = debounce((rid: string, fieldKey: string, next: unknown) => {
      emit('save', rid, fieldKey, next)
    }, 400)
    pendingSaves.set(id, debounced)
  }
  debounced(rowId, key, value)
}

onBeforeUnmount(() => {
  for (const debounced of pendingSaves.values()) debounced.cancel()
  pendingSaves.clear()
  window.removeEventListener('resize', measure)
})

function onScroll() {
  scrollTop.value = viewport.value?.scrollTop ?? 0
}

function rawValue(row: RowRecord, field: FieldDef): unknown {
  return row.payload[field.key]
}

function cellText(row: RowRecord, field: FieldDef): string {
  const value = rawValue(row, field)
  return value === null || value === undefined ? '' : String(value)
}

function isChecked(row: RowRecord, field: FieldDef): boolean {
  const value = rawValue(row, field)
  return value === true || value === 'true'
}

function onText(row: RowRecord, field: FieldDef, event: Event) {
  const value = (event.target as HTMLInputElement).value
  queueSave(row.id, field.key, value === '' ? null : value)
}

function onNumber(row: RowRecord, field: FieldDef, event: Event) {
  const raw = (event.target as HTMLInputElement).value
  if (raw === '') {
    queueSave(row.id, field.key, null)
    return
  }
  const parsed = Number(raw)
  if (Number.isFinite(parsed)) queueSave(row.id, field.key, parsed)
}

function onBoolean(row: RowRecord, field: FieldDef, event: Event) {
  queueSave(row.id, field.key, (event.target as HTMLInputElement).checked)
}
</script>

<template>
  <div class="overflow-hidden rounded-xl border border-stone-200 bg-white">
    <div class="grid border-b border-stone-200 bg-stone-100/80 text-xs font-semibold uppercase tracking-wide text-stone-500">
      <div class="grid" :style="gridStyle">
        <div v-for="field in fields" :key="field.key" class="truncate px-3 py-2">
          {{ field.label }}
        </div>
      </div>
    </div>

    <div ref="viewport" class="grid-viewport" :style="{ height: `${viewportHeight}px` }" @scroll="onScroll">
      <div :style="{ height: `${virtual.totalHeight}px`, position: 'relative' }">
        <div :style="{ position: 'absolute', top: `${virtual.offset}px`, left: '0', right: '0' }">
          <div
            v-for="row in visibleRows"
            :key="row.id"
            class="grid-row"
            :style="{ ...gridStyle, height: `${ROW_HEIGHT}px` }"
          >
            <div v-for="field in fields" :key="field.key" class="grid-cell">
              <input
                v-if="field.data_type === 'boolean'"
                type="checkbox"
                class="h-4 w-4 accent-amber-600"
                :checked="isChecked(row, field)"
                :disabled="!editable"
                :aria-label="field.label"
                @change="onBoolean(row, field, $event)"
              >

              <select
                v-else-if="field.data_type === 'enum'"
                :value="cellText(row, field)"
                :disabled="!editable"
                :aria-label="field.label"
                @change="onText(row, field, $event)"
              >
                <option value="">—</option>
                <option v-for="option in field.config?.options ?? []" :key="option" :value="option">
                  {{ option }}
                </option>
              </select>

              <input
                v-else-if="field.data_type === 'number'"
                type="number"
                step="any"
                :value="cellText(row, field)"
                :disabled="!editable"
                :aria-label="field.label"
                @input="onNumber(row, field, $event)"
              >

              <input
                v-else-if="field.data_type === 'date'"
                type="date"
                :value="cellText(row, field)"
                :disabled="!editable"
                :aria-label="field.label"
                @input="onText(row, field, $event)"
              >

              <input
                v-else
                type="text"
                :value="cellText(row, field)"
                :disabled="!editable"
                :aria-label="field.label"
                @input="onText(row, field, $event)"
              >
            </div>
          </div>
        </div>
      </div>
    </div>

    <div v-if="loading" class="border-t border-stone-100 px-4 py-3 text-sm text-stone-500">
      Cargando filas…
    </div>
    <div v-else-if="!rows.length" class="border-t border-stone-100 px-4 py-8 text-center text-sm text-stone-500">
      No hay filas para esta vista.
    </div>
    <div v-else class="border-t border-stone-100 px-4 py-2 text-xs text-stone-400">
      {{ rows.length }} fila(s) · edición en línea con guardado diferido
    </div>
  </div>
</template>
