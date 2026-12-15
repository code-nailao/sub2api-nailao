import { createMemoryHistory, createRouter } from 'vue-router'

/** Nuxt UI links and buttons use the same route injection as the Main shell. */
export function plazaRouter() {
  return createRouter({
    history: createMemoryHistory(),
    routes: ['/', '/model-plaza', '/login', '/dashboard', '/admin/dashboard'].map(path => ({
      path, component: { render: () => null }
    }))
  })
}
