<script setup lang="ts">
import { computed, ref, watch, watchEffect } from 'vue'
import { useMutation, useQuery, useQueryClient } from '@tanstack/vue-query'
import type { ApiError } from '~/composables/useApi'
import { useApi } from '~/composables/useApi'
import type {
  CatalogResponse,
  EntityDef,
  RowRecord,
  RowsResponse,
  SessionResponse,
  ViewDef,
} from '~/utils/types'
import {
  buildViewQuery,
  canEdit,
  parseViewState,
  withViewChange,
} from '~/utils/view-state'
import type { ViewState } from '~/utils/view-state'

const route = useRoute()
const router = useRouter()
const api = useApi()
const queryClient = useQueryClient()
const orgSlug = computed(() => String(route.params.orgSlug ?? ''))

const state = computed<ViewState>(() => parseViewState(route.query as Record<string, unknown>))
const filterDraft = ref('')
const notice = ref('')

watch(
  () => state.value.filter,
  (value) => {
    filterDraft.value = value
  },
  { immediate: true },
)

const sessionQuery = useQuery({
  queryKey: ['session'],
  queryFn: () => api.get<SessionResponse>('/auth/me'),
})

const catalogQuery = useQuery({
  queryKey: computed(() => ['catalog', orgSlug.value]),
  queryFn: () => api.get<CatalogResponse>(`/orgs/${orgSlug.value}/catalog`),
  enabled: computed(() => orgSlug.value.length > 0),
})

const catalog = computed(() => catalogQuery.data.value)
const entities = computed<EntityDef[]>(() => catalog.value?.entities ?? [])
const selectedEntity = computed<EntityDef | null>(() => {
  const items = entities.value
  return items.find((entity) => entity.slug === state.value.entity) ?? items[0] ?? null
})
const selectedView = computed<ViewDef | null>(() => {
  const entity = selectedEntity.value
  if (!entity) return null
  return entity.views.find((view) => view.name === state.value.view || view.id === state.value.view) ?? entity.views[0] ?? null
})
const editable = computed(() => canEdit(catalog.value?.org.role ?? ''))

const rowsQuery = useQuery({
  queryKey: computed(() => [
    'rows',
    orgSlug.value,
    selectedEntity.value?.slug ?? '',
    state.value.cursor,
    state.value.sort,
    state.value.filter,
  ]),
  queryFn: () =>
    api.get<RowsResponse>(
      `/orgs/${orgSlug.value}/entities/${selectedEntity.value?.slug ?? ''}/rows`,
      {
        limit: 100,
        cursor: state.value.cursor || undefined,
        sort: state.value.sort || undefined,
        filter: state.value.filter || undefined,
      },
    ),
  enabled: computed(() => Boolean(selectedEntity.value)),
})

const rows = computed<RowRecord[]>(() => rowsQuery.data.value?.rows ?? [])

// Mantiene la URL sincronizada con la entidad y la vista efectivas.
watchEffect(() => {
  const entity = selectedEntity.value
  if (!entity) return
  const changes: Partial<ViewState> = {}
  if (state.value.entity !== entity.slug) changes.entity = entity.slug
  const view = selectedView.value
  if (view && state.value.view !== view.name) changes.view = view.name
  if (Object.keys(changes).length > 0) setState(changes)
})

function setState(changes: Partial<ViewState>) {
  const next = withViewChange(state.value, changes)
  void router.replace({ query: buildViewQuery(next) })
}

function selectEntity(entity: EntityDef) {
  setState({ entity: entity.slug, view: '', sort: '-created_at', filter: '' })
}

function selectView(event: Event) {
  setState({ view: (event.target as HTMLSelectElement).value })
}

function changeSort(event: Event) {
  setState({ sort: (event.target as HTMLSelectElement).value })
}

function applyFilter() {
  setState({ filter: filterDraft.value.trim() })
}

function clearFilter() {
  filterDraft.value = ''
  setState({ filter: '' })
}

function toggleCapture() {
  setState({ capture: !state.value.capture })
}

