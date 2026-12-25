<script setup lang="ts">
import { computed, ref, shallowRef, watch } from 'vue'
import { RouterLink } from 'vue-router'
import AppLayout from '@/components/layout/AppLayout.vue'
import TotpStepUpDialog from '@/components/auth/TotpStepUpDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import { useStepUp } from '@/composables/useStepUp'
import { safeSiteHome, sitesAPI, type RatesWindow, type SiteList, type SiteRecord, type SiteRisk, type SiteState, type SiteSummary } from './api'
import { boundedSitePage, useSiteRead, useSiteText } from './console'
import SiteDetailPanel from './SiteDetailPanel.vue'
import SiteEditor from './SiteEditor.vue'
import SiteImportDialog from './SiteImportDialog.vue'
import SitePagination from './SitePagination.vue'

const { copy, errorText, formatRate, formatTime } = useSiteText()
const stepUp = useStepUp()
const { data: result, error, pending, load } = useSiteRead<SiteList>()
const pages = [10, 20, 50]
const windows: RatesWindow[] = [0, 1, 6, 24, 72]
const states: SiteState[] = ['active', 'discovered', 'unassigned', 'archived']
const risks: SiteRisk[] = ['attention', 'unverified', 'clear', 'empty']
const categoryOptions = ref<string[]>([])
const page = ref(1)
const pageSize = ref(20)
const queryInput = ref('')
const query = ref('')
const category = ref('')
const state = ref<SiteState | ''>('')
const risk = ref<SiteRisk | ''>('')
const rateHours = ref<RatesWindow>(0)
const selected = ref('')
const editor = shallowRef<{ site?: SiteSummary }>()
const importing = ref(false)
const update = ref(0)
const filtered = computed(() => Boolean(query.value || category.value || state.value || risk.value))
const request = computed(() => ({
  q: query.value, category: category.value, state: state.value, risk: risk.value,
  rate_hours: rateHours.value, page: page.value, page_size: pageSize.value
}))

async function reload(retain = false) {
  const params = request.value
  const next = await load(signal => sitesAPI.list(params, signal), retain)
  if (next) {
    categoryOptions.value = next.categories
    page.value = boundedSitePage(page.value, next)
  }
}

watch([query, category, state, risk, rateHours, pageSize], () => { page.value = 1 }, { flush: 'sync' })
watch(request, () => { void reload() }, { immediate: true })

function reset() {
  queryInput.value = ''
  query.value = ''
  category.value = ''
  state.value = ''
  risk.value = ''
}

function saved(site: SiteRecord) {
  editor.value = undefined
  selected.value = `site:${site.id}`
  update.value++
  void reload(true)
}
</script>

