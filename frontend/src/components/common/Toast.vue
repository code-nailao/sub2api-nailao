<template>
  <Teleport to="body">
    <div
      class="pointer-events-none fixed right-4 top-4 z-[9999] max-w-[calc(100vw-2rem)] space-y-3"
      aria-live="polite"
      aria-atomic="true"
    >
      <TransitionGroup
        enter-active-class="transition ease-out duration-300 motion-reduce:transition-none"
        enter-from-class="opacity-0 translate-x-full"
        enter-to-class="opacity-100 translate-x-0"
        leave-active-class="transition ease-in duration-200 motion-reduce:transition-none"
        leave-from-class="opacity-100 translate-x-0"
        leave-to-class="opacity-0 translate-x-full"
      >
        <div
          v-for="toast in appStore.toasts"
          :key="toast.id"
          class="pointer-events-auto min-w-[min(320px,100vw-2rem)] max-w-md overflow-hidden rounded-[var(--su-panel-radius)] border-l-4 bg-default shadow-lg ring ring-default"
          :class="appearance[toast.type].border"
        >
          <UAlert
            color="neutral"
            variant="outline"
            :title="toast.title"
            :description="toast.message"
            close
            class="rounded-none ring-0 [overflow-wrap:anywhere]"
            :ui="{ title: 'font-semibold', description: 'leading-relaxed', actions: 'mt-0' }"
          >
            <template #leading>
              <Icon
                :name="appearance[toast.type].icon"
                size="md"
                class="mt-0.5 shrink-0"
                :class="appearance[toast.type].text"
                aria-hidden="true"
              />
            </template>
            <template #close>
              <UButton
                type="button"
                color="neutral"
                variant="ghost"
                size="xs"
                square
                class="-m-1 min-h-0 p-1 text-muted hover:text-highlighted"
                aria-label="Close notification"
                @click="appStore.hideToast(toast.id)"
              >
                <Icon name="x" size="sm" aria-hidden="true" />
              </UButton>
            </template>
          </UAlert>

          <div v-if="toast.duration" class="h-1 bg-elevated" aria-hidden="true">
            <div
              class="toast-progress h-full"
              :class="appearance[toast.type].progress"
              :style="{ animationDuration: `${toast.duration}ms` }"
            />
          </div>
        </div>
      </TransitionGroup>
    </div>
  </Teleport>
</template>

<script setup lang="ts">
import UAlert from '@nuxt/ui/components/Alert.vue'
import UButton from '@nuxt/ui/components/Button.vue'
import Icon from '@/components/icons/Icon.vue'
import { useAppStore } from '@/stores/app'

// Pinia remains the sole owner of notification order and dismissal timers.
const appStore = useAppStore()
const appearance = {
  success: { icon: 'checkCircle', text: 'text-success', border: 'border-success', progress: 'bg-success' },
  error: { icon: 'xCircle', text: 'text-error', border: 'border-error', progress: 'bg-error' },
  warning: { icon: 'exclamationTriangle', text: 'text-warning', border: 'border-warning', progress: 'bg-warning' },
  info: { icon: 'infoCircle', text: 'text-info', border: 'border-info', progress: 'bg-info' }
} as const
</script>

<style scoped>
.toast-progress {
  transform-origin: left;
  animation: toast-progress-shrink linear forwards;
}

@keyframes toast-progress-shrink {
  to { transform: scaleX(0); }
}

@media (prefers-reduced-motion: reduce) {
  .toast-progress { animation: none; }
}
</style>
