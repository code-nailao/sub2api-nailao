<template>
  <AppLayout>
    <div class="w-full min-w-0 space-y-3">
      <div class="flex flex-wrap items-center gap-3">
        <div class="flex min-w-0 max-w-full items-center gap-3 overflow-x-auto">
          <div class="inline-flex shrink-0 rounded-lg bg-gray-100 p-1 dark:bg-dark-800" role="group" :aria-label="t('upstreamBalances.viewMode')" :title="t(viewMode === 'group' ? 'upstreamBalances.groupViewHint' : 'upstreamBalances.walletViewHint')">
            <button v-for="mode in (['wallet', 'group'] as const)" :key="mode" type="button"
              :aria-pressed="viewMode === mode" class="rounded-md px-3 py-1.5 text-sm font-medium transition-colors"
              :class="viewMode === mode ? 'bg-white text-primary-600 shadow-sm dark:bg-dark-700 dark:text-primary-400' : 'text-gray-500 dark:text-dark-400'"
              @click="viewMode = mode">{{ t(mode === 'wallet' ? 'upstreamBalances.walletView' : 'upstreamBalances.groupView') }}</button>
          </div>
          <!-- Counts also act as status filters. -->
          <div class="inline-flex shrink-0 gap-1 rounded-xl border border-gray-200 bg-white p-1 dark:border-dark-700 dark:bg-dark-800">
            <button
              v-for="tab in tabs"
              :key="tab.key"
              type="button"
              :aria-pressed="filter === tab.key"
              :title="t('upstreamBalances.walletFilterCount')"
              class="whitespace-nowrap rounded-lg px-3 py-1.5 text-sm font-medium transition-colors"
              :class="filter === tab.key
                ? 'bg-primary-500 text-white shadow-sm'
                : 'text-gray-600 hover:bg-gray-100 dark:text-dark-300 dark:hover:bg-dark-700'"
              @click="filter = tab.key"
            >
              {{ tab.label }}
              <span
                class="ml-1 rounded-full px-1.5 py-0.5 text-[11px] tabular-nums"
                :class="filter === tab.key ? 'bg-white/20' : 'bg-gray-100 text-gray-500 dark:bg-dark-700 dark:text-dark-400'"
              >{{ tab.count }}</span>
            </button>
          </div>
        </div>
        <div class="ml-auto flex shrink-0 items-center gap-2">
          <span v-if="overview" class="text-xs text-gray-400 dark:text-dark-500" :title="t('upstreamBalances.autoRefresh', { minutes: refreshMinutes })">
            {{ t('upstreamBalances.lastUpdated', { time: generatedLabel }) }}
          </span>
          <button class="btn btn-secondary px-2.5 py-1.5 text-xs" :disabled="loading" @click="refreshOverview">
            <Icon name="refresh" size="sm" :class="loading ? 'animate-spin' : ''" />
            {{ t('upstreamBalances.refresh') }}
          </button>
        </div>
      </div>

      <!-- Native filters stay visible; less frequent target edits open a dialog. -->
      <div class="flex flex-wrap items-center gap-2 [&_.select-trigger]:!gap-1.5 [&_.select-trigger]:!px-2.5">
        <SearchInput
          v-model="searchInput"
          @search="applySearch"
          :placeholder="t('upstreamBalances.searchPlaceholder')"
          class="min-w-[180px] flex-1"
        />
        <Select
          :model-value="includeGroup"
          :options="groupSelectOptions"
          :aria-label="t('upstreamBalances.includeGroup')"
          :searchable="false"
          class="w-[132px]"
          @update:model-value="includeGroup = normalizeGroupValue($event)"
        />
        <button
          type="button"
          class="btn btn-secondary gap-2 text-sm"
          :class="excludedGroups.length ? 'border-primary-500 text-primary-600 dark:text-primary-400' : ''"
          :title="excludedGroupNames"
          @click="exclusionsOpen = true"
        >
          {{ t('upstreamBalances.excludeGroup') }}
          <span v-if="excludedGroups.length" class="rounded-full bg-primary-50 px-1.5 text-xs tabular-nums dark:bg-primary-500/10">{{ excludedGroups.length }}</span>
          <Icon name="chevronDown" size="sm" />
        </button>
        <Select
          :model-value="statusFilter"
          :options="statusSelectOptions"
          :aria-label="t('upstreamBalances.statusAll')"
          :searchable="false"
          class="w-36"
          @update:model-value="applyStatusFilter"
        />
        <button
          class="btn btn-secondary max-w-full gap-2 text-sm"
          :title="targets.map(targetHoursLabel).join(' / ')"
          @click="targetsOpen = true"
        >
          {{ t('upstreamBalances.targetsLabel') }}
          <span class="max-w-28 truncate text-xs text-gray-500 dark:text-dark-400">{{ targets.map(targetHoursLabel).join(' / ') }}</span>
          <Icon name="chevronDown" size="sm" />
        </button>
        <Select
          :model-value="rateHours"
          :options="rateWindowOptions"
          :searchable="false"
          :aria-label="t('upstreamBalances.rateWindow')"
          class="w-40"
          @update:model-value="selectRateWindow"
        />
        <Select
          v-model="coverageTarget"
          :options="coverageOptions"
          :searchable="false"
          :aria-label="t('upstreamBalances.coverageLabel')"
          class="w-[120px]"
        />
        <button
          v-if="hasActiveFilters"
          class="text-xs font-medium text-primary-600 hover:underline dark:text-primary-400"
          @click="resetFilters"
        >{{ t('upstreamBalances.resetFilters') }}</button>
        <button
          v-if="sortKey"
          class="btn btn-secondary px-2.5 py-1 text-xs"
          :title="t('upstreamBalances.groupOrderHint')"
          @click="resetGroupOrder"
        >{{ t('upstreamBalances.groupOrder') }}</button>
      </div>

      <div class="flex flex-wrap items-center justify-between gap-2 text-xs text-muted">
        <span>{{ t('upstreamBalances.runwayBasis') }}</span>
        <button v-if="retestMembers.length" type="button" class="btn btn-secondary btn-sm" @click="retest?.open(retestMembers)">
          {{ t('upstreamBalances.retestPage', { n: retestMembers.length }) }}
        </button>
      </div>
      <HealthRetest ref="retest" />
      <!-- Error -->
      <div
        v-if="error"
        class="card flex items-center gap-3 border-l-4 border-l-red-500 px-4 py-3 text-sm text-red-600 dark:text-red-400"
      >
        <Icon name="exclamationTriangle" size="md" />
        {{ error }}
      </div>

      <p v-if="groupsError" role="alert" class="text-sm text-red-600 dark:text-red-400">{{ t('upstreamBalances.groupsFailed') }}</p>

      <!-- Native table: group-ordered sections, filters, inline rename -->
      <div class="card overflow-hidden lg:flex lg:h-[calc(100vh-17rem)] lg:min-h-[380px] lg:flex-col">
        <DataTable
          ref="tableRef"
          class="[&_table]:min-w-[88rem]"
          :columns="columns"
          :data="tableRows"
          :loading="loading && !overview"
          row-key="channel_key"
          :sticky-first-column="false"
          :server-side-sort="true"
          :cell-rowspan="walletCellRowspan"
          @sort="handleSort"
        >
          <template #before-row="{ row, columnCount }">
            <tr v-if="row.group_first" class="bg-gray-50 dark:bg-dark-800/80">
              <td :colspan="columnCount" class="px-3 py-2">
                <div class="flex items-center gap-6 whitespace-nowrap">
                  <WalletGroupLabel :label="row.group_label" :count="row.group_count" :platform="row.group_platform" />
                  <WalletGroupMetrics v-if="viewMode === 'group' && row.group_id !== null" :group-id="row.group_id" :capacity="groupCapacity.get(row.group_id)" :usage="groupUsage.get(row.group_id)" :capacity-failed="capacityFailed" :usage-failed="usageFailed" />
                </div>
              </td>
            </tr>
          </template>

          <template #before-mobile-row="{ row }">
            <div v-if="row.group_first" class="space-y-2 overflow-x-auto">
              <WalletGroupLabel :label="row.group_label" :count="row.group_count" :platform="row.group_platform" />
              <WalletGroupMetrics v-if="viewMode === 'group' && row.group_id !== null" :group-id="row.group_id" :capacity="groupCapacity.get(row.group_id)" :usage="groupUsage.get(row.group_id)" :capacity-failed="capacityFailed" :usage-failed="usageFailed" />
            </div>
          </template>

          <template #cell-name="{ row }">
            <div class="min-w-0 max-w-[13rem] whitespace-normal text-left">
              <div class="flex flex-wrap items-center gap-1.5">
                <a
                  v-if="overviewSiteURL(row.wallet)"
                  :href="overviewSiteURL(row.wallet)!"
                  target="_blank"
                  rel="noopener noreferrer"
                  class="group inline-flex max-w-full min-w-0 items-start gap-1 font-medium text-gray-900 hover:text-primary-600 hover:underline dark:text-white dark:hover:text-primary-400"
                  :title="t('upstreamBalances.openSite')"
                >
                  <span class="line-clamp-2 min-w-0 break-words" :title="row.wallet.name">{{ row.wallet.name }}</span>
                  <Icon name="arrowRight" size="sm" class="shrink-0 text-gray-300 group-hover:text-primary-500 dark:text-dark-500" />
                </a>
                <span
                  v-else
                  class="line-clamp-2 min-w-0 break-words font-medium text-gray-900 dark:text-white"
                  :title="`${row.wallet.name} · ${t('upstreamBalances.configureSite')}`"
                >{{ row.wallet.name }}</span>
                <span class="rounded px-1.5 py-0.5 text-[11px] font-medium" :class="kindBadge(row.wallet.kind)">{{ kindLabel(row.wallet) }}</span>
                <button
                  v-if="row.wallet.kind === 'candidate'"
                  type="button"
                  class="rounded px-1.5 py-0.5 text-xs font-medium text-primary-600 hover:bg-primary-50 dark:text-primary-400 dark:hover:bg-primary-500/10"
                  @click="openMerge(row.wallet)"
                >{{ t('upstreamBalances.merge') }}</button>
                <span v-if="isIPCandidate(row.wallet)" class="rounded bg-violet-50 px-1.5 py-0.5 text-[11px] text-violet-600 dark:bg-violet-500/10 dark:text-violet-400">{{ t('upstreamBalances.ipLinked') }}</span>
                <button
                  class="rounded p-0.5 text-gray-300 hover:bg-gray-100 hover:text-primary-600 dark:text-dark-500 dark:hover:bg-dark-700 dark:hover:text-primary-400"
                  :title="t('upstreamBalances.rename')"
                  :aria-label="t('upstreamBalances.rename')"
                  @click.stop="openRename(row.wallet)"
                >
                  <Icon name="edit" size="sm" />
                </button>
              </div>
              <div v-if="row.wallet.members.length > 1 || memberHosts(row.wallet).length" class="mt-1 flex flex-wrap items-center gap-x-2 text-xs text-gray-500 dark:text-dark-400">
                <span v-if="viewMode === 'wallet' && row.member_count < row.wallet.members.length">{{ t('upstreamBalances.membersVisible', { visible: row.member_count, total: row.wallet.members.length }) }}</span>
                <span v-else-if="row.wallet.members.length > 1">{{ t('upstreamBalances.members', { count: row.wallet.members.length }) }}</span>
                <span v-if="memberHosts(row.wallet).length" class="max-w-full truncate" :title="memberHosts(row.wallet).join(' · ')">{{ memberHosts(row.wallet)[0] }}</span>
              </div>
              <p v-if="row.wallet.name_stale && row.wallet.suggested_name" class="mt-1 max-w-full truncate text-xs text-amber-600 dark:text-amber-400" :title="t('upstreamBalances.suggestedName', { name: row.wallet.suggested_name })">
                {{ t('upstreamBalances.suggestedName', { name: row.wallet.suggested_name }) }}
              </p>
            </div>
          </template>

          <template #cell-member="{ row }">
            <div v-if="row.member" class="flex min-h-10 min-w-0 flex-col justify-center text-left">
              <p v-if="row.member_index > 0" class="mb-0.5 text-xs text-gray-500 dark:text-dark-400 md:hidden">{{ row.wallet.name }}</p>
              <router-link
                :to="{ path: '/admin/accounts', query: { search: row.member.name } }"
                class="block max-w-[20rem] truncate text-sm leading-5 md:max-w-none text-gray-800 hover:text-primary-600 hover:underline dark:text-dark-100 dark:hover:text-primary-400"
                :title="row.member.name"
              >{{ row.member.name }}</router-link>
              <p class="mt-0.5 flex flex-wrap items-center gap-x-1.5 gap-y-0.5 text-[11px] leading-4 text-gray-500 dark:text-dark-400">
                <span v-if="row.wallet.members.length > 1 && row.member.representative" class="text-primary-600 dark:text-primary-400">{{ t('upstreamBalances.memberRepresentative') }}</span>
                <span :class="row.member.schedulable ? 'text-emerald-700 dark:text-emerald-400' : ''">{{ memberStatusLabel(row.member) }}</span>
                <button v-if="row.member.retest_model" class="text-xs font-medium text-primary hover:underline" type="button"
                  @click="retest?.open([row.member])">{{ t('upstreamBalances.retest') }}</button>
                <span v-if="row.member_group_labels" :title="t('upstreamBalances.memberGroups', { names: row.member_group_labels })">
                  <Icon name="link" size="xs" aria-hidden="true" />
                  <span class="sr-only">{{ t('upstreamBalances.memberGroups', { names: row.member_group_labels }) }}</span>
                </span>
              </p>
            </div>
            <span v-else class="text-gray-500 dark:text-dark-400">—</span>
          </template>

          <template #header-balance="{ column }">
            <span :title="t('upstreamBalances.sortUnitHint')">{{ column.label }}</span>
          </template>

          <template #cell-balance="{ row }">
            <AccountBalanceCell
              :summary="overviewBalanceSummary(row.wallet, balanceNow)"
              :supported="true"
              @configure="openBalance(row.wallet)"
            />
            <span class="sr-only">{{ sourceLabel(row.wallet) }}</span>
          </template>

          <template #cell-capacity="{ row }">
            <div v-if="row.member" class="flex flex-col items-start gap-1">
              <CapacityBadge
                v-if="metricsFor(row)?.concurrency != null"
                class="!text-xs"
                :color-class="capacityClass(row)"
                :current="metricsFor(row)?.current_concurrency ?? '—'"
                :max="metricsFor(row)?.concurrency ?? '—'"
                :tooltip="capacityHint(row)"
              >
                <Icon name="grid" size="sm" class="!h-3 !w-3" />
              </CapacityBadge>
              <span v-else class="text-xs text-gray-500 dark:text-dark-400" :title="capacityHint(row)">
                {{ !metricsFor(row) && channelMetrics.loading.value ? '—' : t('upstreamBalances.metricUnknown') }}
              </span>
              <span v-if="concurrencyIsStale(row) && metricsFor(row)?.current_concurrency != null" class="text-[11px] leading-4 text-amber-700 dark:text-amber-400">
                {{ t('upstreamBalances.metricsStale') }}
              </span>
            </div>
            <span v-else class="text-gray-500 dark:text-dark-400">—</span>
          </template>

          <template #header-usage="{ column }">
            <span :title="t('upstreamBalances.usageWindowHint')">{{ column.label }}</span>
          </template>

          <template #cell-usage="{ row }">
            <div class="flex max-w-full flex-col items-start gap-1 overflow-x-auto md:overflow-visible" :title="usageWindowHint(row)">
              <AccountUsageStatsBadges v-if="metricsFor(row)?.usage" :stats="metricsFor(row)!.usage!" class="flex-nowrap whitespace-nowrap !text-xs [&>span]:shrink-0" />
              <span v-else class="text-xs text-gray-500 dark:text-dark-400">
                {{ !row.member ? '—' : usageFailure(row) || t('common.loading') }}
              </span>
              <span v-if="metricsFor(row)?.usage && usageIsStale(row)" class="text-[11px] leading-4 text-amber-700 dark:text-amber-400">
                {{ usageLastRead(row) }}<template v-if="usageFailure(row)"> · {{ usageFailure(row) }}</template>
              </span>
            </div>
          </template>

          <template #header-rate="{ column }">
            <span class="whitespace-nowrap" :title="t('upstreamBalances.sortUnitHint')">{{ column.label }}</span>
          </template>

          <template #cell-rate="{ row }">
            <div v-if="row.sampling" data-testid="wallet-rate-diagnostic" class="max-w-[11rem] space-y-0.5 whitespace-normal text-xs text-gray-500 dark:text-dark-400">
              <p class="font-medium text-gray-800 dark:text-dark-200">{{ row.sampling.reason }}</p>
              <p v-if="row.sampling.coverage" class="text-balance tabular-nums">{{ row.sampling.coverage }}</p>
              <p v-if="row.sampling.count" class="tabular-nums">{{ row.sampling.count }}</p>
              <p v-if="row.sampling.interruption">{{ row.sampling.interruption }}</p>
            </div>
            <div v-else class="max-w-[8rem] whitespace-normal" :title="runwayHint(row.wallet)">
              <p v-if="observedRate(row.wallet) !== null" class="font-medium tabular-nums text-gray-900 dark:text-white">
                {{ t('upstreamBalances.perHour', { amount: rateText(row.wallet), unit: walletRateUnit(row.wallet) || '' }) }}
              </p>
              <p v-else class="text-gray-500 dark:text-dark-400">—</p>
              <p class="mt-0.5 text-[11px] text-gray-500 dark:text-dark-400">{{ rateCaption(row.wallet) }}</p>
            </div>
          </template>

          <template #cell-hours="{ row }">
            <p v-if="row.wallet.observation" class="max-w-36 whitespace-normal text-xs font-medium text-warning">
              {{ t('upstreamBalances.observation.' + row.wallet.observation) }}
            </p>
            <p v-else-if="row.wallet.runway_tier && walletRunwayHours(row.wallet, balanceNow) !== null" class="text-xs font-semibold text-error">
              {{ t('upstreamBalances.tier', { n: row.wallet.runway_tier }) }}
            </p>
            <div v-if="row.sampling?.alternative" class="max-w-[10rem] whitespace-normal text-xs">
              <p class="text-gray-500 dark:text-dark-400">{{ row.sampling.alternative }}</p>
              <button
                type="button"
                data-testid="wallet-rate-auto"
                class="py-1 text-primary-600 hover:underline disabled:opacity-50 dark:text-primary-400"
                :disabled="loading"
                @click="selectRateWindow(0)"
              >{{ t('upstreamBalances.switchPageToAuto') }}</button>
            </div>
            <p v-else class="font-medium tabular-nums" :class="hoursTone(row.wallet)" :title="row.sampling?.reason ?? runwayHint(row.wallet)">
              {{ row.sampling && !row.sampling.coverage && !walletExhausted(row.wallet, balanceNow) ? '—' : hoursLabel(row.wallet) }}
            </p>
            <div v-if="walletRunwayHours(row.wallet, balanceNow) !== null" class="mt-1.5 h-1.5 w-16 overflow-hidden rounded-full bg-gray-100 dark:bg-dark-700">
              <div
                class="h-full rounded-full transition-all"
                :class="barTone(row.wallet)"
                :style="{ width: coveragePercent(row.wallet, coverageTarget, balanceNow) + '%' }"
              />
            </div>
            <p v-if="walletRunwayHours(row.wallet, balanceNow) !== null" class="mt-1 text-[11px] text-gray-400 dark:text-dark-500">{{ t('upstreamBalances.coverageTarget', { hours: targetHoursLabel(coverageTarget) }) }}</p>
          </template>

          <template #cell-shortfall="{ row }">
            <div class="whitespace-normal">
              <div class="flex flex-wrap gap-x-3 gap-y-0.5 text-xs tabular-nums" :title="row.sampling?.reason ?? runwayHint(row.wallet)">
                <span v-for="hour in targets" :key="hour" class="whitespace-nowrap">
                  <span class="text-gray-500 dark:text-dark-400">{{ targetHoursLabel(hour) }}</span>
                  <span class="ml-1" :class="shortfallTone(shortfallFor(row.wallet, hour, balanceNow))" :title="formatShortfall(shortfallFor(row.wallet, hour, balanceNow), row.wallet.balance?.unit ?? '')">
                    {{ conciseShortfall(shortfallFor(row.wallet, hour, balanceNow)) }}
                  </span>
                </span>
              </div>
              <p v-if="row.wallet.alert_threshold || alertReasons(row.wallet).length" class="mt-0.5 max-w-full truncate text-xs" :class="walletBelowThreshold(row.wallet, balanceNow) || isUrgent(row.wallet) ? 'text-red-600 dark:text-red-400' : 'text-gray-500 dark:text-dark-400'" :title="alertHint(row.wallet)">
                {{ alertLabel(row.wallet) }}
              </p>
              <p v-else class="mt-0.5 text-[11px] text-gray-500 dark:text-dark-400">{{ t('upstreamBalances.noThreshold') }}</p>
            </div>
          </template>

          <template #empty>
            <div class="flex flex-col items-center gap-2 py-6 text-sm text-gray-400 dark:text-dark-500">
              <Icon name="inbox" size="xl" class="h-10 w-10" />
              <span>{{ emptyLabel }}</span>
              <div v-if="rows.length" class="flex flex-wrap justify-center gap-3">
                <button v-if="hasActiveFilters" class="text-primary-600 hover:underline dark:text-primary-400" @click="resetFilters">{{ t('upstreamBalances.resetFilters') }}</button>
                <button v-if="excludedGroups.length" class="text-primary-600 hover:underline dark:text-primary-400" @click="exclusionsOpen = true">{{ t('upstreamBalances.reviewExclusions') }}</button>
              </div>
            </div>
          </template>
        </DataTable>
        <Pagination
          v-if="orderedWallets.length > 0"
          :page="currentPage"
          :page-size="pageSize"
          :total="orderedWallets.length"
          @update:page="goToPage"
          @update:pageSize="handlePageSizeChange"
        />
      </div>
    </div>

    <BaseDialog
      :show="exclusionsOpen"
      :title="t('upstreamBalances.excludeGroup')"
      width="narrow"
      @close="exclusionsOpen = false"
    >
      <p class="mb-3 text-sm text-gray-500 dark:text-dark-400">{{ t('upstreamBalances.exclusionHint') }}</p>
      <p v-if="groupsError" role="alert" class="mb-3 text-sm text-red-600">{{ t('upstreamBalances.groupsFailed') }}</p>
      <div class="max-h-80 overflow-y-auto rounded-lg border border-gray-200 dark:border-dark-700">
        <label
          v-for="option in exclusionOptions"
          :key="option.value"
          class="flex cursor-pointer items-center gap-3 border-b border-gray-100 px-3 py-2.5 last:border-0 hover:bg-gray-50 dark:border-dark-700 dark:hover:bg-dark-800"
        >
          <input v-model="excludedGroups" type="checkbox" :value="option.value" class="h-4 w-4 shrink-0 rounded border-gray-300 text-primary-500 focus:ring-primary-500 dark:border-dark-500" />
          <PlatformIcon v-if="option.platform" :platform="option.platform" size="sm" class="shrink-0" />
          <span v-else class="h-4 w-4 shrink-0" aria-hidden="true" />
          <span class="min-w-0 flex-1 break-words text-sm">{{ option.label }}</span>
          <span class="text-xs tabular-nums text-gray-400">{{ option.count }}</span>
        </label>
      </div>
      <p class="mt-3 text-xs text-gray-400 dark:text-dark-500">{{ t('upstreamBalances.exclusionSharedHint') }}</p>
      <template #footer>
        <button class="btn btn-secondary" :disabled="!excludedGroups.length" @click="excludedGroups = []">{{ t('upstreamBalances.clearExclusions') }}</button>
        <button class="btn btn-primary" @click="exclusionsOpen = false">{{ t('common.close') }}</button>
      </template>
    </BaseDialog>

    <WalletManagementDrawer
      :account="mergeAccount"
      :initial-tab="walletTab"
      :initial-member-ids="mergeMemberIDs"
      @close="mergeAccount = null"
      @changed="load()"
      @reload="load()"
    />

    <BaseDialog
      :show="targetsOpen"
      :title="t('upstreamBalances.targetsLabel')"
      width="narrow"
      @close="targetsOpen = false"
    >
      <p class="mb-4 text-sm text-gray-500 dark:text-dark-400">{{ t('upstreamBalances.targetsHint') }}</p>
      <div class="flex flex-wrap items-center gap-2">
        <button
          v-for="preset in targetPresets"
          :key="preset"
          class="rounded-full border px-2.5 py-0.5 text-xs font-medium tabular-nums transition-colors"
          :class="targets.includes(preset)
            ? 'border-primary-500 bg-primary-50 text-primary-600 dark:bg-primary-500/10 dark:text-primary-400'
            : 'border-gray-200 text-gray-500 hover:border-gray-300 dark:border-dark-600 dark:text-dark-400'"
          :aria-pressed="targets.includes(preset)"
          @click="toggleTarget(preset)"
        >
          {{ targetHoursLabel(preset) }}
        </button>
        <button
          v-for="custom in customTargets"
          :key="custom"
          class="rounded-full border border-primary-500 bg-primary-50 px-2.5 py-0.5 text-xs font-medium tabular-nums text-primary-600 dark:bg-primary-500/10 dark:text-primary-400"
          :title="t('upstreamBalances.removeTarget', { hours: targetHoursLabel(custom) })"
          @click="toggleTarget(custom)"
        >
          {{ targetHoursLabel(custom) }} ×
        </button>
        <input
          v-model="customInput"
          type="number"
          min="0.25"
          max="720"
          step="0.25"
          :placeholder="t('upstreamBalances.customTarget')"
          :aria-label="t('upstreamBalances.customTarget')"
          class="input w-20 py-0.5 text-xs"
          @keyup.enter="addCustomTarget"
        />
        <button class="btn btn-secondary px-2 py-0.5 text-xs" @click="addCustomTarget">
          {{ t('upstreamBalances.addTarget') }}
        </button>
      </div>
      <p class="mt-4 text-xs text-gray-400 dark:text-dark-500">{{ t('upstreamBalances.freshnessHint') }}</p>
      <template #footer>
        <button class="btn btn-primary" @click="targetsOpen = false">{{ t('common.close') }}</button>
      </template>
    </BaseDialog>

    <BaseDialog
      :show="renameKey !== ''"
      :title="t('upstreamBalances.renameTitle')"
      width="narrow"
      @close="closeRename"
    >
      <div class="space-y-3">
        <p class="text-xs text-gray-500 dark:text-dark-400">{{ t('upstreamBalances.renameHint') }}</p>
        <input
          v-model="renameName"
          class="input w-full"
          maxlength="160"
          :disabled="savingThisName"
          :placeholder="renameOriginal"
          @keyup.enter="submitRename"
        />
        <p v-if="renameError" role="alert" class="text-xs text-red-600 dark:text-red-400">{{ renameError }}</p>
        <p v-else-if="savingNameKey" role="status" class="text-xs text-gray-500 dark:text-dark-400">{{ t('common.saving') }}</p>
      </div>
      <template #footer>
        <button class="btn btn-secondary" @click="closeRename">{{ t(savingThisName ? 'common.close' : 'common.cancel') }}</button>
        <button class="btn btn-primary" :disabled="Boolean(savingNameKey) || !renameName.trim()" @click="submitRename">
          {{ t('common.save') }}
        </button>
      </template>
    </BaseDialog>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useIntervalFn } from '@vueuse/core'
