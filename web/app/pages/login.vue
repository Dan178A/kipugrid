<script setup lang="ts">
import { useApi, toApiError } from '~/composables/useApi'
import type { SessionResponse } from '~/utils/types'

const email = ref('')
const password = ref('')
const errorMessage = ref('')
const submitting = ref(false)

const api = useApi()

async function submit() {
  if (submitting.value) return
  errorMessage.value = ''
  submitting.value = true
  try {
    const session = await api.post<SessionResponse>('/auth/login', {
      email: email.value.trim(),
      password: password.value,
    })
    const target = session.organizations[0]
    if (!target) {
      errorMessage.value = 'La cuenta no pertenece a ninguna organización.'
      return
    }
    await navigateTo(`/o/${target.slug}`, { replace: true })
  } catch (error) {
    errorMessage.value = toApiError(error).message
  } finally {
    submitting.value = false
  }
}
</script>

<template>
  <main class="flex min-h-screen items-center justify-center px-6 py-12">
    <section class="grid w-full max-w-5xl gap-10 lg:grid-cols-[1.1fr_1fr]">
      <div class="hidden flex-col justify-between rounded-3xl bg-stone-950 p-10 text-stone-100 lg:flex">
        <div>
          <p class="text-xs font-semibold tracking-[0.35em] text-amber-300">KIPUGRID</p>
          <h1 class="mt-6 text-4xl font-semibold leading-tight">
            Una cuadrícula.<br >
            Todas tus operaciones.
          </h1>
          <p class="mt-5 max-w-sm text-sm leading-relaxed text-stone-300">
            Catálogo en base de datos, aislamiento multi-cliente con Row-Level Security y captura
            rápida sin construir un CRUD por cada módulo.
          </p>
        </div>
        <ul class="mt-10 space-y-3 text-sm text-stone-300">
          <li>• Aislamiento forzado en PostgreSQL 17</li>
          <li>• Filtros y ordenamientos compilados por whitelist</li>
          <li>• Paginación keyset y estado de vista en la URL</li>
        </ul>
      </div>

      <form class="kipu-card p-8" @submit.prevent="submit">
        <p class="text-xs font-semibold tracking-[0.3em] text-stone-500">ACCESO</p>
        <h2 class="mt-3 text-2xl font-semibold text-stone-900">Entrar al workspace</h2>
        <p class="mt-2 text-sm text-stone-500">
          Usa una cuenta sembrada con <code class="rounded bg-stone-100 px-1">go run ./cmd/seed</code>.
        </p>

        <label class="mt-6 block text-sm font-medium text-stone-700" for="email">Correo</label>
        <input
          id="email"
          v-model="email"
          class="kipu-input mt-1"
          type="email"
          autocomplete="username"
          placeholder="ana@kipugrid.test"
          required
        >

        <label class="mt-4 block text-sm font-medium text-stone-700" for="password">Contraseña</label>
        <input
          id="password"
          v-model="password"
          class="kipu-input mt-1"
          type="password"
          autocomplete="current-password"
          required
        >

        <p v-if="errorMessage" class="mt-4 rounded-lg bg-red-50 px-3 py-2 text-sm text-red-700" role="alert">
          {{ errorMessage }}
        </p>

        <button class="kipu-button kipu-button-primary mt-6 w-full justify-center" type="submit" :disabled="submitting">
          {{ submitting ? 'Entrando…' : 'Entrar' }}
        </button>
      </form>
    </section>
  </main>
</template>
