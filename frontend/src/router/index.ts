import { createRouter, createWebHistory } from 'vue-router'
import { ensureRouteLocale } from '@/i18n/scopes'
import { installNavigationGuards } from './guards'
import { routes } from './records'

const router = createRouter({
  history: createWebHistory(import.meta.env.BASE_URL),
  routes,
  scrollBehavior(to, from, savedPosition) {
    if (!savedPosition && String(from.name).startsWith('AdminAccountOps') && String(to.name).startsWith('AdminAccountOps')) return false
    // Changing the invoice settings tab keeps the existing page and its forms.
    if (!savedPosition && to.name === 'AdminInvoiceSettings' && from.name === to.name) return false
    // Do not inherit the document's smooth scrolling across page changes.
    return { ...(savedPosition ?? { top: 0 }), behavior: 'instant' }
  }
})

installNavigationGuards(router, ensureRouteLocale)

export default router