import type { AdminGroup, GroupPlatform } from '@/types'
import { adminAPI } from '@/api/admin'
import { getPersistedPageSize } from '@/composables/usePersistedPageSize'
import AppLayout from '@/components/layout/AppLayout.vue'
import Icon from '@/components/icons/Icon.vue'
import PlatformIcon from '@/components/common/PlatformIcon.vue'
import DataTable from '@/components/common/DataTable.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Pagination from '@/components/common/Pagination.vue'
import AccountUsageStatsBadges from '@/components/account/AccountUsageStatsBadges.vue'
import CapacityBadge from '@/components/account/CapacityBadge.vue'
import WalletManagementDrawer from './WalletManagementDrawer.vue'
import HealthRetest from './HealthRetest.vue'
import WalletGroupLabel from './WalletGroupLabel.vue'
import WalletGroupMetrics from './WalletGroupMetrics.vue'
import { useWalletGroupMetrics } from './groupMetrics'
import { useWalletChannelMetrics } from './channelMetrics'
import type { BalanceAccount } from './types'
import SearchInput from '@/components/common/SearchInput.vue'
import Select, { type SelectOption } from '@/components/common/Select.vue'
import type { Column } from '@/components/common/types'
import AccountBalanceCell from './AccountBalanceCell.vue'
import {
  DEFAULT_TARGET_HOURS,
  MAX_TARGET_HOURS,
  balanceOverviewAPI,
  compareOverviewGroups,
  coveragePercent,
  estimateText,
  hasFreshWalletBalance,
  hoursText,
  isIPCandidate,
  memberHosts,
  memberCallingEnabled,
  memberGroupIDs,
  normalizeExcludedGroups,
  overviewBalanceSummary,
  overviewSiteURL,
  normalizeTargetHours,
  primaryGroup,
  rateText,
  walletBelowThreshold,
  walletExhausted,
  walletNoObservedDebit,
  walletObservedRatePerHour,
  walletRateUnit,
  walletRateUnitMismatch,
  walletRunwayHours,
  severityOf,
  shortfallFor,
  targetHoursLabel,
  type OverviewSeverity,
  type WalletOverview,
  type WalletOverviewKind,
  type WalletOverviewMember,
  type WalletOverviewRow
} from './overview'

