export interface ApiRequestOptions {
  method?: 'GET' | 'POST' | 'PATCH' | 'DELETE'
  body?: unknown
  query?: Record<string, string | number | boolean | undefined>
}

export interface ApiError extends Error {
  status: number
  code: string
}

export function toApiError(error: unknown): ApiError {
  const candidate = error as {
    status?: number
    statusCode?: number
    data?: { error?: { code?: string; message?: string } }
    message?: string
  }
  const status = candidate.statusCode ?? candidate.status ?? 0
  const code = candidate.data?.error?.code ?? 'network_error'
  const message =
    candidate.data?.error?.message ?? candidate.message ?? 'No se pudo contactar con la API.'
  return Object.assign(new Error(message), { status, code })
}

/**
 * Cliente de la API v1. Adjunta la cookie de sesión en cada petición y normaliza
 * los errores para que las vistas puedan mostrar mensajes útiles.
 */
export function useApi() {
  const config = useRuntimeConfig()
  const baseURL = config.public.apiBase

  async function request<T>(path: string, options: ApiRequestOptions = {}): Promise<T> {
    try {
      return await $fetch<T>(path, {
        baseURL,
        credentials: 'include',
        method: options.method ?? 'GET',
        body: options.body as Record<string, unknown> | undefined,
        query: options.query,
      })
    } catch (error) {
      throw toApiError(error)
    }
  }

  return {
    get: <T>(path: string, query?: ApiRequestOptions['query']) => request<T>(path, { query }),
    post: <T>(path: string, body?: unknown) => request<T>(path, { method: 'POST', body }),
    patch: <T>(path: string, body?: unknown) => request<T>(path, { method: 'PATCH', body }),
  }
}
