<script setup lang="ts">
import { computed, ref, shallowRef, watch } from 'vue'
import Icon from '@/components/icons/Icon.vue'
import type { StepUpController } from '@/composables/useStepUp'
import { walletChannelMetricsAPI } from '@/features/sources/balances/channelMetrics'
import type { WalletOverviewMember } from '@/features/sources/balances/overview'
import type { BalanceAccount } from '@/features/sources/balances/types'
import WalletManagementDrawer from '@/features/sources/balances/WalletManagementDrawer.vue'
import { safeSiteHome, sitesAPI, type AssetValue, type RatesWindow, type SiteDetails, type SiteRecord, type SiteSummary, type SiteWallet } from './api'
import { boundedSitePage, useSiteRead, useSiteText } from './console'
import SiteAssetLinks from './SiteAssetLinks.vue'
import SiteBalanceReading from './SiteBalanceReading.vue'
import SiteEntries from './SiteEntries.vue'
import SiteHistoryDialog from './SiteHistoryDialog.vue'
import SitePagination from './SitePagination.vue'

const props = defineProps<{ siteKey: string; rateHours: RatesWindow; update: number; stepUp: StepUpController }>()
const emit = defineEmits<{ back: []; edit: [SiteSummary]; changed: [] }>()
const { copy, errorText, formatNumber, formatRate, formatTime } = useSiteText()
const { data: details, error, pending, load } = useSiteRead<SiteDetails>()
type Usage = Awaited<ReturnType<typeof walletChannelMetricsAPI.list>>
const { data: usage, error: usageError, pending: usageLoading, load: loadUsage, clear: clearUsage } = useSiteRead<Usage>()
const usageByAccount = computed(() => new Map(usage.value?.channels.map(channel => [channel.account_id, channel])))
const usageIDs = computed(() => details.value?.channels.items.filter(item => item.wallet_supported).map(item => item.account_id) ?? [])
const walletPage = ref(1)
const channelPage = ref(1)
const pageSize = 10
const section = ref<'assets' | 'notices' | 'activity'>('assets')
const assetHistory = shallowRef<{ asset: AssetValue; name: string }>()
const walletAccount = shallowRef<BalanceAccount>()

async function reload(retain = false) {
  const next = await load(signal => sitesAPI.detail(props.siteKey, walletPage.value, channelPage.value, pageSize, props.rateHours, signal), retain)
  if (next) {
    walletPage.value = boundedSitePage(walletPage.value, next.wallets)
    channelPage.value = boundedSitePage(channelPage.value, next.channels)
  }
}
watch([walletPage, channelPage, () => props.rateHours], () => { void reload() }, { immediate: true })
watch(() => props.update, () => { void reload(true) })
watch(() => usageIDs.value.join(','), clearUsage)

function readUsage() {
  const ids = [...usageIDs.value]
  if (ids.length) void loadUsage(signal => walletChannelMetricsAPI.list(ids, true, signal), true)
}

function openWallet(member?: WalletOverviewMember) {
  if (member) walletAccount.value = { id: member.account_id, name: member.name, platform: member.platform, type: member.type }
}

function openWalletRow(wallet: SiteWallet) {
  openWallet(wallet.members.find(member => member.representative) ?? wallet.members[0])
}

function openHistory(kind: AssetValue['kind'], key: string, name: string) {
  assetHistory.value = { asset: { kind, key }, name }
}

function classificationChanged(record: SiteRecord) {
  if (details.value?.site.id === record.id) {
    details.value = { ...details.value, site: { ...details.value.site, revision: record.revision } }
  }
  void reload(true)
  emit('changed')
}

function balanceChanged() {
  void reload(true)
  emit('changed')
}
</script>