type FilterKey = 'all' | 'urgent' | 'unknown' | 'attention' | 'candidate'
type StatusFilter = 'all' | 'enabled' | 'disabled' | 'schedulable' | 'unschedulable'

interface GroupOption {
  platform?: GroupPlatform
  value: number
  label: string
  count: number
}

interface DisplayChannel {
  member: WalletOverviewMember
  groups: number[]
}

interface DisplayWallet {
  wallet: WalletOverviewRow
  channels: DisplayChannel[]
  group: AdminGroup | null
}

interface TableRow {
  wallet: WalletOverviewRow
  sampling: ReturnType<typeof samplingDiagnostic>
  channel_key: string
  member: WalletOverviewMember
  member_index: number
  member_count: number
  member_group_labels: string
  group_id: number | null
  group_label: string
  group_platform?: GroupPlatform
  group_first: boolean
  group_count: number
}

interface SavedFilters {
  /** Include is a single group; exclusions persist independently of temporary filters. */
  include: number
  exclude: number[]
  status: StatusFilter
}

const { t, te } = useI18n()

const RATE_HOURS_KEY = 'sources.walletOverview.rateHours'
const TARGETS_STORAGE_KEY = 'sources.walletOverview.targets'
const COVERAGE_STORAGE_KEY = 'sources.walletOverview.coverageTarget'
const FILTERS_STORAGE_KEY = 'sources.walletOverview.filters'
const PRESET_TARGETS = [6, 12, 24, 48]
const DEFAULT_COVERAGE_TARGET = 24
const CHANNEL_COLUMNS = new Set(['member', 'capacity', 'usage'])
const UNGROUPED_FILTER = -1
const STATUS_FILTERS: StatusFilter[] = ['all', 'enabled', 'disabled', 'schedulable', 'unschedulable']
const REASON_KEYS = new Set([
  'balance_exhausted', 'balance_unknown', 'balance_stale', 'recharge_within_24h', 'below_alert_threshold',
  'same_site_not_merged', 'ip_linked_unverified', 'wallet_name_legacy', 'no_balance_source'
])

