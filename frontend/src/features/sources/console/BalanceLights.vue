<script lang="ts">
import { ref, watch } from 'vue'
import { createSharedComposable, useDocumentVisibility, useIntersectionObserver } from '@vueuse/core'

type Placement = 'sidebar' | 'wallet'

function isSiteEntry() {
  const navigation = performance.getEntriesByType?.('navigation')[0] as PerformanceNavigationTiming | undefined
  if (navigation && navigation.type !== 'navigate') return false
  return !document.referrer || new URL(document.referrer).origin !== location.origin
}

// Layouts remount on route changes. Keep only the pending light for each
// placement. A closed mobile drawer must not consume the wallet's welcome.
const initial = typeof document !== 'undefined' && isSiteEntry()
const pending = { sidebar: initial, wallet: initial }
const useBalanceTab = createSharedComposable(() => {
  const visibility = useDocumentVisibility()
  watch(visibility, state => {
    if (state === 'hidden') pending.sidebar = pending.wallet = true
  }, { immediate: true, flush: 'sync' })
  return visibility
})
</script>

<script setup lang="ts">
const props = defineProps<{ placement: Placement; pressed?: boolean }>()
const visibility = useBalanceTab()
const halo = ref<HTMLElement>()
const welcome = ref(false)
const start = performance.now()
const breathDelay = `${-start}ms`
// The quiet rim breathes in sync. Offset just the moving highlights.
const orbitDelay = `${-start - (props.placement === 'wallet' ? 1500 : 0)}ms`

watch([visibility, () => props.pressed], ([state, pressed], _, onCleanup) => {
  welcome.value = false
  if (state !== 'visible' || !pending[props.placement]) return
  if (pressed || window.matchMedia('(prefers-reduced-motion: reduce)').matches) {
    pending[props.placement] = false
    return
  }
  const { stop } = useIntersectionObserver(halo, entries => {
    if (!entries.some(entry => entry.isIntersecting && entry.intersectionRatio >= .75)) return
    stop()
    if (document.hidden || !pending[props.placement]) return
    pending[props.placement] = false
    welcome.value = true
  }, { threshold: .75 })
  onCleanup(stop)
}, { immediate: true })
</script>

<template>
  <span ref="halo" class="balance-halo" aria-hidden="true" :style="{ '--breath-delay': breathDelay }" />
  <span v-if="welcome" class="balance-welcome" aria-hidden="true"
    @animationend="welcome = false" @animationcancel="welcome = false" />
  <span class="balance-trail" aria-hidden="true" :style="{ '--orbit-delay': orbitDelay }" />
</template>