<template>
  <AppLayout>
    <main class="min-w-0 space-y-5">
      <header class="flex flex-wrap items-start justify-between gap-3">
        <div class="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1">
          <h1 class="text-2xl font-bold tracking-tight text-highlighted">{{ copy.heading }}</h1>
          <RouterLink to="/admin/upstream-balances" class="text-sm font-medium text-primary-600 hover:underline dark:text-primary-400">
            {{ copy.openBalanceOverview }}
          </RouterLink>
        </div>
        <div v-if="!selected" class="flex flex-wrap gap-2">
          <button type="button" class="btn btn-secondary" :disabled="pending" @click="reload(true)">
            <Icon name="refresh" size="sm" aria-hidden="true" />
            {{ copy.refresh }}
          </button>
          <button type="button" class="btn btn-secondary" @click="importing = true">{{ copy.import }}</button>
          <button type="button" class="btn btn-primary" @click="editor = {}">
            <Icon name="plus" size="sm" aria-hidden="true" />
            {{ copy.addSite }}
          </button>
        </div>
      </header>

      <SiteDetailPanel
        v-if="selected"
        :key="selected"
        :site-key="selected"
        :rate-hours="rateHours"
        :update="update"
        :step-up="stepUp"
        @back="selected = ''"
        @edit="site => editor = { site }"
        @changed="reload(true)"
      />
      <template v-else>
        <section class="rounded-xl border border-default bg-default">
          <form class="flex flex-wrap items-end gap-3 border-b border-default p-4" @submit.prevent="query = queryInput.trim()">
            <label class="min-w-48 flex-1 text-sm font-medium text-toned sm:max-w-80">
              {{ copy.search }}
              <input v-model="queryInput" type="search" class="input mt-1 w-full" :placeholder="copy.searchSites" maxlength="160" />
            </label>
            <button type="submit" class="btn btn-secondary self-end">{{ copy.search }}</button>
            <label class="text-sm font-medium text-toned">
              {{ copy.category }}
              <select v-model="category" class="input mt-1 block min-w-36">
                <option value="">{{ copy.allCategories }}</option>
                <option v-for="value in categoryOptions" :key="value" :value="value">{{ value }}</option>
              </select>
            </label>
            <label class="text-sm font-medium text-toned">
              {{ copy.stateLabel }}
              <select v-model="state" class="input mt-1 block min-w-36">
                <option value="">{{ copy.allStates }}</option>
                <option v-for="value in states" :key="value" :value="value">{{ copy.states[value] }}</option>
              </select>
            </label>
            <label class="text-sm font-medium text-toned">
              {{ copy.riskLabel }}
              <select v-model="risk" class="input mt-1 block min-w-36">
                <option value="">{{ copy.allRisks }}</option>
                <option v-for="value in risks" :key="value" :value="value">{{ copy.risks[value] }}</option>
              </select>
            </label>
            <label class="text-sm font-medium text-toned">
              {{ copy.rateWindow }}
              <select v-model.number="rateHours" class="input mt-1 block min-w-24">
                <option v-for="value in windows" :key="value" :value="value">{{ value ? value + ' h' : copy.automatic }}</option>
              </select>
            </label>
            <button v-if="filtered" type="button" class="btn btn-ghost" @click="reset">{{ copy.reset }}</button>
          </form>

          <div v-if="error" role="alert" class="flex flex-wrap items-center gap-3 border-b border-default px-4 py-3 text-sm text-red-700 dark:text-red-300">
            {{ errorText(error) }}
            <button class="btn btn-secondary btn-sm" type="button" @click="reload(true)">{{ copy.retry }}</button>
          </div>
          <div v-if="pending && !result" role="status" class="p-10 text-center text-sm text-muted">{{ copy.loading }}</div>
          <div v-else-if="result">
            <p v-if="pending" role="status" class="sr-only">{{ copy.loading }}</p>
            <p v-if="!result.items.length" class="p-10 text-center text-sm text-muted">
              {{ filtered ? copy.noSites : copy.noCatalog }}
            </p>
            <div v-else class="relative overflow-x-auto">
              <table class="min-w-[48rem] w-full text-left text-sm">
                <thead class="bg-elevated/50 text-xs font-medium text-toned">
                  <tr>
                    <th scope="col" class="px-4 py-3">{{ copy.site }}</th>
                    <th scope="col" class="px-4 py-3">{{ copy.assets }}</th>
                    <th scope="col" class="px-4 py-3">{{ copy.rates }}</th>
                    <th scope="col" class="px-4 py-3">{{ copy.riskLabel }}</th>
                    <th scope="col" class="px-4 py-3"><span class="sr-only">{{ copy.openSite }}</span></th>
                  </tr>
                </thead>
                <tbody class="divide-y divide-default">
                  <tr v-for="item in result.items" :key="item.key" class="hover:bg-elevated/40">
                    <th scope="row" class="max-w-80 px-4 py-4 font-normal">
                      <button
                        type="button"
                        class="text-left font-semibold text-highlighted hover:text-primary-600 hover:underline dark:hover:text-primary-400 [overflow-wrap:anywhere]"
                        @click="selected = item.key"
                      >
                        {{ item.name || item.origin || copy.states.unassigned }}
                      </button>
                      <div v-if="item.name && item.origin" class="mt-0.5 text-xs text-muted [overflow-wrap:anywhere]">{{ item.origin }}</div>
                      <p class="mt-1 text-xs text-muted">
                        {{ copy.states[item.state] }}<template v-if="item.category"> · {{ item.category }}</template>
                      </p>
                    </th>
                    <td class="whitespace-nowrap px-4 py-4 tabular-nums text-toned">
                      {{ item.wallet_count }} {{ copy.walletCount }} · {{ item.channel_count }} {{ copy.channelCount }}
                    </td>
                    <td class="px-4 py-4 tabular-nums text-toned">
                      <ul v-if="item.rates.length" class="space-y-0.5">
                        <li v-for="rate in item.rates" :key="rate.unit + ':' + rate.window" class="whitespace-nowrap">
                          {{ formatRate(rate) }}
                        </li>
                      </ul>
                      <template v-else>—</template>
                    </td>
                    <td class="px-4 py-4">
                      <span
                        class="inline-flex rounded-md px-2 py-1 text-xs font-medium"
                        :class="item.risk === 'attention'
                          ? 'bg-amber-100 text-amber-900 dark:bg-amber-900/40 dark:text-amber-200'
                          : 'bg-elevated text-toned'"
                      >{{ copy.risks[item.risk] }}</span>
                      <p v-if="item.attention_wallets" class="mt-1 text-xs text-muted">
                        {{ item.attention_wallets }} {{ copy.attentionWallets }}
                      </p>
                      <p v-if="item.unavailable_channels" class="mt-1 text-xs text-muted">
                        {{ item.unavailable_channels }} {{ copy.offlineChannels }}
                      </p>
                    </td>
                    <td class="px-4 py-4 text-right">
                      <a
                        v-if="safeSiteHome(item.origin)" :href="safeSiteHome(item.origin)" target="_blank"
                        rel="noopener noreferrer" referrerpolicy="no-referrer"
                        class="inline-flex items-center gap-2 text-xs font-medium text-primary-600 hover:underline dark:text-primary-400"
                      >{{ copy.openSite }}<Icon name="externalLink" size="sm" aria-hidden="true" /></a>
                    </td>
                  </tr>
                </tbody>
              </table>
            </div>
            <SitePagination :result="result" :size-options="pages" @page="page = $event" @size="pageSize = $event" />
          </div>
        </section>
        <p v-if="result" class="text-xs text-muted">{{ copy.generated }} · {{ formatTime(result.generated_at) }}</p>
      </template>
    </main>
    <SiteEditor v-if="editor" :initial="editor.site" :step-up="stepUp" @close="editor = undefined" @saved="saved" />
    <SiteImportDialog v-if="importing" :step-up="stepUp" @close="importing = false" @applied="reload(true)" />
    <TotpStepUpDialog :controller="stepUp" />
  </AppLayout>
</template>