const overview = ref<WalletOverview | null>(null)
const balanceNow = ref(Date.now())
let overviewReceivedAt = performance.now()

// Use the server clock from the snapshot and advance it while the page is open.
// A failed refresh must not let an old snapshot keep producing a forecast.
function updateBalanceClock() {
  const generatedAt = Date.parse(overview.value?.generated_at ?? '')
  balanceNow.value = Number.isFinite(generatedAt) ? generatedAt + performance.now() - overviewReceivedAt : Date.now()
}
watch(overview, () => {
  overviewReceivedAt = performance.now()
  updateBalanceClock()
}, { flush: 'sync' })
useIntervalFn(updateBalanceClock, 30_000)

const groups = ref<AdminGroup[]>([])
const groupsLoaded = ref(false)
const groupsError = ref(false)
const loading = ref(false)
const error = ref('')
const filter = ref<FilterKey>('all')
const searchInput = ref('')
const search = ref('')
const viewMode = ref<'wallet' | 'group'>(loadViewMode())
function loadViewMode(): 'wallet' | 'group' {
  try { return localStorage.getItem('sources.walletOverview.viewMode') === 'group' ? 'group' : 'wallet' } catch { return 'wallet' }
}
const { capacity: groupCapacity, usage: groupUsage, capacityFailed, usageFailed, refresh: refreshGroupMetrics } = useWalletGroupMetrics(computed(() => viewMode.value === 'group'))
watch(viewMode, value => {
  try { localStorage.setItem('sources.walletOverview.viewMode', value) } catch { /* Optional preference. */ }
  goToPage(1)
})
const page = ref(1)
const pageSize = ref(getPersistedPageSize())
const customInput = ref('')
const targets = ref<number[]>(loadTargets())
const targetsOpen = ref(false)
const rateHours = ref<number>(loadNumericPreference(RATE_HOURS_KEY, [0, 1, 6, 24, 72], 0))
const availableCoverageTargets = computed(() => normalizeTargetHours([...PRESET_TARGETS, ...targets.value]))
const coverageTarget = ref<number>(loadNumericPreference(COVERAGE_STORAGE_KEY, availableCoverageTargets.value, DEFAULT_COVERAGE_TARGET))
const rateWindowOptions = computed<SelectOption[]>(() => [
  { value: 0, label: t('upstreamBalances.rateAuto') },
  ...[1, 6, 24, 72].map(value => ({ value, label: t('upstreamBalances.rateWindowOption', { hours: value }) }))
])
const coverageOptions = computed<SelectOption[]>(() => availableCoverageTargets.value
  .map(value => ({ value, label: t('upstreamBalances.coverageOption', { hours: value }) })))
