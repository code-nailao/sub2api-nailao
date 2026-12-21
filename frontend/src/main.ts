import { createApp, watch } from 'vue'
import { installSourcesUi } from './features/sources/ui'
import { createPinia } from 'pinia'
import App from './App.vue'
import router from './router'
import { recoverPreloadError, trackPreloadError } from './router/assetRecovery'
import { applyDocumentTitle } from './router/documentTitle'
import i18n, { initI18n } from './i18n'
import { useAppStore } from '@/stores/app'
import { useAuthStore } from '@/stores/auth'
import { bindAccountAppearance } from '@/features/sources/accountAppearance'
import { updateFavicon } from '@/utils/branding'
import { isIOSDevice } from '@/utils/device'
import './style.css'
import './features/sources/brand.css'
import { appearance } from '@/features/sources/useAppearance'

function initIOSViewportZoomFix() {
  // iOS Safari 在输入框字号小于 16px 时聚焦会自动放大页面，且失焦后不会恢复。
  // 限制 maximum-scale 可阻止该行为；iOS 10+ 用户仍可双指手动缩放，不影响可访问性。
  // 仅在 iOS 设备上注入，避免影响 Android Chrome 的手动缩放能力。
  if (!isIOSDevice()) return

  const viewport = document.querySelector('meta[name="viewport"]')
  if (!viewport) return

  const content = viewport.getAttribute('content') || ''
  if (/maximum-scale/i.test(content)) return
  viewport.setAttribute('content', `${content}, maximum-scale=1.0`)
}

async function bootstrap() {
  // Apply theme class globally before app mount to keep all routes consistent.
  const theme = appearance()
  initIOSViewportZoomFix()
  window.addEventListener('vite:preloadError', trackPreloadError)

  const app = createApp(App)
  const pinia = createPinia()
  app.use(pinia)

  // Initialize settings from injected config BEFORE mounting (prevents flash)
  // This must happen after pinia is installed but before router and i18n
  const appStore = useAppStore()
  appStore.initFromInjectedConfig()
  if (appStore.cachedPublicSettings) theme.configure(appStore.cachedPublicSettings)

  // Set document title immediately after config is loaded
  if (appStore.siteName && appStore.siteName !== 'Sub2API') {
    document.title = `${appStore.siteName} - AI API Gateway`
  }
  updateFavicon(appStore.siteLogo)

  // Start the base dictionary and the initial route in the same turn.
  const localeReady = initI18n()

  app.use(router)
  app.use(i18n)
  installSourcesUi(app)

  await Promise.all([localeReady, router.isReady()])
  // A fast navigation may have resolved the fallback title before the messages.
  applyDocumentTitle(router.currentRoute.value)
  const auth = useAuthStore()
  const stopPreference = watch(() => auth.user?.id, id => appStore.restoreSidebarPreference(id), { immediate: true })
  const stopAppearance = bindAccountAppearance(auth, appStore)
  if (import.meta.hot) import.meta.hot.dispose(() => {
    window.removeEventListener('vite:preloadError', trackPreloadError)
    stopPreference()
    stopAppearance()
  })
  app.mount('#app')
}

bootstrap().catch(error => {
  if (!recoverPreloadError(error)) throw error
})