<template>
  <div class="min-w-0 space-y-4">
    <div class="flex flex-wrap items-center justify-between gap-2">
      <button type="button" class="btn btn-ghost" @click="emit('back')">
        <Icon name="chevronLeft" size="sm" aria-hidden="true" />{{ copy.back }}
      </button>
      <button type="button" class="btn btn-secondary" :disabled="pending" @click="reload(true)">{{ copy.refresh }}</button>
    </div>
    <div v-if="error" role="alert" class="flex flex-wrap items-center gap-3 rounded-xl border border-default bg-default p-4 text-sm text-red-700 dark:text-red-300">
      {{ errorText(error) }}
      <button type="button" class="btn btn-secondary btn-sm" @click="reload(true)">{{ copy.retry }}</button>
    </div>
    <p v-if="pending && !details" role="status" class="rounded-xl border border-default bg-default p-8 text-center text-sm text-muted">{{ copy.loading }}</p>
    <template v-if="details">
      <header class="space-y-3 rounded-xl border border-default bg-default p-4 sm:p-5">
        <div class="flex flex-wrap items-start justify-between gap-3">
          <div class="min-w-0">
            <h2 class="text-xl font-semibold text-highlighted [overflow-wrap:anywhere]">
              {{ details.site.name || details.site.origin || copy.states.unassigned }}
            </h2>
            <p v-if="details.site.name && details.site.origin" class="mt-0.5 break-all text-sm text-muted">{{ details.site.origin }}</p>
            <p class="mt-1 text-xs text-muted">
              {{ copy.states[details.site.state] }}<template v-if="details.site.category"> · {{ details.site.category }}</template>
              · {{ copy.generated }} {{ formatTime(details.generated_at) }}
            </p>
          </div>
          <div class="flex flex-wrap gap-2">
            <a
              v-if="safeSiteHome(details.site.origin)" :href="safeSiteHome(details.site.origin)"
              target="_blank" rel="noopener noreferrer" referrerpolicy="no-referrer" class="btn btn-secondary"
            >{{ copy.openSite }} <Icon name="externalLink" size="sm" aria-hidden="true" /></a>
            <button
              v-if="details.site.id || details.site.state === 'discovered'"
              type="button" class="btn btn-primary" @click="emit('edit', details.site)"
            >{{ details.site.id ? copy.editSite : copy.addSite }}</button>
          </div>
        </div>
        <dl class="grid gap-3 border-t border-default pt-3 text-sm sm:grid-cols-3">
          <div>
            <dt class="text-xs text-muted">{{ copy.assets }}</dt>
            <dd class="mt-1 font-medium tabular-nums text-highlighted">
              {{ details.site.wallet_count }} {{ copy.walletCount }} · {{ details.site.channel_count }} {{ copy.channelCount }}
            </dd>
          </div>
          <div>
            <dt class="text-xs text-muted">{{ copy.riskLabel }}</dt>
            <dd class="mt-1 font-medium text-highlighted">{{ copy.risks[details.site.risk] }}</dd>
            <dd v-if="details.site.unknown_wallets" class="text-xs text-muted">
              {{ details.site.unknown_wallets }} {{ copy.unknownWallets }}
            </dd>
            <dd v-if="details.site.unverified_channels" class="text-xs text-muted">
              {{ details.site.unverified_channels }} {{ copy.unverifiedChannels }}
            </dd>
            <dd v-if="details.site.unavailable_channels" class="text-xs text-muted">
              {{ details.site.unavailable_channels }} {{ copy.offlineChannels }}
            </dd>
          </div>
          <div>
            <dt class="text-xs text-muted">{{ copy.rates }}</dt>
            <dd v-if="!details.site.rates.length" class="mt-1 font-medium text-highlighted">—</dd>
            <dd v-else class="mt-1 space-y-0.5 font-medium tabular-nums text-highlighted">
              <p v-for="rate in details.site.rates" :key="rate.unit + ':' + rate.window">
                {{ formatRate(rate) }} <span class="font-normal text-muted">· {{ rate.wallet_count }} {{ copy.walletCount }}</span>
              </p>
            </dd>
          </div>
        </dl>
        <div v-if="details.site.notes" class="border-t border-default pt-3">
          <h3 class="text-xs font-medium text-muted">{{ copy.notes }}</h3>
          <p class="mt-1 whitespace-pre-wrap text-sm text-toned [overflow-wrap:anywhere]">{{ details.site.notes }}</p>
        </div>
      </header>

      <section class="overflow-hidden rounded-xl border border-default bg-default">
        <h3 class="border-b border-default px-4 py-3 text-base font-semibold text-highlighted">{{ copy.wallets }}</h3>
        <p v-if="!details.wallets.items.length" class="p-4 text-sm text-muted">{{ copy.noWallets }}</p>
        <ul v-else class="divide-y divide-default">
          <li v-for="wallet in details.wallets.items" :key="wallet.id" class="grid gap-3 p-4 sm:grid-cols-2 lg:grid-cols-[1.3fr_1fr_1fr_auto]">
            <div class="min-w-0">
              <p class="text-sm font-semibold text-highlighted [overflow-wrap:anywhere]">{{ wallet.name }}</p>
              <p v-if="wallet.query_origin" class="text-xs text-muted [overflow-wrap:anywhere]">{{ wallet.query_origin }}</p>
              <p v-if="wallet.explicit" class="text-xs text-muted">{{ copy.linkedByOperator }}</p>
              <details v-if="wallet.members.length" class="mt-1 text-xs text-muted">
                <summary class="cursor-pointer">{{ copy.members }} · {{ wallet.members.length }}</summary>
                <ul class="mt-1 space-y-0.5 pl-3">
                  <li v-for="member in wallet.members" :key="member.account_id" class="[overflow-wrap:anywhere]">
                    {{ member.name }}<template v-if="member.representative"> · {{ copy.representative }}</template>
                    <template v-if="member.base_host"> · {{ member.base_host }}</template>
                  </li>
                </ul>
              </details>
            </div>
            <SiteBalanceReading :balance="wallet.balance" />
            <dl class="space-y-0.5 text-xs text-muted">
              <div v-if="wallet.rate"><dt class="sr-only">{{ copy.rate }}</dt><dd class="tabular-nums">{{ formatRate(wallet.rate) }}</dd></div>
              <div v-if="wallet.hours_remaining !== undefined">
                <dt class="inline">{{ copy.runway }}</dt><dd class="ml-1 inline font-medium tabular-nums text-toned">{{ formatNumber(wallet.hours_remaining) }}</dd>
              </div>
              <div v-if="wallet.below_threshold"><dt class="sr-only">{{ copy.riskLabel }}</dt><dd class="text-amber-700 dark:text-amber-300">{{ copy.belowThreshold }}</dd></div>
            </dl>
            <div class="flex flex-wrap items-start gap-2">
              <button v-if="wallet.members.length" type="button" class="btn btn-secondary btn-sm" @click="openWalletRow(wallet)">{{ copy.useWallet }}</button>
              <button v-if="wallet.history_available" type="button" class="btn btn-secondary btn-sm" @click="openHistory('wallet', wallet.id, wallet.name)">{{ copy.history }}</button>
            </div>
          </li>
        </ul>
        <SitePagination :result="details.wallets" @page="walletPage = $event" />
      </section>

      <section class="overflow-hidden rounded-xl border border-default bg-default">
        <header class="flex flex-wrap items-center justify-between gap-2 border-b border-default px-4 py-3">
          <h3 class="text-base font-semibold text-highlighted">{{ copy.channels }}</h3>
          <button v-if="usageIDs.length" type="button" class="btn btn-secondary btn-sm" :disabled="usageLoading" @click="readUsage">
            {{ usageLoading ? copy.loading : copy.showUsage }}
          </button>
        </header>
        <p v-if="usageError" role="alert" class="px-4 pt-3 text-sm text-red-700 dark:text-red-300">{{ copy.usageUnavailable }}</p>
        <p v-if="usage" class="px-4 pt-3 text-xs text-muted">
          {{ copy.usage }} · {{ usage.timezone }} · {{ formatTime(usage.window_end) }}
        </p>
        <p v-if="!details.channels.items.length" class="p-4 text-sm text-muted">{{ copy.noChannels }}</p>
        <div v-else class="overflow-x-auto">
          <table class="min-w-[40rem] w-full text-left text-sm">
            <thead class="bg-elevated/50 text-xs text-toned">
              <tr>
                <th class="px-4 py-2" scope="col">{{ copy.account }}</th>
                <th class="px-4 py-2" scope="col">{{ copy.wallet }}</th>
                <th v-if="usage" class="px-4 py-2" scope="col">{{ copy.usage }}</th>
                <th class="px-4 py-2" scope="col"><span class="sr-only">{{ copy.details }}</span></th>
              </tr>
            </thead>
            <tbody class="divide-y divide-default">
              <tr v-for="channel in details.channels.items" :key="channel.account_id">
                <th class="max-w-64 px-4 py-3 font-normal" scope="row">
                  <p class="font-medium text-highlighted [overflow-wrap:anywhere]">{{ channel.name }}</p>
                  <p class="text-xs text-muted [overflow-wrap:anywhere]">
                    {{ channel.schedulable ? copy.available : copy.unavailable }}<template v-if="channel.base_host"> · {{ channel.base_host }}</template>
                  </p>
                  <p v-if="channel.explicit" class="text-xs text-muted">{{ copy.linkedByOperator }}</p>
                </th>
                <td class="px-4 py-3">
                  <p class="text-toned [overflow-wrap:anywhere]">
                    {{ channel.wallet_name || (channel.wallet_id ? copy.confirmedWallet : channel.candidate ? copy.sameSiteCandidate : copy.individualChannel) }}
                  </p>
                  <div v-if="channel.reference_balance" class="mt-1">
                    <p class="text-xs text-muted">{{ copy.reference }}</p>
                    <SiteBalanceReading :balance="channel.reference_balance" />
                  </div>
                </td>
                <td v-if="usage" class="whitespace-nowrap px-4 py-3 tabular-nums text-toned">
                  <template v-if="usageByAccount.get(channel.account_id)?.usage">
                    {{ copy.requests }} {{ formatNumber(usageByAccount.get(channel.account_id)?.usage?.requests) }}<br />
                    {{ copy.accountedCost }} {{ formatNumber(usageByAccount.get(channel.account_id)?.usage?.cost) }}
                  </template>
                  <template v-else>{{ copy.usageUnavailable }}</template>
                </td>
                <td class="px-4 py-3">
                  <div class="flex justify-end gap-2 whitespace-nowrap">
                    <button v-if="channel.wallet_supported" type="button" class="btn btn-secondary btn-sm" @click="openWallet(channel)">{{ copy.useWallet }}</button>
                    <button
                      v-if="channel.history_available" type="button" class="btn btn-secondary btn-sm"
                      @click="openHistory('account', String(channel.account_id), channel.name)"
                    >{{ copy.history }}</button>
                  </div>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
        <SitePagination :result="details.channels" @page="channelPage = $event" />
      </section>

      <section v-if="details.site.id && details.site.revision" class="rounded-xl border border-default bg-default">
        <div class="flex flex-wrap gap-2 border-b border-default p-3">
          <button type="button" class="btn btn-sm" :class="section === 'assets' ? 'btn-primary' : 'btn-ghost'" :aria-pressed="section === 'assets'" @click="section = 'assets'">{{ copy.assignments }}</button>
          <button type="button" class="btn btn-sm" :class="section === 'notices' ? 'btn-primary' : 'btn-ghost'" :aria-pressed="section === 'notices'" @click="section = 'notices'">{{ copy.notices }}</button>
          <button type="button" class="btn btn-sm" :class="section === 'activity' ? 'btn-primary' : 'btn-ghost'" :aria-pressed="section === 'activity'" @click="section = 'activity'">{{ copy.activity }}</button>
        </div>
        <SiteAssetLinks
          v-if="section === 'assets'" :site-id="details.site.id" :revision="details.site.revision"
          :archived="details.site.state === 'archived'" :step-up="stepUp" @changed="classificationChanged"
        />
        <SiteEntries v-else :key="section" :site-id="details.site.id" :mode="section" :step-up="stepUp" />
      </section>
    </template>
    <WalletManagementDrawer
      v-if="walletAccount" :account="walletAccount" initial-tab="query"
      @close="walletAccount = undefined" @reload="balanceChanged" @changed="balanceChanged"
    />
    <SiteHistoryDialog
      v-if="assetHistory" :site-key="siteKey" :asset="assetHistory.asset" :name="assetHistory.name"
      @close="assetHistory = undefined"
    />
  </div>
</template>
