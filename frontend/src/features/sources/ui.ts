import type { App } from 'vue'
import { _api } from '@iconify/vue'
import nuxtUi from '@nuxt/ui/vue-plugin'

export function installSourcesUi(app: App) {
  // The icon bundle is resolved by Vite. A missing glyph must never send a
  // user's IP or navigation context to the public Iconify service.
  _api.setFetch(async () => new Response(null, { status: 404 }))
  app.use(nuxtUi)
}
