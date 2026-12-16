import { createApp } from 'vue'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import common from '@/i18n/locales/zh/common'
import { installSourcesUi } from '@/features/sources/ui'
import '@/style.css'
import '@/features/sources/brand.css'
import '@/features/sources/console/console.css'
import Gallery from './Gallery.vue'

// A separate build, not a route or an authentication bypass in Main. Only the
// component adapters need a router context; this page never calls an API.
const app = createApp(Gallery)
app.use(createRouter({ history: createMemoryHistory(), routes: [{ path: '/', component: Gallery }] }))
app.use(createI18n({ legacy: false, locale: 'zh', messages: { zh: common } }))
installSourcesUi(app)
app.mount('#app')
