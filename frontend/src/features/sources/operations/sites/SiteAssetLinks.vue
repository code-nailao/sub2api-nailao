<script setup lang="ts">
import { ref, watch } from 'vue'
import type { StepUpController } from '@/composables/useStepUp'
import { sitesAPI, type AssetKind, type SiteAsset, type SitePage, type SiteRecord } from './api'
import { boundedSitePage, useSiteRead, useSiteText, useSiteWrite } from './console'
import SitePagination from './SitePagination.vue'

const props = defineProps<{ siteId: number; revision: number; archived: boolean; stepUp: StepUpController }>()
const emit = defineEmits<{ changed: [SiteRecord] }>()
const { copy, errorText } = useSiteText()
const { data, pending, error, load } = useSiteRead<SitePage<SiteAsset>>()
const { busy, write, failure } = useSiteWrite(props.stepUp)
const assigned = ref(true)
const kind = ref<AssetKind>('wallet')
const input = ref('')
const query = ref('')
const page = ref(1)

async function read(retain = false) {
  const current = page.value
  const next = await load(signal => sitesAPI.assets(kind.value, assigned.value ? '' : query.value,
    { page: current, page_size: 10 }, signal, assigned.value ? props.siteId : undefined), retain)
  if (next) page.value = boundedSitePage(page.value, next)
}
watch([assigned, kind, query], () => { page.value = 1; failure.value = undefined }, { flush: 'sync' })
watch([assigned, kind, query, page], () => { void read() }, { immediate: true })

async function change(asset: SiteAsset, linked: boolean) {
  if (busy.value || linked && (props.archived || !asset.available || asset.site_id) ||
      !linked && asset.site_id !== props.siteId) return
  const revision = props.revision
  const result = await write(() => sitesAPI.link(props.siteId, asset, linked, revision))
  if (result) {
    emit('changed', result)
    void read(true)
  }
}
</script>

<template>
  <div class="space-y-3 p-4">
    <p class="text-sm text-muted">{{ copy.linkedAssetsHint }}</p>
    <p v-if="archived" class="text-sm text-amber-700 dark:text-amber-300">{{ copy.archiveHint }}</p>
    <form class="flex flex-wrap items-end gap-2" @submit.prevent="query = input.trim()">
      <fieldset class="flex flex-wrap gap-2" :disabled="busy">
        <button type="button" class="btn btn-sm" :class="assigned ? 'btn-primary' : 'btn-secondary'" :aria-pressed="assigned" @click="assigned = true">{{ copy.linkedAssets }}</button>
        <button
          type="button" class="btn btn-sm" :class="assigned ? 'btn-secondary' : 'btn-primary'"
          :aria-pressed="!assigned" @click="assigned = false"
        >{{ copy.availableAssets }}</button>
      </fieldset>
      <label class="text-xs font-medium text-muted">
        {{ copy.assets }}
        <select v-model="kind" class="input mt-0.5 block" :disabled="busy">
          <option value="wallet">{{ copy.wallets }}</option>
          <option value="account">{{ copy.channels }}</option>
        </select>
      </label>
      <template v-if="!assigned">
        <label class="text-xs font-medium text-muted">
          {{ copy.searchAssets }}
          <input v-model="input" type="search" class="input mt-0.5 block" maxlength="160" :disabled="busy" />
        </label>
        <button type="submit" class="btn btn-secondary btn-sm" :disabled="busy">{{ copy.search }}</button>
      </template>
    </form>
    <p v-if="failure" role="alert" class="text-sm text-red-700 dark:text-red-300">{{ errorText(failure, true) }}</p>
    <div v-if="error" role="alert" class="flex flex-wrap items-center gap-2 text-sm text-red-700 dark:text-red-300">
      {{ errorText(error) }} <button type="button" class="btn btn-secondary btn-sm" @click="read(true)">{{ copy.retry }}</button>
    </div>
    <p v-if="pending && !data" role="status" class="py-3 text-sm text-muted">{{ copy.loading }}</p>
    <p v-if="data && !data.items.length" class="py-3 text-sm text-muted">{{ assigned ? copy.noLinks : copy.noAssets }}</p>
    <div v-else-if="data" class="overflow-hidden rounded-lg border border-default">
      <ul class="divide-y divide-default">
        <li v-for="item in data.items" :key="item.key" class="flex flex-wrap items-center justify-between gap-2 px-3 py-2">
          <div class="min-w-0 flex-1">
            <p class="text-sm font-medium text-highlighted [overflow-wrap:anywhere]">{{ item.name || item.key }}</p>
            <p v-if="!item.available" class="text-xs text-muted">{{ copy.deletedAsset }}</p>
            <p v-else-if="item.site_id && item.site_id !== siteId" class="text-xs text-muted">{{ copy.ownedBySite }}</p>
          </div>
          <button
            v-if="item.site_id === siteId" type="button" class="btn btn-secondary btn-sm"
            :disabled="busy || pending" @click="change(item, false)"
          >{{ copy.removeLink }}</button>
          <button
            v-else-if="!item.site_id && item.available && !archived" type="button"
            class="btn btn-secondary btn-sm" :disabled="busy || pending" @click="change(item, true)"
          >{{ copy.addLink }}</button>
        </li>
      </ul>
      <SitePagination :result="data" @page="page = $event" />
    </div>
  </div>
</template>