function nextPage() {
  const cursor = rowsQuery.data.value?.next_cursor
  if (cursor) setState({ cursor })
}

function firstPage() {
  setState({ cursor: '' })
}

const sortOptions = computed(() => {
  const options = [
    { value: '-created_at', label: 'Más recientes' },
    { value: 'created_at', label: 'Más antiguos' },
  ]
  for (const field of selectedEntity.value?.fields ?? []) {
    options.push({ value: field.key, label: `${field.label} ↑` })
    options.push({ value: `-${field.key}`, label: `${field.label} ↓` })
  }
  return options
})

const saveMutation = useMutation({
  mutationFn: (change: { rowId: string; key: string; value: unknown }) =>
    api.patch<{ row: RowRecord }>(
      `/orgs/${orgSlug.value}/entities/${selectedEntity.value?.slug ?? ''}/rows/${change.rowId}`,
      { payload: { [change.key]: change.value } },
    ),
  onSuccess: () => {
    void queryClient.invalidateQueries({ queryKey: ['rows'] })
  },
  onError: (error) => {
    notice.value = `No se pudo guardar: ${(error as unknown as ApiError).message}`
  },
})

function saveCell(rowId: string, key: string, value: unknown) {
  notice.value = ''
  saveMutation.mutate({ rowId, key, value })
}

const draft = ref<Record<string, unknown>>({})
const createMutation = useMutation({
  mutationFn: (payload: Record<string, unknown>) =>
    api.post<{ row: RowRecord }>(
      `/orgs/${orgSlug.value}/entities/${selectedEntity.value?.slug ?? ''}/rows`,
      { payload },
    ),
  onSuccess: () => {
    draft.value = {}
    notice.value = 'Fila creada.'
    void queryClient.invalidateQueries({ queryKey: ['rows'] })
  },
  onError: (error) => {
    notice.value = `No se pudo crear: ${(error as unknown as ApiError).message}`
  },
})

function createRow(payload: Record<string, unknown>) {
  notice.value = ''
  createMutation.mutate(payload)
}

async function logout() {
  try {
    await api.post('/auth/logout')
  } finally {
    queryClient.clear()
    await navigateTo('/login', { replace: true })
  }
}

watch(
  [() => sessionQuery.error.value, () => catalogQuery.error.value, () => rowsQuery.error.value],
  (errors) => {
    for (const error of errors) {
      if ((error as ApiError | null)?.status === 401) {
        void navigateTo('/login', { replace: true })
        return
      }
    }
  },
)

const pageError = computed(() => {
  const error = catalogQuery.error.value ?? rowsQuery.error.value
  return error ? (error as ApiError).message : ''
})
</script>

