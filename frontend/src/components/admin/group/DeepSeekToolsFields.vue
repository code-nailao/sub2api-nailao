<template>
  <section class="mt-4 space-y-3 border-t border-gray-200 pt-4 dark:border-dark-400">
    <h4 class="text-sm font-medium">{{ t('deepseekTools.title') }}</h4>
    <label class="flex items-center gap-2"><input v-model="config.enabled" type="checkbox" :disabled="!eligible" />{{ t('deepseekTools.enable') }}</label>
    <div v-if="config.enabled" class="space-y-3">
      <div class="flex items-start justify-between gap-4">
        <div class="min-w-0">
          <label :for="injectionId" class="cursor-pointer text-sm font-medium">{{ t('deepseekTools.autoDefault') }}</label>
          <p :id="injectionId + '-hint'" class="mt-1 text-xs leading-5 text-gray-500 dark:text-dark-400">{{ t('deepseekTools.autoHint') }}</p>
        </div>
        <Toggle :id="injectionId" v-model="config.auto_inject" :aria-label="t('deepseekTools.autoDefault')" :aria-describedby="injectionId + '-hint'" class="mt-0.5" />
      </div>
      <p class="text-xs text-gray-500">{{ t('deepseekTools.priceHint') }}</p>
      <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
        <label class="input-label">{{ t('deepseekTools.searchPrice') }}<input v-model.number="searchPerCall" class="input mt-1" type="number" min="0" step="any" required /></label>
        <label class="input-label">{{ t('deepseekTools.fetchPrice') }}<input v-model.number="fetchPerCall" class="input mt-1" type="number" min="0" step="any" required /></label>
      </div>
      <p class="text-xs text-gray-500">{{ t('deepseekTools.mediaPriceHint') }}</p>
      <div class="grid grid-cols-1 gap-3 sm:grid-cols-3">
        <label v-for="item in deepSeekMediaTools" :key="item.tool" class="input-label">{{ t(`deepseekTools.${item.tool}Price`) }}<input v-model.number="mediaPrices[item.tool].value" class="input mt-1" type="number" min="0" step="any" :placeholder="t('deepseekTools.notOffered')" /></label>
      </div>
      <label class="input-label">{{ t('deepseekTools.account') }}
        <select v-model="config.account_id" class="input mt-1">
          <option :value="null">{{ t('deepseekTools.followAccount') }}</option>
          <option v-for="account in accounts" :key="account.id" :value="account.id">{{ account.id }} · {{ account.name }}</option>
          <option v-if="config.account_id && !accounts.some(a => a.id === config.account_id)" :value="config.account_id">#{{ config.account_id }}</option>
        </select>
      </label>
      <p v-if="loadError" class="text-xs text-red-500">{{ t('deepseekTools.accountsError') }}</p>
      <p class="text-xs text-gray-500">{{ t('deepseekTools.accountHint') }}</p>
    </div>
  </section>
</template>
<script setup lang="ts">
import { computed, onMounted, ref, useId, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { list } from '@/api/admin/accounts'
import Toggle from '@/components/common/Toggle.vue'
import type { DeepSeekToolsConfig } from '@/types'
import { deepSeekMediaTools } from '@/utils/deepseekTools'
const { t } = useI18n()
const injectionId = useId()
const props = defineProps<{ eligible: boolean }>()
const config = defineModel<DeepSeekToolsConfig>({ required: true })
const searchPrice = defineModel<number | null>('searchPrice', { required: true })
const searchPerCall = computed({ get: () => searchPrice.value == null ? null : searchPrice.value / 1000, set: v => { searchPrice.value = typeof v === 'number' ? v * 1000 : null } })
const fetchPerCall = computed({ get: () => config.value.fetch_price_per_1k == null ? null : config.value.fetch_price_per_1k / 1000, set: v => { config.value = { ...config.value, fetch_price_per_1k: typeof v === 'number' ? v * 1000 : null } } })
// Empty means the group does not offer the tool; 0 is free.
const mediaPrice = (key: typeof deepSeekMediaTools[number]['price']) => computed({
  get: () => config.value[key] ?? null,
  set: v => { config.value = { ...config.value, [key]: typeof v === 'number' && Number.isFinite(v) ? v : null } }
})
const mediaPrices = Object.fromEntries(deepSeekMediaTools.map(item => [item.tool, mediaPrice(item.price)])) as Record<typeof deepSeekMediaTools[number]['tool'], ReturnType<typeof mediaPrice>>
watch(() => config.value.enabled, enabled => {
  if (!enabled) return
  if (searchPrice.value == null) searchPrice.value = 6
  if (config.value.fetch_price_per_1k == null) config.value.fetch_price_per_1k = 6
})
watch(() => props.eligible, eligible => { if (!eligible) config.value.enabled = false })
const accounts = ref<Array<{ id: number; name: string }>>([])
const loadError = ref(false)
onMounted(async () => {
  try {
    let page = 1
    for (;;) {
      const result = await list(page, 100, { platform: 'deepseek', type: 'apikey' })
      accounts.value.push(...result.items)
      if (accounts.value.length >= result.total || result.items.length === 0) break
      page++
    }
  } catch { loadError.value = true }
})
</script>
