<script setup lang="ts">
import { ref, watch } from 'vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { decimalAmount } from '@/features/sources/balances/presentation'
import SitePagination from './SitePagination.vue'
import { sitesAPI, type AssetValue, type SitePage, type SiteSample } from './api'
import { boundedSitePage, useSiteRead, useSiteText } from './console'

const props = defineProps<{ siteKey: string; asset: AssetValue; name: string }>()
const emit = defineEmits<{ close: [] }>()
const { copy, errorText, formatTime } = useSiteText()
const { data, error, pending, load } = useSiteRead<SitePage<SiteSample>>()
const page = ref(1)
async function read() {
  const result = await load(signal => sitesAPI.history(props.siteKey, props.asset, { page: page.value, page_size: 20 }, signal))
  if (result) page.value = boundedSitePage(page.value, result)
}
watch(page, () => { void read() }, { immediate: true })
</script>

<template>
  <BaseDialog :show="true" :title="copy.history + ' · ' + name" width="wide" @close="emit('close')">
    <div class="space-y-3">
      <p class="text-sm text-muted">{{ copy.historyHelp }}</p>
      <p v-if="pending" role="status" class="py-4 text-sm text-muted">{{ copy.loading }}</p>
      <div v-if="error" role="alert" class="flex flex-wrap items-center gap-2 text-sm text-red-700 dark:text-red-300">
        {{ errorText(error) }}
        <button type="button" class="btn btn-secondary btn-sm" @click="read">{{ copy.retry }}</button>
      </div>
      <p v-if="data && !data.items.length" class="py-4 text-sm text-muted">{{ copy.noHistory }}</p>
      <div v-else-if="data" class="overflow-hidden rounded-md border border-default">
        <table class="w-full text-left text-sm tabular-nums">
          <thead class="bg-elevated text-toned">
            <tr>
              <th class="px-3 py-2" scope="col">{{ copy.checkedAt }}</th>
              <th class="px-3 py-2" scope="col">{{ copy.reading }}</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-default">
            <tr v-for="sample in data.items" :key="sample.checked_at">
              <td class="px-3 py-2">{{ formatTime(sample.checked_at) }}</td>
              <td class="px-3 py-2 [overflow-wrap:anywhere]">{{ decimalAmount(sample.remaining) }} {{ sample.unit }}</td>
            </tr>
          </tbody>
        </table>
        <SitePagination :result="data" @page="page = $event" />
      </div>
    </div>
  </BaseDialog>
</template>
