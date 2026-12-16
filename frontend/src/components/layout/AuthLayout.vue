<template>
  <main class="auth-shell" :style="panelStyle">
    <div class="auth-content">
      <div class="auth-identity" :aria-busy="!settingsLoaded">
        <template v-if="settingsLoaded">
          <img :src="siteLogo || '/logo.svg'" alt="" width="44" height="44" class="auth-logo" />
          <div class="min-w-0">
            <h1 class="text-xl font-semibold tracking-tight text-highlighted">{{ siteName }}</h1>
            <p class="mt-0.5 text-[13px] leading-5 text-muted">{{ siteSubtitle }}</p>
          </div>
        </template>
        <template v-else>
          <USkeleton class="size-11 rounded-lg" />
          <div aria-hidden="true">
            <USkeleton class="h-5 w-24" />
            <USkeleton class="mt-2 h-3 w-32" />
          </div>
        </template>
      </div>

      <UCard class="auth-card" :ui="{ body: 'px-6 py-7 sm:p-8' }">
        <slot />
      </UCard>
      <div v-if="$slots.footer" class="mt-6 min-h-5 text-center text-sm"><slot name="footer" /></div>
      <footer class="mt-8 text-center text-xs text-muted">
        &copy; {{ currentYear }} {{ siteName }}. All rights reserved.
      </footer>
    </div>
  </main>
</template>

<script setup lang="ts">
import { computed, onMounted } from 'vue'
import UCard from '@nuxt/ui/components/Card.vue'
import USkeleton from '@nuxt/ui/components/Skeleton.vue'
import { consoleCornerSizes } from '@/features/sources/console/cornerRadius'
import { useAppStore } from '@/stores'
import { sanitizeUrl } from '@/utils/url'

const appStore = useAppStore()

const siteName = computed(() => appStore.siteName || 'Sub2API')
const siteLogo = computed(() => sanitizeUrl(appStore.siteLogo || '', { allowRelative: true, allowDataUrl: true }))
const siteSubtitle = computed(() => appStore.cachedPublicSettings?.site_subtitle || 'Subscription to API Conversion Platform')
const panelStyle = computed(() => {
  const { card, control } = consoleCornerSizes(appStore.cachedPublicSettings?.console_corner_radius)
  return { '--su-panel-radius': card + 'px', '--su-control-radius': control + 'px' }
})
const settingsLoaded = computed(() => appStore.publicSettingsLoaded)

const currentYear = computed(() => new Date().getFullYear())

onMounted(() => {
  appStore.fetchPublicSettings()
})
</script>

<style scoped>
.auth-shell {
  position: relative;
  isolation: isolate;
  display: grid;
  min-height: 100vh;
  min-height: 100dvh;
  place-items: center;
  padding: clamp(24px, 6vh, 60px) 16px;
  background: var(--console-page);
  color: var(--console-text);
}
.auth-shell::before {
  content: '';
  position: absolute;
  z-index: -1;
  inset: 0;
  background: radial-gradient(circle, color-mix(in srgb, var(--console-muted) 18%, transparent) .8px, transparent 1px) center / 19px 19px;
  mask-image: radial-gradient(ellipse at 50% 40%, #000, transparent 72%);
}
.auth-content { width: min(100%, 28rem); min-width: 0; overflow-wrap: anywhere; }
.auth-identity {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 14px;
  min-height: 50px;
  margin-block-end: 28px;
}
.auth-logo { object-fit: contain; border-radius: var(--su-panel-radius); flex: none; }
.auth-card {
  border: 1px solid var(--console-line);
  border-radius: var(--su-panel-radius);
  box-shadow: 0 8px 28px rgb(0 0 0 / .035), 0 1px 3px rgb(0 0 0 / .025);
}
.auth-card :deep(.input) { min-height: 42px; }
@media (max-width: 420px) {
  .auth-shell { padding-inline: 12px; }
  .auth-identity { margin-block-end: 20px; }
}
</style>
