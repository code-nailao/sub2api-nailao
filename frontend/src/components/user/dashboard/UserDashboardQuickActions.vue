<template>
  <nav class="card min-w-0 p-4 sm:p-5" aria-labelledby="dashboard-actions">
    <h2 id="dashboard-actions" class="mb-2 text-sm font-semibold text-gray-900 dark:text-white">{{ t('dashboard.quickActions') }}</h2>
    <div class="space-y-1">
      <router-link
        v-for="action in actions"
        :key="action.to"
        :to="action.to"
        class="group -mx-2 flex items-center gap-3 rounded-lg px-2 py-3 hover:bg-gray-100 dark:hover:bg-dark-700/50"
      >
        <span class="flex h-9 w-9 shrink-0 items-center justify-center rounded-lg bg-primary-50 text-primary-700 dark:bg-primary-900/30 dark:text-primary-400">
          <Icon :name="action.icon" size="md" aria-hidden="true" />
        </span>
        <span class="min-w-0 flex-1">
          <span class="block text-sm font-medium text-gray-900 dark:text-white">{{ t(action.label) }}</span>
          <span class="block text-xs text-gray-500 dark:text-dark-400">{{ t(action.hint) }}</span>
        </span>
        <Icon name="chevronRight" size="sm" class="text-gray-400 group-hover:text-primary-600 dark:group-hover:text-primary-400" aria-hidden="true" />
      </router-link>
    </div>
  </nav>
</template>

<script setup lang="ts">
import { computed, onMounted } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import { useBatchImageAccess } from '@/composables/useBatchImageAccess'

const props = defineProps<{ isSimple: boolean }>()
const { t } = useI18n()
const { canUseBatchImage, refreshBatchImageAccess } = useBatchImageAccess()
const actions = computed(() => ([
  { to: '/keys', icon: 'key', label: 'dashboard.createApiKey', hint: 'dashboard.generateNewKey', hidden: false },
  { to: '/usage', icon: 'chart', label: 'dashboard.viewUsage', hint: 'dashboard.checkDetailedLogs', hidden: props.isSimple },
  { to: '/batch-image', icon: 'sparkles', label: 'dashboard.batchImageAgent', hint: 'dashboard.batchImageAgentDesc', hidden: !canUseBatchImage.value },
  { to: '/redeem', icon: 'gift', label: 'dashboard.redeemCode', hint: 'dashboard.addBalanceWithCode', hidden: props.isSimple },
] as const).filter(action => !action.hidden))

onMounted(() => {
  void refreshBatchImageAccess()
})
</script>
