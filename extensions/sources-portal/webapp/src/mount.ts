import { createApp, h, type Component } from 'vue'
import { _api } from '@iconify/vue'
import nuxtUi from '@nuxt/ui/vue-plugin'
import UApp from '@nuxt/ui/components/App.vue'
import zh from '@nuxt/ui/runtime/locale/zh_cn.js'

export function mountPortal(component: Component) {
  _api.setFetch(async () => new Response(null, { status: 404 }))
  const app = createApp({
    setup: () => () => h(UApp, { locale: zh, toaster: null }, () => h(component)),
  })
  app.use(nuxtUi)
  app.mount('#app')
}