function loadNumericPreference(key: string, allowed: number[], fallback: number): number {
  try {
    const raw = localStorage.getItem(key)
    if (raw !== null && allowed.includes(Number(raw))) return Number(raw)
  } catch { /* Use defaults if browser storage is unavailable. */ }
  return fallback
}
function saveNumericPreference(key: string, value: number) {
  try { localStorage.setItem(key, String(value)) } catch { /* Preferences are optional. */ }
}
function selectRateWindow(value: unknown) {
  if (typeof value === 'number') void load(true, value)
}
watch(coverageTarget, value => saveNumericPreference(COVERAGE_STORAGE_KEY, value), { immediate: true })
const exclusionsOpen = ref(false)
const mergeAccount = ref<BalanceAccount | null>(null)
const walletTab = ref<'alerts' | 'members' | 'query'>('query')
const mergeMemberIDs = ref<number[]>([])
const savedFilters = loadFilters()
const includeGroup = ref<number>(savedFilters.include)
const excludedGroups = ref<number[]>(savedFilters.exclude)
const statusFilter = ref<StatusFilter>(savedFilters.status)
const sortKey = ref('')
const sortOrder = ref<'asc' | 'desc'>('asc')
const tableRef = ref<InstanceType<typeof DataTable> | null>(null)
const renameKey = ref('')
const renameOriginal = ref('')
const renameName = ref('')
const renameError = ref('')
const savingNameKey = ref('')
const savingThisName = computed(() => renameKey.value !== '' && renameKey.value === savingNameKey.value)
let renameDialog = 0
let disposed = false
let groupRequest = 0
let controller: AbortController | null = null
let namesSavedDuringLoad: Map<string, string> | null = null
let timer: ReturnType<typeof setInterval> | undefined

function loadTargets(): number[] {
  try {
    const raw = localStorage.getItem(TARGETS_STORAGE_KEY)
    if (raw) {
      const parsed = JSON.parse(raw) as unknown
      if (Array.isArray(parsed)) {
        const cleaned = normalizeTargetHours(parsed.filter((v): v is number => typeof v === 'number'))
        if (cleaned.length > 0) return cleaned
      }
    }
  } catch {
    // Fall through to defaults; a corrupt preference must not break the page.
  }
  return [...DEFAULT_TARGET_HOURS]
}

function loadFilters(): SavedFilters {
  const empty: SavedFilters = { include: 0, exclude: [], status: 'all' }
  try {
    const raw = localStorage.getItem(FILTERS_STORAGE_KEY)
    if (!raw) return empty
    const parsed = JSON.parse(raw) as Partial<SavedFilters>
    const group = (value: unknown): number =>
      typeof value === 'number' && Number.isInteger(value) ? value : 0
    return {
      include: group(parsed.include),
      exclude: normalizeExcludedGroups(parsed.exclude),
      status: STATUS_FILTERS.includes(parsed.status as StatusFilter) ? parsed.status as StatusFilter : 'all'
    }
  } catch {
    return empty
  }
}

function persistFilters() {
  try {
    localStorage.setItem(FILTERS_STORAGE_KEY, JSON.stringify({
      include: includeGroup.value,
      exclude: excludedGroups.value,
      status: statusFilter.value
    }))
  } catch {
    // Storage can be unavailable in private browsing; the selection still works in memory.
  }
}

watch(targets, (value) => {
  if (!availableCoverageTargets.value.includes(coverageTarget.value)) coverageTarget.value = DEFAULT_COVERAGE_TARGET
  try {
    localStorage.setItem(TARGETS_STORAGE_KEY, JSON.stringify(value))
  } catch {
    // Storage can be unavailable in private browsing; the selection still works in memory.
  }
}, { deep: true })

watch([includeGroup, excludedGroups, statusFilter], persistFilters, { deep: true })

const targetPresets = PRESET_TARGETS
const customTargets = computed(() => targets.value.filter((hour) => !PRESET_TARGETS.includes(hour)))

function toggleTarget(hours: number) {
  const next = targets.value.includes(hours)
    ? targets.value.filter((value) => value !== hours)
    : normalizeTargetHours([...targets.value, hours])
  // Keep a target when removing the last custom value; the shortfall column needs one.
  if (next.length) targets.value = next
  else if (!PRESET_TARGETS.includes(hours)) targets.value = [DEFAULT_COVERAGE_TARGET]
}

function addCustomTarget() {
  const value = Number(customInput.value)
  if (!Number.isFinite(value) || value < 0.25 || value > MAX_TARGET_HOURS) return
  targets.value = normalizeTargetHours([...targets.value, value])
  customInput.value = ''
}

const generatedLabel = computed(() => overview.value ? absoluteTime(overview.value.generated_at) : '')
const refreshMinutes = computed(() => Math.max(1, Math.round((overview.value?.refresh_every_seconds ?? 300) / 60)))

async function load(showSpinner = true, requestedHours = rateHours.value) {
  if (disposed) return
  controller?.abort()
  const requestController = new AbortController()
  const savedNames = new Map<string, string>()
  controller = requestController
  namesSavedDuringLoad = savedNames
  if (showSpinner) loading.value = true
  error.value = ''
  try {
    const result = await balanceOverviewAPI.overview(requestController.signal, requestedHours)
    if (controller === requestController) {
      for (const row of result.rows ?? []) {
        const name = savedNames.get(row.key)
        if (name !== undefined) applySavedName(row, name)
      }
      // Keep the selector and saved preference in sync with the last successful response.
      const appliedHours = result.rate_hours ?? requestedHours
      if (rateHours.value !== appliedHours) {
        rateHours.value = appliedHours
        saveNumericPreference(RATE_HOURS_KEY, appliedHours)
      }
      overview.value = result
    }
  } catch (err) {
    if ((err as { name?: string }).name === 'CanceledError' || (err as { name?: string }).name === 'AbortError') return
    if (controller !== requestController) return
    const status = (err as { response?: { status?: number } }).response?.status
    error.value = t(status === 503 ? 'upstreamBalances.unavailable' : 'upstreamBalances.loadFailed')
  } finally {
    if (controller === requestController) {
      namesSavedDuringLoad = null
      loading.value = false
    }
  }
}

async function loadGroups() {
  const request = ++groupRequest
  try {
    const result = await adminAPI.groups.getAllIncludingInactive()
    if (disposed || request !== groupRequest) return
    groups.value = result
    groupsLoaded.value = true
    groupsError.value = false
  } catch {
    if (disposed || request !== groupRequest) return
    groupsError.value = true
  }
}

function scheduleRefresh() {
  if (timer) clearInterval(timer)
  const seconds = Math.max(60, overview.value?.refresh_every_seconds ?? 300)
  timer = setInterval(() => {
    if (!loading.value && document.visibilityState === 'visible') void load(false)
  }, seconds * 1000)
}

onMounted(async () => {
  await Promise.all([load(), loadGroups()])
  if (disposed) return
  sanitizeFilters()
  scheduleRefresh()
})

onBeforeUnmount(() => {
  disposed = true
  renameDialog++
  controller?.abort()
  controller = null
  if (timer) clearInterval(timer)
})

const rows = computed(() => overview.value?.rows ?? [])
const groupsByID = computed(() => new Map(groups.value.map((group) => [group.id, group])))

const linkedWalletCounts = computed(() => {
  const counts = new Map<number, number>()
  for (const row of rows.value) {
    const ids = new Set(row.members.flatMap(member => {
      const groups = memberGroupIDs(member)
      return groups.length ? groups : [UNGROUPED_FILTER]
    }))
    for (const id of ids) counts.set(id, (counts.get(id) ?? 0) + 1)
  }
  return counts
})

const groupOptions = computed<GroupOption[]>(() => {
  const counts = linkedWalletCounts.value
  const ungrouped = counts.get(UNGROUPED_FILTER) ?? 0
  const options = groups.value
    .filter((group) => (counts.get(group.id) ?? 0) > 0 || group.id === includeGroup.value)
    .sort((a, b) => a.sort_order - b.sort_order || a.id - b.id)
    .map((group) => ({ value: group.id, label: group.name, count: counts.get(group.id) ?? 0 }))
  if (ungrouped > 0 || includeGroup.value === UNGROUPED_FILTER) {
    options.push({ value: UNGROUPED_FILTER, label: t('upstreamBalances.ungrouped'), count: ungrouped })
  }
  return options
})

// Use the complete group list, so temporarily empty groups stay excluded.
const exclusionOptions = computed<GroupOption[]>(() => [
  ...[...groups.value].sort((a, b) => a.sort_order - b.sort_order || a.id - b.id).map((group) => ({
    value: group.id,
    platform: group.platform,
    label: group.name,
    count: linkedWalletCounts.value.get(group.id) ?? 0
  })),
  { value: UNGROUPED_FILTER, label: t('upstreamBalances.ungrouped'), count: linkedWalletCounts.value.get(UNGROUPED_FILTER) ?? 0 }
])

