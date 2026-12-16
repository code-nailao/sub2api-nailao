import { createRouter, createWebHistory } from 'vue-router'
import { ensureRouteLocale } from '@/i18n/scopes'
import { installNavigationGuards } from './guards'
import { routes } from './records'

const router = createRouter({
  history: createWebHistory(import.meta.env.BASE_URL),
  routes,
  scrollBehavior(_to, _from, savedPosition) {
    // Do not inherit the document's smooth scrolling across page changes.
    return { ...(savedPosition ?? { top: 0 }), behavior: 'instant' }
  }
})

installNavigationGuards(router, ensureRouteLocale)

export default router
