import tailwindcss from '@tailwindcss/vite'

export default defineNuxtConfig({
  compatibilityDate: '2026-01-01',
  // Aplicación de panel autenticado: se renderiza en cliente para que la cookie de
  // sesión y el estado de la URL vivan en el navegador.
  ssr: false,
  devtools: { enabled: false },
  modules: ['@nuxt/eslint'],
  css: ['~/assets/css/main.css'],
  vite: {
    plugins: [tailwindcss()],
  },
  runtimeConfig: {
    public: {
      apiBase: process.env.NUXT_PUBLIC_API_BASE || 'http://127.0.0.1:8183/api/v1',
    },
  },
  typescript: {
    strict: true,
  },
  app: {
    head: {
      title: 'KipuGrid',
      htmlAttrs: { lang: 'es' },
      meta: [
        { charset: 'utf-8' },
        { name: 'viewport', content: 'width=device-width, initial-scale=1' },
        { name: 'description', content: 'Workspace operativo multi-tenant guiado por catálogo.' },
      ],
    },
  },
})
