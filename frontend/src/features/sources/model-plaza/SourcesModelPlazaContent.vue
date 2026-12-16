<template>
  <div class="min-w-0 space-y-5">
    <!-- 页头（独立形态下展示标题；后台形态 AppHeader 已有页面标题） -->
    <div v-if="!embedded">
      <h1 class="text-2xl font-bold tracking-tight text-highlighted sm:text-3xl">
        {{ t('modelPlaza.title') }}
      </h1>
      <p class="mt-1.5 text-sm text-muted">{{ t('modelPlaza.description') }}</p>
    </div>

    <!-- 全局价格说明（管理员配置，Markdown） -->
    <div
      v-if="descriptionHtml"
      class="plaza-description su-card overflow-x-auto border border-default bg-default px-4 py-4 text-sm shadow-sm md:px-5"
      v-html="descriptionHtml"
    ></div>

    <!-- 未登录提示 -->
    <p v-if="!isAuthenticated" class="flex items-center gap-1.5 text-xs text-muted">
      <Icon name="infoCircle" size="xs" class="h-3.5 w-3.5" />
      {{ t('modelPlaza.anonymousHint') }}
    </p>

    <!-- 加载 / 错误 / 空 -->
    <div v-if="loading" role="status" class="flex min-h-[240px] items-center justify-center gap-2 text-sm text-muted">
      <div aria-hidden="true" class="h-5 w-5 rounded-full border-2 border-primary-600/25 border-t-primary-600 motion-safe:animate-spin motion-reduce:hidden dark:border-primary-400/25 dark:border-t-primary-400"></div>
      {{ t('modelPlaza.loading') }}
    </div>
    <div
      v-else-if="error"
      role="alert"
      class="su-card border border-red-200 bg-red-50 px-5 py-8 text-center text-sm text-red-600 dark:border-red-500/30 dark:bg-red-500/10 dark:text-red-300"
    >
      {{ t('modelPlaza.loadFailed') }}
    </div>
    <template v-else>
      <ModelPlaza
        :response="response"
        :public-settings="appStore.cachedPublicSettings"
        :server-utc-offset="appStore.cachedPublicSettings?.server_utc_offset"
        :translate="t"
        :platform-label="platformLabel"
        initial-scope="all"
        @copy-model="copyToClipboard"
      >
        <template #actions="exportContext">
          <PlazaExportMenu v-bind="exportContext" />
        </template>
      </ModelPlaza>
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { marked } from 'marked'
import DOMPurify from 'dompurify'
import Icon from '@/components/icons/Icon.vue'
import ModelPlaza from '../../../../../extensions/sources-ui/model-plaza/ModelPlaza.vue'
import PlazaExportMenu from './PlazaExportMenu.vue'
import { useClipboard } from '@/composables/useClipboard'
import { useAuthStore } from '@/stores/auth'
import { useAppStore } from '@/stores/app'
import { platformLabel } from '@/utils/platformColors'
import type { ModelPlazaResponse } from '@/api/modelPlaza'

const props = defineProps<{
  response: ModelPlazaResponse | null
  loading: boolean
  error?: boolean
  /** 后台内嵌形态（AppLayout 内）：隐藏页头。 */
  embedded?: boolean
}>()

const { t } = useI18n()
const { copyToClipboard } = useClipboard()
const authStore = useAuthStore()
const appStore = useAppStore()
const isAuthenticated = computed(() => authStore.isAuthenticated)

const descriptionHtml = computed(() => {
  const md = props.response?.description?.trim()
  if (!md) return ''
  return DOMPurify.sanitize(marked.parse(md) as string)
})
</script>

<style scoped>
.plaza-description {
  line-height: 1.7;
  overflow-wrap: anywhere;
}

.plaza-description :deep(h1),
.plaza-description :deep(h2),
.plaza-description :deep(h3) {
  @apply mb-2 mt-3 font-semibold text-highlighted first:mt-0;
}

.plaza-description :deep(p) {
  @apply mb-2 text-default last:mb-0;
}

.plaza-description :deep(a) {
  @apply text-primary-600 underline underline-offset-4 hover:text-primary-700 dark:text-primary-300;
}

.plaza-description :deep(ul) {
  @apply mb-2 list-disc pl-5;
}

.plaza-description :deep(ol) {
  @apply mb-2 list-decimal pl-5;
}

.plaza-description :deep(li) {
  @apply mb-0.5 text-default;
}

.plaza-description :deep(code) {
  @apply rounded bg-elevated px-1.5 py-0.5 font-mono text-xs;
}

.plaza-description :deep(blockquote) {
  @apply my-2 border-l-4 border-accented pl-3 text-default;
}
</style>