<template>
  <main class="mx-auto flex min-h-screen max-w-[1500px] flex-col gap-5 px-4 py-6 lg:px-8">
    <header class="flex flex-wrap items-center justify-between gap-4">
      <div>
        <p class="text-[0.65rem] font-semibold tracking-[0.35em] text-stone-500">KIPUGRID</p>
        <h1 class="mt-1 text-2xl font-semibold text-stone-900">
          {{ catalog?.org.name ?? 'Workspace' }}
        </h1>
        <p class="text-sm text-stone-500">
          {{ sessionQuery.data.value?.user.display_name || sessionQuery.data.value?.user.email || 'Sesión activa' }}
          <span v-if="catalog" class="ml-2 rounded-full bg-stone-200 px-2 py-0.5 text-xs font-medium text-stone-700">
            {{ catalog.org.role }}
          </span>
        </p>
      </div>
      <div class="flex items-center gap-2">
        <button class="kipu-button" type="button" @click="logout">Salir</button>
      </div>
    </header>

    <p v-if="pageError" class="rounded-xl bg-red-50 px-4 py-3 text-sm text-red-800" role="alert">
      {{ pageError }}
    </p>
    <p v-if="notice" class="rounded-xl bg-amber-50 px-4 py-3 text-sm text-amber-900" role="status">
      {{ notice }}
    </p>

    <section v-if="catalogQuery.isPending.value" class="kipu-card p-8 text-sm text-stone-500">
      Cargando catálogo…
    </section>

    <template v-else-if="catalog">
      <nav class="flex flex-wrap gap-2">
        <button
          v-for="entity in entities"
          :key="entity.id"
          type="button"
          class="kipu-button"
          :class="selectedEntity?.id === entity.id ? 'kipu-button-primary' : ''"
          @click="selectEntity(entity)"
        >
          {{ entity.label }}
        </button>
      </nav>

      <section v-if="selectedEntity" class="kipu-card flex flex-col gap-4 p-4 lg:p-5">
        <div class="flex flex-wrap items-end gap-3">
          <label class="flex min-w-[13rem] flex-col gap-1 text-xs font-semibold uppercase tracking-wide text-stone-500">
            Vista
            <select class="kipu-input" :value="selectedView?.name ?? ''" @change="selectView">
              <option v-for="view in selectedEntity.views" :key="view.id" :value="view.name">
                {{ view.name }} ({{ view.kind }})
              </option>
              <option v-if="!selectedEntity.views.length" value="">Sin vistas</option>
            </select>
          </label>

          <label class="flex min-w-[13rem] flex-col gap-1 text-xs font-semibold uppercase tracking-wide text-stone-500">
            Orden
            <select class="kipu-input" :value="state.sort" @change="changeSort">
              <option v-for="option in sortOptions" :key="option.value" :value="option.value">
                {{ option.label }}
              </option>
            </select>
          </label>

          <label class="flex flex-1 flex-col gap-1 text-xs font-semibold uppercase tracking-wide text-stone-500">
            Filtro
            <input
              v-model="filterDraft"
              class="kipu-input"
              placeholder="estado:eq:abierto,edad:gt:30"
              @keyup.enter="applyFilter"
            >
          </label>

          <button class="kipu-button" type="button" @click="applyFilter">Aplicar</button>
          <button v-if="state.filter" class="kipu-button" type="button" @click="clearFilter">Limpiar</button>
          <button
            v-if="editable"
            class="kipu-button"
            :class="state.capture ? 'kipu-button-primary' : ''"
            type="button"
            @click="toggleCapture"
          >
            {{ state.capture ? 'Cerrar captura' : 'Modo captura' }}
          </button>
          <button class="kipu-button" type="button" :disabled="rowsQuery.isFetching.value" @click="rowsQuery.refetch()">
            Actualizar
          </button>
        </div>

        <div v-if="state.capture && editable" class="rounded-xl border border-amber-200 bg-amber-50/60 p-4">
          <h2 class="text-sm font-semibold text-stone-800">Captura rápida</h2>
          <p class="mb-3 text-xs text-stone-500">
            El formulario se genera desde el catálogo y valida los tipos antes de enviar.
          </p>
          <FormRenderer
            :fields="selectedEntity.fields"
            :model-value="draft"
            :submitting="createMutation.isPending.value"
            submit-label="Crear fila"
            @update:model-value="draft = $event"
            @submit="createRow"
          />
        </div>

        <GridRenderer
          :entity="selectedEntity"
          :rows="rows"
          :columns="selectedView?.config.columns ?? []"
          :editable="editable"
          :loading="rowsQuery.isPending.value"
          @save="saveCell"
        />

        <div class="flex flex-wrap items-center justify-between gap-2 text-xs text-stone-500">
          <span>
            Cursor:
            <code class="rounded bg-stone-100 px-1">{{ state.cursor || 'inicio' }}</code>
          </span>
          <div class="flex gap-2">
            <button class="kipu-button" type="button" :disabled="!state.cursor" @click="firstPage">
              Primera página
            </button>
            <button class="kipu-button" type="button" :disabled="!rowsQuery.data.value?.next_cursor" @click="nextPage">
              Siguiente
            </button>
          </div>
        </div>
      </section>

      <section v-else class="kipu-card p-8 text-sm text-stone-500">
        Esta organización todavía no tiene entidades. Crea una desde el endpoint de estudio.
      </section>
    </template>
  </main>
</template>
