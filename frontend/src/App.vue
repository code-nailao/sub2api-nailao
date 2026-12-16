<script setup lang="ts">
import UApp from '@nuxt/ui/components/App.vue'
import en from '@nuxt/ui/runtime/locale/en.js'
import zh from '@nuxt/ui/runtime/locale/zh_cn.js'
import { i18n } from '@/i18n'
import { RouterView, useRouter, useRoute } from 'vue-router'
import { computed, defineAsyncComponent, onMounted, onBeforeUnmount, watch } from 'vue'
import Toast from '@/components/common/Toast.vue'
import NavigationProgress from '@/components/common/NavigationProgress.vue'
import { applyDocumentTitle } from '@/router/documentTitle'
import { useAppStore, useAuthStore, useSubscriptionStore, useAnnouncementStore, useAdminComplianceStore, useAdminSettingsStore } from '@/stores'
import { getSetupStatus } from '@/api/setup'
import { updateFavicon } from '@/utils/branding'
import { FeatureFlags, isFeatureFlagEnabled } from '@/utils/featureFlags'
import { usePendingAdminPage } from '@/features/sources/console/usePendingAdminPage'
import { isConsoleLayoutRoute } from '@/features/sources/console/consoleShell'

const AppLayout = defineAsyncComponent(() => import('@/components/layout/AppLayout.vue'))
const AnnouncementPopup = defineAsyncComponent(() => import('@/components/common/AnnouncementPopup.vue'))
const AdminComplianceDialog = defineAsyncComponent(() => import('@/components/admin/AdminComplianceDialog.vue'))

const router = useRouter()
const route = useRoute()
const appStore = useAppStore()
const authStore = useAuthStore()
const subscriptionStore = useSubscriptionStore()
const announcementStore = useAnnouncementStore()
const adminComplianceStore = useAdminComplianceStore()
const adminSettingsStore = useAdminSettingsStore()
const identity = computed(() => authStore.isAuthenticated ? `${authStore.user?.id}:${authStore.user?.role}` : '')
const consoleRoute = computed(() => isConsoleLayoutRoute(route, authStore.isAuthenticated))
const showCompliance = computed(() => authStore.isAuthenticated && authStore.isAdmin && adminComplianceStore.shouldShow)
const showAnnouncement = computed(() => authStore.isAuthenticated && !!announcementStore.currentPopup)

// AnnouncementPopup locks the body. Public and standalone pages don't have
// the header bell that normally releases it when the popup is dismissed.
watch(showAnnouncement, (visible, _, onCleanup) => {
  if (!visible) return
  const overflow = document.body.style.overflow
  onCleanup(() => {
    if (document.body.style.overflow === 'hidden') document.body.style.overflow = overflow
  })
}, { immediate: true })

// Watch for site settings changes and update favicon/title
watch(
  () => appStore.siteLogo,
  (newLogo) => {
    if (newLogo) {
      updateFavicon(newLogo)
    }
  },
  { immediate: true }
)

watch(
  [
    () => route.fullPath,
    () => route.meta.title,
    () => route.meta.titleKey,
    () => appStore.siteName,
    () => appStore.cachedPublicSettings?.custom_menu_items,
    () => appStore.cachedPublicSettings?.subscription_enabled,
    () => appStore.cachedPublicSettings?.payment_balance_disabled,
    () => authStore.isAdmin,
    () => adminSettingsStore.customMenuItems,
  ],
  () => applyDocumentTitle(route),
  { deep: true }
)

// Watch for authentication state and manage subscription data + announcements
function onVisibilityChange() {
  if (document.visibilityState === 'visible' && authStore.isAuthenticated) {
    announcementStore.fetchAnnouncements()
  }
}

function onAdminComplianceRequired(event: Event) {
  if (!authStore.isAuthenticated || !authStore.isAdmin) return
  const detail = (event as CustomEvent<Record<string, string>>).detail || {}
  adminComplianceStore.requireAcknowledgement(detail)
}

