<template>
  <main class="relative flex min-h-screen items-center justify-center overflow-hidden bg-muted px-4 py-8">
    <!-- Background decoration -->
    <div class="pointer-events-none absolute inset-0 overflow-hidden" aria-hidden="true">
      <div class="absolute -right-40 -top-40 size-80 rounded-full bg-primary/10 blur-3xl"></div>
      <div class="absolute -bottom-40 -left-40 size-80 rounded-full bg-primary/10 blur-3xl"></div>
    </div>

    <div class="relative w-full min-w-0 max-w-md text-center [overflow-wrap:anywhere]">
      <div class="relative mb-6 inline-block sm:mb-8" aria-hidden="true">
        <span class="text-[clamp(6rem,40vw,12rem)] font-bold leading-none text-[var(--console-selected)]">404</span>
        <div class="absolute inset-0 flex items-center justify-center">
          <div class="flex size-16 items-center justify-center rounded-[var(--su-panel-radius)] bg-primary text-[var(--sources-button-foreground)] shadow-sm sm:size-24">
            <Icon name="exclamationTriangle" size="xl" />
          </div>
        </div>
      </div>

      <div class="mb-8">
        <h1 class="mb-3 text-2xl font-semibold tracking-tight text-highlighted">
          <span class="sr-only">404 </span>{{ t('errors.pageNotFound') }}
        </h1>
        <p class="leading-7 text-muted">{{ pageText('description') }}</p>
      </div>

      <div class="flex flex-col justify-center gap-3 sm:flex-row">
        <UButton type="button" color="neutral" variant="outline" size="lg" class="min-h-11 justify-center" @click="goBack">
          <Icon name="arrowLeft" size="md" aria-hidden="true" />
          {{ t('common.back') }}
        </UButton>
        <UButton to="/dashboard" size="lg" class="min-h-11 justify-center">
          <Icon name="home" size="md" aria-hidden="true" />
          {{ t('home.goToDashboard') }}
        </UButton>
      </div>

      <p class="mt-8 text-sm text-muted">
        {{ pageText('help') }}
        <a
          href="#"
          class="rounded-sm font-medium text-primary underline-offset-4 hover:underline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
        >
          {{ t('common.contactSupport') }}
        </a>
      </p>
    </div>
  </main>
</template>

<script setup lang="ts">
import UButton from '@nuxt/ui/components/Button.vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import Icon from '@/components/icons/Icon.vue'

const { t } = useI18n()
const { t: pageText } = useI18n({
  useScope: 'local',
  messages: {
    en: { description: "The page you are looking for doesn't exist or has been moved.", help: 'Need help?' },
    zh: { description: '你访问的页面不存在或已移动。', help: '需要帮助？' }
  }
})
const router = useRouter()

function goBack(): void {
  router.back()
}
</script>