const excludedGroupNames = computed(() => exclusionOptions.value
  .filter((option) => excludedGroups.value.includes(option.value)).map((option) => option.label).join(' / '))

function sanitizeFilters() {
  // A failed group request must never erase a persisted exclusion list.
  if (!groupsLoaded.value) return
  const valid = new Set([UNGROUPED_FILTER, ...groups.value.map((group) => group.id)])
  if (includeGroup.value && !valid.has(includeGroup.value)) includeGroup.value = 0
  excludedGroups.value = excludedGroups.value.filter((id) => valid.has(id))
}

const groupSelectOptions = computed<SelectOption[]>(() => [
  { value: 0, label: t('upstreamBalances.groupAll') },
  ...groupOptions.value.map((option) => ({ value: option.value, label: option.label }))
])

const STATUS_LABEL_KEYS: Record<StatusFilter, string> = {
  all: 'upstreamBalances.statusAll',
  enabled: 'upstreamBalances.statusEnabled',
  disabled: 'upstreamBalances.statusDisabled',
  schedulable: 'upstreamBalances.statusSchedulable',
  unschedulable: 'upstreamBalances.statusUnschedulable'
}

const statusSelectOptions = computed<SelectOption[]>(() =>
  STATUS_FILTERS.map((value) => ({ value, label: t(STATUS_LABEL_KEYS[value]) }))
)

const hasActiveFilters = computed(() => Boolean(
  search.value.trim() || includeGroup.value || statusFilter.value !== 'all' || filter.value !== 'all'
))

function normalizeGroupValue(value: string | number | boolean | null): number {
  return typeof value === 'number' && Number.isInteger(value) ? value : 0
}

function applyStatusFilter(value: string | number | boolean | null) {
  statusFilter.value = STATUS_FILTERS.includes(value as StatusFilter) ? value as StatusFilter : 'all'
}

function applySearch(value: string) {
  if (value === searchInput.value) search.value = value
}

function resetFilters() {
  searchInput.value = ''
  search.value = ''
  includeGroup.value = 0
  statusFilter.value = 'all'
  filter.value = 'all'
}

function openBalance(row: WalletOverviewRow, tab: 'alerts' | 'query' = 'query') {
  const member = row.members.find((item) => item.representative) ?? row.members[0]
  if (!member) return
  walletTab.value = tab
  mergeMemberIDs.value = []
  mergeAccount.value = { id: member.account_id, name: member.name, type: member.type, platform: member.platform }
}

function openMerge(row: WalletOverviewRow) {
  if (row.kind !== 'candidate') return
  const member = row.members.find((item) => item.representative) ?? row.members[0]
  if (!member) return
  walletTab.value = 'members'
  mergeMemberIDs.value = row.members.map((item) => item.account_id)
  mergeAccount.value = { id: member.account_id, name: member.name, type: member.type, platform: member.platform }
}

function matchesStatusFilter(member: WalletOverviewMember): boolean {
  switch (statusFilter.value) {
    case 'enabled': return memberCallingEnabled(member) && member.schedulable
    case 'disabled': return !memberCallingEnabled(member)
    case 'schedulable': return member.schedulable
    case 'unschedulable': return !member.schedulable
    default: return true
  }
}

const baseRows = computed<DisplayWallet[]>(() => {
  const query = search.value.trim().toLowerCase()
  const include = includeGroup.value
  const excluded = new Set(excludedGroups.value)
  return rows.value.flatMap(wallet => {
    const walletMatches = !query || [wallet.name, wallet.suggested_name ?? '', overviewSiteURL(wallet) ?? '', ...memberHosts(wallet)]
      .some(value => value.toLowerCase().includes(query))
    const channels = wallet.members.flatMap(member => {
      if (!matchesStatusFilter(member) || (!walletMatches && !member.name.toLowerCase().includes(query))) return []
      const memberships = memberGroupIDs(member)
      const visible = (memberships.length ? memberships : [UNGROUPED_FILTER]).filter(id => !excluded.has(id))
      if (!visible.length || (include !== 0 && !visible.includes(include))) return []
      return [{ member, groups: visible }]
    })
    if (!channels.length) return []
    const group = primaryGroup(channels.flatMap(channel => channel.groups), groupsByID.value, include)
    return [{ wallet, channels, group }]
  })
})

const tabs = computed(() => [
  { key: 'all' as FilterKey, label: t('upstreamBalances.filterAll'), count: baseRows.value.length },
  { key: 'urgent' as FilterKey, label: t('upstreamBalances.filterUrgent'), count: baseRows.value.filter(({ wallet }) => isUrgent(wallet)).length },
  { key: 'unknown' as FilterKey, label: t('upstreamBalances.filterUnknown'), count: baseRows.value.filter(({ wallet }) => severity(wallet) === 'unknown').length },
  { key: 'attention' as FilterKey, label: t('upstreamBalances.summaryAttention'), count: baseRows.value.filter(({ wallet }) => needsAttention(wallet)).length },
  { key: 'candidate' as FilterKey, label: t('upstreamBalances.filterCandidate'), count: baseRows.value.filter(({ wallet }) => wallet.kind === 'candidate').length }
])

const filteredRows = computed(() => {
  const list = baseRows.value
  if (filter.value === 'urgent') return list.filter(({ wallet }) => isUrgent(wallet))
  if (filter.value === 'unknown') return list.filter(({ wallet }) => severity(wallet) === 'unknown')
  if (filter.value === 'attention') return list.filter(({ wallet }) => needsAttention(wallet))
  if (filter.value === 'candidate') return list.filter(({ wallet }) => wallet.kind === 'candidate')
  return list
})

const emptyLabel = computed(() => {
  if (rows.value.length > 0) return t('upstreamBalances.noMatches')
  return t('upstreamBalances.empty')
})

function balanceValue(row: WalletOverviewRow): number | null {
  const raw = row.balance?.remaining
  if (!raw) return null
  const value = Number(raw)
  return Number.isFinite(value) ? value : null
}

function columnValue(row: WalletOverviewRow, key: string): string | number | null {
  switch (key) {
    case 'name': return row.name.toLocaleLowerCase()
    case 'balance': return balanceValue(row)
    case 'rate': return observedRate(row)
    case 'hours': return walletRunwayHours(row, balanceNow.value)
    default: return null
  }
}

function sortByColumn(list: DisplayWallet[], key: string, order: 'asc' | 'desc'): DisplayWallet[] {
  const sign = order === 'desc' ? -1 : 1
  return list
    .map((row, index) => ({ row, index }))
    .sort((a, b) => {
      const left = columnValue(a.row.wallet, key)
      const right = columnValue(b.row.wallet, key)
      if (left === null && right === null) return a.index - b.index
      if (left === null) return 1
      if (right === null) return -1
      if (key === 'balance' || key === 'rate') {
        const leftUnit = (key === 'balance' ? a.row.wallet.balance?.unit : walletRateUnit(a.row.wallet))?.trim() ?? ''
        const rightUnit = (key === 'balance' ? b.row.wallet.balance?.unit : walletRateUnit(b.row.wallet))?.trim() ?? ''
        if (leftUnit !== rightUnit) {
          if (!leftUnit) return 1
          if (!rightUnit) return -1
          return leftUnit.localeCompare(rightUnit)
        }
      }
      const cmp = typeof left === 'number' && typeof right === 'number'
        ? left - right
        : String(left).localeCompare(String(right), undefined, { numeric: true, sensitivity: 'base' })
      return cmp !== 0 ? sign * cmp : a.index - b.index
    })
    .map((item) => item.row)
}

const orderedWallets = computed(() => {
  const sorted = sortKey.value
    ? sortByColumn(filteredRows.value, sortKey.value, sortOrder.value)
    : [...filteredRows.value]
  if (viewMode.value === 'wallet') return sortKey.value ? sorted : sorted.sort((a, b) => compareOverviewGroups(a.group, b.group))
  // Each group-channel occurrence is a row; wallet identity and amounts stay canonical.
  return sorted.flatMap(({ wallet, channels }) => channels.flatMap(channel => {
    const ids = includeGroup.value ? [includeGroup.value] : [...new Set(channel.groups.map(id => groupsByID.value.has(id) ? id : UNGROUPED_FILTER))]
    return ids.map(id => ({ wallet, channels: [channel], group: groupsByID.value.get(id) ?? null }))
  })).sort((a, b) => compareOverviewGroups(a.group, b.group))
})
const currentPage = computed(() => Math.min(page.value, Math.max(1, Math.ceil(orderedWallets.value.length / pageSize.value))))
watch(currentPage, value => { page.value = value })
watch([search, includeGroup, excludedGroups, statusFilter, filter], () => goToPage(1), { deep: true })

