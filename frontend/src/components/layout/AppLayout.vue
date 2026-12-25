<template>
  <slot v-if="nested" />
  <div
    v-else
    v-bind="page?.attrs"
    :class="layoutMode ? [
      'bg-gray-50 dark:bg-dark-950',
      layoutMode === 'default' ? 'min-h-screen' : 'h-dvh overflow-hidden',
      {
        'sources-console': consoleEnabled,
        'admin-shell': isAdmin && showNavigation
      }
    ] : 'contents'"
  >
    <!-- Background Decoration -->
    <div v-if="layoutMode" class="pointer-events-none fixed inset-0 bg-mesh-gradient"></div>

    <!-- Sidebar -->
    <AppSidebar v-if="showNavigation" />

    <!-- Main Content Area -->
    <div
      :class="layoutMode ? [
        'relative transition-all duration-300',
        layoutMode === 'default' ? 'min-h-screen' : 'h-full',
        showNavigation && (sidebarCollapsed ? 'lg:ml-[72px]' : 'lg:ml-64')
      ] : 'contents'"
    >
      <!-- Header -->
      <AppHeader v-if="showNavigation" :hide-page-title="layoutMode === 'studio'" />

      <!-- Main Content -->
      <main :class="mainClass">
        <OperationsTabs v-if="$route?.meta?.accountOperations" />
        <slot />
      </main>
    </div>
  </div>
</template>

<script setup lang="ts">
import '@/styles/onboarding.css'
import '@/features/sources/console/console.css'
import { computed, inject, onBeforeUnmount, onMounted, provide, shallowRef, useAttrs } from 'vue'
import { useAppStore } from '@/stores'
import { adminAPI } from '@/api'
import { adminOverviewKey } from '@/features/sources/console/adminMetrics'
import { consolePageKey, type ConsoleMode, type ConsolePage } from '@/features/sources/console/consoleShell'
import { provideSettingsReader } from '@/features/sources/console/settingsRead'
import { useConsoleCorners } from '@/features/sources/console/useConsoleCorners'
import { useAuthStore } from '@/stores/auth'
import { useOnboardingTour } from '@/composables/useOnboardingTour'
import { useOnboardingStore } from '@/stores/onboarding'
import OperationsTabs from '@/features/sources/operations/OperationsTabs.vue'
import AppSidebar from './AppSidebar.vue'
import AppHeader from './AppHeader.vue'

defineOptions({ inheritAttrs: false })
const props = withDefaults(defineProps<{ mode?: ConsoleMode; persistent?: boolean }>(), { mode: 'default' })
const host = inject(consolePageKey, null)
const nested = host !== null
const localPage: ConsolePage = {
  get mode() { return props.mode },
  attrs: useAttrs(),
  overview: inject(adminOverviewKey, undefined),
}
const page = shallowRef<ConsolePage | undefined>(props.persistent ? undefined : localPage)
const layoutMode = computed(() => page.value?.mode)
const showNavigation = computed(() => !!layoutMode.value && layoutMode.value !== 'studio-standalone')
const mainClass = computed(() => {
  switch (layoutMode.value) {
    case 'default': return 'p-4 md:p-6 lg:p-8'
    case 'studio': return 'h-[calc(100dvh-64px)] overflow-hidden'
    case 'studio-standalone': return 'h-full overflow-hidden'
    default: return 'contents'
  }
})

const appStore = useAppStore()
const authStore = useAuthStore()
const sidebarCollapsed = computed(() => appStore.sidebarCollapsed)
const isAdmin = computed(() => authStore.user?.role === 'admin')
const consoleEnabled = computed(() => showNavigation.value && (isAdmin.value || !appStore.backendModeEnabled))

let replayTour: (() => void) | undefined
if (host) {
  // Pages without a layout (e.g. fullscreen monitoring) keep the same outlet,
  // but never mount the sidebar. Replacing one page with another is batched.
  host.value = localPage
  onBeforeUnmount(() => {
    if (host.value === localPage) host.value = undefined
  })
} else {
  if (props.persistent) {
    provide(consolePageKey, page)
    if (isAdmin.value) provideSettingsReader(adminAPI.settings.getSettings)
  }
  useConsoleCorners(consoleEnabled)

  const onboardingStore = useOnboardingStore()
  const tour = useOnboardingTour({
    storageKey: isAdmin.value ? 'admin_guide' : 'user_guide',
    get autoStart() { return layoutMode.value === 'default' }
  })
  replayTour = tour.replayTour
  onMounted(() => onboardingStore.setReplayCallback(tour.replayTour))
  onBeforeUnmount(() => {
    onboardingStore.getDriverInstance()?.destroy()
    onboardingStore.setReplayCallback(null)
  })
}

defineExpose({ replayTour })
</script>