// 订阅功能开关（opt-out）。关闭后不再预加载/轮询订阅接口；开关在登录后才到达时补启动，反向则清空。
const subscriptionFeatureEnabled = computed(() => isFeatureFlagEnabled(FeatureFlags.subscription))

function startSubscriptionSync() {
  subscriptionStore.fetchActiveSubscriptions().catch((error) => {
    console.error('Failed to preload subscriptions:', error)
  })
  subscriptionStore.startPolling()
}

watch(subscriptionFeatureEnabled, (enabled) => {
  if (!authStore.isAuthenticated) return
  if (enabled) {
    startSubscriptionSync()
  } else {
    subscriptionStore.clear()
  }
})

watch(identity, (current, previous, onCleanup) => {
  if (!current || previous) {
    subscriptionStore.clear()
    announcementStore.reset()
    adminComplianceStore.reset()
    if (previous) {
      adminSettingsStore.reset()
      appStore.sidebarScrollTop = 0
      appStore.setMobileOpen(false)
    }
  }
  if (!current) return

  // The initial admin navigation normally resolved this before App mounted.
  if (authStore.isAdmin && !adminComplianceStore.initialized && !adminComplianceStore.loading) {
    adminComplianceStore.fetchStatus().catch((error) => {
      console.error('Failed to fetch admin compliance status:', error)
    })
  }
  if (subscriptionFeatureEnabled.value) startSubscriptionSync()

  // Keep the delayed refresh scoped to the login that scheduled it.
  if (previous === '') {
    const timer = setTimeout(() => announcementStore.fetchAnnouncements(true), 3000)
    onCleanup(() => clearTimeout(timer))
  } else {
    announcementStore.fetchAnnouncements()
  }
  document.addEventListener('visibilitychange', onVisibilityChange)
  onCleanup(() => document.removeEventListener('visibilitychange', onVisibilityChange))
}, { immediate: true })

// Keep the gate outside both outlets. Logout must never briefly mount the
// protected page without its layout while the login route is resolving.
const unavailable = computed(() =>
  (route.meta.requiresAuth === true && !authStore.isAuthenticated) ||
  (route.meta.requiresAdmin === true && !authStore.isAdmin) ||
  (consoleRoute.value && authStore.isAdmin && !adminComplianceStore.initialized && adminComplianceStore.loading)
)
const pendingAdminPage = usePendingAdminPage(
  () => consoleRoute.value && authStore.isAdmin && !unavailable.value ? route.name ?? route.path : undefined,
  () => showCompliance.value
)

// Route change trigger (throttled by store)
const stopAnnouncementRefresh = router.afterEach(() => {
  if (authStore.isAuthenticated) {
    announcementStore.fetchAnnouncements()
  }
})

onBeforeUnmount(() => {
  stopAnnouncementRefresh()
  subscriptionStore.stopPolling()
  window.removeEventListener('admin-compliance-required', onAdminComplianceRequired)
})

onMounted(async () => {
  window.addEventListener('admin-compliance-required', onAdminComplianceRequired)

  // Check if setup is needed
  try {
    const status = await getSetupStatus()
    if (status.needs_setup && route.path !== '/setup') {
      router.replace('/setup')
      return
    }
  } catch {
    // If setup endpoint fails, assume normal mode and continue
  }

  // Load public settings into appStore (will be cached for other components)
  await appStore.fetchPublicSettings()

  // Re-resolve document title now that site settings are available
  applyDocumentTitle(route)
})
</script>

<template>
  <UApp :locale="i18n.global.locale.value === 'zh' ? zh : en" :toaster="null">
    <NavigationProgress />
    <div v-if="unavailable || pendingAdminPage" class="min-h-dvh bg-muted" aria-hidden="true" />
    <AppLayout v-else-if="consoleRoute" :key="identity" persistent>
      <RouterView />
    </AppLayout>
    <RouterView v-else />
    <Toast />
    <AnnouncementPopup v-if="showAnnouncement" />
    <AdminComplianceDialog v-if="showCompliance" />
  </UApp>
</template>
