<script setup lang="ts">
import { useI18n } from 'vue-i18n'

const { t } = useI18n()
const tabs = [
  { path: '/admin/upstream-monitor', label: 'nav.sitesOperations' },
  { path: '/admin/account-ops', label: 'nav.noticesOperations' },
  { path: '/admin/ops-automation', label: 'nav.automationOperations' },
  { path: '/admin/credential-guard', label: 'nav.healthOperations' },
]
</script>

<template>
  <nav :aria-label="t('nav.accountOperations')" class="mb-5 flex flex-wrap gap-2 border-b border-gray-200 pb-3 dark:border-dark-700">
    <RouterLink
      v-for="tab in tabs"
      :key="tab.path"
      :to="tab.path"
      :aria-current="$route.path.startsWith(tab.path) ? 'page' : undefined"
      class="rounded-lg px-3 py-2 text-sm font-medium transition-colors"
      :class="$route.path.startsWith(tab.path)
        ? 'bg-primary-600 text-white'
        : 'text-gray-600 hover:bg-gray-100 dark:text-gray-300 dark:hover:bg-dark-800'"
    >{{ t(tab.label) }}</RouterLink>
  </nav>
</template>