const pageWallets = computed(() => {
  const start = (currentPage.value - 1) * pageSize.value
  return orderedWallets.value.slice(start, start + pageSize.value)
})
const walletGroupCounts = computed(() => {
  const counts = new Map<number | null, number>()
  for (const { group } of orderedWallets.value) {
    const id = group?.id ?? null
    counts.set(id, (counts.get(id) ?? 0) + 1)
  }
  return counts
})

const retest = ref<InstanceType<typeof HealthRetest>>()
const retestMembers = computed(() => Array.from(new Map(tableRows.value.filter(row => row.member.retest_model)
  .map(row => [row.member.account_id, row.member])).values()))

const tableRows = computed<TableRow[]>(() => {
  let previous: number | null | undefined
  return pageWallets.value.flatMap(({ wallet, channels, group }) => {
    const groupID = group?.id ?? null
    const first = groupID !== previous
    previous = groupID
    const sampling = samplingDiagnostic(wallet)
    return channels.map(({ member, groups }, index) => ({
      wallet,
      sampling,
      channel_key: JSON.stringify([wallet.key, member.account_id, viewMode.value === 'group' ? groupID : null]),
      member,
      member_index: index,
      member_count: channels.length,
      member_group_labels: memberGroupLabels(groups, sortKey.value && viewMode.value === 'wallet' ? null : groupID),
      group_id: groupID,
      group_label: group?.name ?? t('upstreamBalances.ungrouped'),
      group_platform: group?.platform,
      group_first: (viewMode.value === 'group' || !sortKey.value) && first && index === 0,
      group_count: walletGroupCounts.value.get(groupID) ?? 0
    }))
  })
})

function walletCellRowspan(row: TableRow, column: Column) {
  if (viewMode.value === 'group' || CHANNEL_COLUMNS.has(column.key)) return 1
  return row.member_index === 0 ? row.member_count : 0
}

const pageMemberIDs = computed(() => [...new Set(pageWallets.value.flatMap(({ channels }) => channels.map(({ member }) => member.account_id)))].sort((a, b) => a - b))
const channelMetrics = useWalletChannelMetrics(pageMemberIDs)
const metricsReadClock = ref(Date.now())
useIntervalFn(() => { metricsReadClock.value = Date.now() }, 10_000)
const usageDateFormats = new Map<string, Intl.DateTimeFormat>()
function usageWindowHint(row: TableRow) {
  const window = metricsFor(row)?.usageWindow
  return window
    ? t('upstreamBalances.usageWindowPeriod', {
        start: usageWindowTime(window.window_start, window.timezone),
        end: usageWindowTime(window.window_end, window.timezone),
        timezone: window.timezone
      })
    : t('upstreamBalances.usageWindowHint')
}

function usageLastRead(row: TableRow) {
  const window = metricsFor(row)?.usageWindow
  return window
    ? t('upstreamBalances.usageLastRead', { time: usageWindowTime(window.window_end, window.timezone, true) })
    : t('upstreamBalances.metricsStale')
}

function usageWindowTime(iso: string, timezone: string, timeOnly = false) {
  const date = new Date(iso)
  if (!Number.isFinite(date.getTime())) return iso
  try {
    const key = `${timezone}/${timeOnly}`
    if (!usageDateFormats.has(key)) {
      usageDateFormats.set(key, new Intl.DateTimeFormat(undefined, {
        dateStyle: timeOnly ? undefined : 'short', timeStyle: 'medium', timeZone: timezone
      }))
    }
    return usageDateFormats.get(key)!.format(date)
  } catch {
    return iso
  }
}

async function refreshOverview() {
  await Promise.all([load(), channelMetrics.refresh(), loadGroups(), refreshGroupMetrics()])
  if (!disposed) sanitizeFilters()
}

function goToPage(value: number) {
  page.value = value
  void nextTick(() => {
    const element = tableRef.value?.tableWrapperEl
    if (element) element.scrollTop = 0
  })
}

function handlePageSizeChange(size: number) {
  pageSize.value = size
  goToPage(1)
}

function handleSort(key: string, order: 'asc' | 'desc') {
  sortKey.value = key
  sortOrder.value = order
  goToPage(1)
}

function resetGroupOrder() {
  sortKey.value = ''
  sortOrder.value = 'asc'
  tableRef.value?.clearSort()
  goToPage(1)
}

const columns = computed<Column[]>(() => [
  { key: 'name', label: t('upstreamBalances.colUpstream'), sortable: true, class: 'min-w-[180px] !whitespace-normal !py-3' },
  { key: 'member', label: t('upstreamBalances.colMember'), class: 'w-[30%] min-w-[320px] !whitespace-nowrap !py-3' },
  { key: 'capacity', label: t('upstreamBalances.colCapacity'), class: 'min-w-[100px] !py-3' },
  { key: 'usage', label: t('upstreamBalances.colUsage'), class: 'w-px min-w-[260px] !whitespace-nowrap !py-3' },
  { key: 'balance', label: t('upstreamBalances.colBalance'), sortable: true, class: 'min-w-[140px] !whitespace-normal !py-3' },
  { key: 'rate', label: t('upstreamBalances.colRate'), sortable: true, class: 'min-w-[160px] !whitespace-normal !py-3' },
  { key: 'hours', label: t('upstreamBalances.colHours'), sortable: true, class: 'min-w-[130px] !py-3' },
  { key: 'shortfall', label: t('upstreamBalances.colShortfall'), class: 'min-w-[220px] !whitespace-normal !py-3' }
])

function isUrgent(row: WalletOverviewRow) {
  const hours = walletRunwayHours(row, balanceNow.value)
  return walletExhausted(row, balanceNow.value) || (hours !== null && hours < 24)
}

function isUnknown(row: WalletOverviewRow) {
  return !hasFreshWalletBalance(row, balanceNow.value)
}

function needsAttention(row: WalletOverviewRow) {
  return severity(row) === 'unknown' || severity(row) === 'critical'
}

function metricsFor(row: TableRow) {
  return row.member ? channelMetrics.byID.value[row.member.account_id] : undefined
}

function capacityClass(row: TableRow) {
  const metrics = metricsFor(row)
  const current = metrics?.current_concurrency
  const limit = metrics?.concurrency
  if (current != null && !concurrencyIsStale(row)) {
    if (limit != null && limit > 0 && current >= limit) return 'bg-red-100 text-red-700 dark:bg-red-900/30 dark:text-red-400'
    if (current > 0) return 'bg-yellow-100 text-yellow-700 dark:bg-yellow-900/30 dark:text-yellow-400'
  }
  return 'bg-gray-100 text-gray-600 dark:bg-gray-800 dark:text-gray-400'
}

function capacityHint(row: TableRow) {
  const metrics = metricsFor(row)
  if (!metrics && channelMetrics.loading.value) return t('common.loading')
  if (metrics?.current_concurrency == null || concurrencyIsStale(row)) return t('upstreamBalances.capacityUnavailable')
  return t('upstreamBalances.capacityHint')
}

function usageFailure(row: TableRow) {
  const metrics = metricsFor(row)
  if (!metrics?.usageFailed) return ''
  return metrics.usage_error_reason === 'timeout'
    ? t('upstreamBalances.usageTimeout')
    : t('upstreamBalances.usageUnavailable')
}

function usageIsStale(row: TableRow) {
  const metrics = metricsFor(row)
  return metrics?.usageFailed || typeof metrics?.usageReadAt !== 'number' ||
    metricsReadClock.value - metrics.usageReadAt > 120_000
}

function concurrencyIsStale(row: TableRow) {
  const metrics = metricsFor(row)
  return metrics?.concurrencyFailed || typeof metrics?.concurrencyReadAt !== 'number' ||
    metricsReadClock.value - metrics.concurrencyReadAt > 35_000
}

function memberGroupLabels(groups: number[], shownGroupID: number | null) {
  return groups
    .flatMap(id => id === shownGroupID ? [] : groupsByID.value.get(id)?.name ?? [])
    .join(' · ')
}

function memberStatusLabel(member: WalletOverviewMember): string {
  if (!memberCallingEnabled(member)) return t('upstreamBalances.memberPaused')
  if (member.schedulable) return t('upstreamBalances.memberSchedulable')
  return t('upstreamBalances.memberTemporarilyUnavailable')
}

function severity(row: WalletOverviewRow): OverviewSeverity {
  return severityOf(row, balanceNow.value)
}

const SEVERITY_BAR: Record<OverviewSeverity, string> = {
  critical: 'bg-red-500',
  warning: 'bg-amber-400',
  healthy: 'bg-emerald-500',
  unknown: 'bg-gray-400 dark:bg-dark-500'
}
const SEVERITY_TEXT: Record<OverviewSeverity, string> = {
  critical: 'text-red-600 dark:text-red-400',
  warning: 'text-amber-600 dark:text-amber-400',
  healthy: 'text-emerald-600 dark:text-emerald-400',
  unknown: 'text-gray-400 dark:text-dark-500'
}

function barTone(row: WalletOverviewRow) {
  return SEVERITY_BAR[severity(row)]
}
function hoursTone(row: WalletOverviewRow) {
  return SEVERITY_TEXT[severity(row)]
}

const KIND_BADGES: Record<WalletOverviewKind, string> = {
  wallet: 'bg-emerald-50 text-emerald-600 dark:bg-emerald-500/10 dark:text-emerald-400',
  candidate: 'bg-violet-50 text-violet-600 dark:bg-violet-500/10 dark:text-violet-400',
  account: 'bg-gray-100 text-gray-500 dark:bg-dark-700 dark:text-dark-300'
}

function kindBadge(kind: WalletOverviewKind) {
  return KIND_BADGES[kind]
}

function kindLabel(row: WalletOverviewRow) {
  return row.kind === 'candidate'
    ? t('upstreamBalances.kindCandidate')
    : row.kind === 'wallet' && row.members.length > 1
      ? t('upstreamBalances.kindWallet')
      : t('upstreamBalances.kindAccount')
}



function hoursLabel(row: WalletOverviewRow) {
  if (walletExhausted(row, balanceNow.value)) return t('upstreamBalances.exhausted')
  const text = hoursText(row, balanceNow.value)
  if (text === null) {
    if (row.kind === 'candidate' || isUnknown(row) || walletNoObservedDebit(row, balanceNow.value)) return '—'
    if (row.rate_source === 'measured' && walletRateUnitMismatch(row)) return t('upstreamBalances.rateUnitMismatch')
    return t('upstreamBalances.runwayPending')
  }
  if (text === '<1') return t('upstreamBalances.hoursLessThanOne')
  return text.endsWith('d')
    ? t('upstreamBalances.daysValue', { days: text.slice(0, -1) })
    : t('upstreamBalances.hoursValue', { hours: text })
}

function observedRate(row: WalletOverviewRow): number | null {
  return walletObservedRatePerHour(row, balanceNow.value)
}

function samplingDiagnostic(row: WalletOverviewRow) {
  const d = row.rate_diagnostic
  if (!d || row.kind === 'candidate' || isUnknown(row) || row.rate_source === 'measured') return null
  const reason = `upstreamBalances.sampling.${d.reason}`
  if (!te(reason)) return null

  const interruption = `upstreamBalances.interruption.${d.break_reason}`
  const shortWindow = d.auto_window_hours
  const showProgress = d.reason === 'insufficient_coverage' || d.reason === 'insufficient_samples'
  return {
    reason: t(reason),
    // Do not round an incomplete interval up to the minimum.
    coverage: showProgress ? t('upstreamBalances.samplingCoverage', {
      window: d.window_hours,
      duration: targetHoursLabel(Math.floor(d.sample_hours * 100) / 100),
      required: targetHoursLabel(d.required_hours)
    }) : '',
    count: showProgress && d.sample_count < d.required_samples
      ? t('upstreamBalances.samplingCount', { count: d.sample_count, required: d.required_samples }) : '',
    interruption: d.break_reason && te(interruption) ? t(interruption) : '',
    alternative: showProgress && shortWindow && [1, 6, 24].includes(shortWindow) && shortWindow < rateHours.value && d.window_hours === rateHours.value
      ? t('upstreamBalances.availableWindow', { hours: shortWindow }) : ''
  }
}

function rateCaption(row: WalletOverviewRow) {
  if (row.kind === 'candidate' || isUnknown(row)) return t('upstreamBalances.noRate')
  if (observedRate(row) === null) return t('upstreamBalances.runwayPending')
  if (walletNoObservedDebit(row, balanceNow.value)) return t('upstreamBalances.noConsumption')
  const sample = row.sample_hours
  return sample !== undefined && Number.isFinite(sample) && sample > 0
    ? t('upstreamBalances.rateSampleCaption', { window: row.rate_window ?? '—', duration: targetHoursLabel(sample) })
    : t('upstreamBalances.rateSampleUnknown')
}

function runwayHint(row: WalletOverviewRow) {
  if (row.kind === 'candidate') return t('upstreamBalances.runwayCandidateHint')
  if (isUnknown(row)) return t('upstreamBalances.runwayBalanceHint')
  if (row.rate_source === 'measured' && walletRateUnitMismatch(row)) {
    return t('upstreamBalances.rateUnitMismatchHint', { balanceUnit: row.balance?.unit, rateUnit: walletRateUnit(row) })
  }
  if (walletNoObservedDebit(row, balanceNow.value)) return t('upstreamBalances.runwayNoDebitHint')
  if (walletRunwayHours(row, balanceNow.value) === null) return t('upstreamBalances.runwayPendingHint')
  return t('upstreamBalances.rateSampleHint', { window: row.rate_window ?? '—', coverage: row.sample_hours ? targetHoursLabel(row.sample_hours) : '—' })
}

function sourceLabel(row: WalletOverviewRow) {
  switch (row.balance?.source) {
    case 'portal': return t('upstreamBalances.sourcePortal')
    case 'automatic': return t('upstreamBalances.sourceAutomatic')
    default: return t('upstreamBalances.sourceNone')
  }
}

function formatShortfall(value: number | null, unit: string) {
  if (value === null) return '—'
  return value <= 0 ? t('upstreamBalances.covered') : `+${estimateText(value)} ${unit}`.trim()
}

function conciseShortfall(value: number | null) {
  if (value === null) return '—'
  return value <= 0 ? '✓' : `+${estimateText(value)}`
}

function shortfallTone(value: number | null) {
  if (value === null) return 'text-gray-500 dark:text-dark-400'
  if (value <= 0) return 'text-emerald-600 dark:text-emerald-400'
  return 'font-medium text-red-600 dark:text-red-400'
}

function alertReasons(row: WalletOverviewRow) {
  return (row.reasons ?? []).filter((reason) => {
    if (reason === 'ip_linked_unverified') return isIPCandidate(row)
    if (reason === 'recharge_within_24h') return isUrgent(row)
    if (reason === 'below_alert_threshold') return walletBelowThreshold(row, balanceNow.value)
    return reason !== 'no_consumption'
  })
}

function thresholdLabel(row: WalletOverviewRow) {
  return row.alert_threshold ? t('upstreamBalances.thresholdValue', { amount: row.alert_threshold, unit: row.alert_unit || '' }) : ''
}

function alertLabel(row: WalletOverviewRow) {
  if (row.observation === 'querying') return t('upstreamBalances.observation.querying')
  const reasons = alertReasons(row)
  if (walletBelowThreshold(row, balanceNow.value)) return t('upstreamBalances.belowThreshold')
  if (walletExhausted(row, balanceNow.value)) return t('upstreamBalances.exhausted')
  if (isUrgent(row)) return reasonText('recharge_within_24h')
  return thresholdLabel(row) || (reasons[0] ? reasonText(reasons[0]) : t('upstreamBalances.noThreshold'))
}

function alertHint(row: WalletOverviewRow) {
  if (row.observation === 'querying') return t('upstreamBalances.observation.querying')
  return [thresholdLabel(row), ...alertReasons(row).map(reasonText)].filter(Boolean).join(' · ')
}

function reasonText(reason: string) {
  return REASON_KEYS.has(reason) ? t(`upstreamBalances.reason.${reason}`) : reason
}



function openRename(row: WalletOverviewRow) {
  renameDialog++
  renameKey.value = row.key
  renameOriginal.value = row.name
  renameName.value = row.name
  renameError.value = ''
}

function closeRename() {
  renameDialog++
  renameKey.value = ''
  renameName.value = ''
  renameError.value = ''
}

function applySavedName(row: WalletOverviewRow, name: string) {
  row.name = name
  row.name_stale = false
  row.reasons = row.reasons?.filter(reason => reason !== 'wallet_name_legacy')
}

async function submitRename() {
  const name = renameName.value.trim()
  const key = renameKey.value
  if (!key || !name || savingNameKey.value) return
  const dialog = renameDialog
  savingNameKey.value = key
  renameError.value = ''
  try {
    await balanceOverviewAPI.rename(key, name)
    // Keep this name if a poll started before the write returns the old label.
    namesSavedDuringLoad?.set(key, name)
    const row = overview.value?.rows.find(row => row.key === key)
    if (row) applySavedName(row, name)
    if (dialog === renameDialog) closeRename()
  } catch {
    if (dialog === renameDialog) renameError.value = t('upstreamBalances.renameFailed')
  } finally {
    savingNameKey.value = ''
  }
}

function absoluteTime(iso: string | undefined) {
  if (!iso) return '—'
  const date = new Date(iso)
  if (!Number.isFinite(date.getTime())) return '—'
  return date.toLocaleString(undefined, {
    month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit'
  })
}
</script>
