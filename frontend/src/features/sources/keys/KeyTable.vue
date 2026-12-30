<template>
  <DataTable
    :columns="columns"
    :data="apiKeys"
    :loading="loading"
    selectable
    row-key="id"
    :selected-keys="selectedIds"
    :selection-label="(key: ApiKey) => t('keys.bulkEdit.selectKey', { name: key.name })"
    @update:selected-keys="emit('select', $event)"
    :server-side-sort="true"
    default-sort-key="created_at"
    default-sort-order="desc"
    @sort="(key, order) => emit('sort', key, order)"
  >
    <template #cell-id="{ value }">
      <span class="font-mono text-xs text-gray-500 dark:text-gray-400">#{{ value }}</span>
    </template>

    <template #cell-key="{ value, row }">
      <div class="flex items-center gap-2">
        <code class="code text-xs">
          {{ maskApiKey(value) }}
        </code>
        <button
          @click="copy(value, row.id, t('keys.copied'))"
          type="button"
          :aria-label="copiedKeyId === row.id ? t('keys.copied') : t('keys.copyToClipboard')"
          class="su-button -m-1 inline-flex min-h-9 min-w-9 items-center justify-center p-1 transition-colors md:m-0 md:min-h-6 md:min-w-6 hover:bg-gray-100 dark:hover:bg-dark-700"
          :class="
            copiedKeyId === row.id
              ? 'text-green-500'
              : 'text-gray-400 hover:text-gray-600 dark:hover:text-gray-300'
          "
          :title="copiedKeyId === row.id ? t('keys.copied') : t('keys.copyToClipboard')"
        >
          <Icon
            v-if="copiedKeyId === row.id"
            name="check"
            size="sm"
            :stroke-width="2"
          />
          <Icon v-else name="clipboard" size="sm" />
        </button>
      </div>
    </template>

    <template #cell-name="{ value, row }">
      <div class="flex min-w-0 items-center gap-1.5">
        <span class="min-w-0 truncate font-medium text-gray-900 dark:text-white">{{ value }}</span>
        <span
          v-if="speedLabels.get(row.id)"
          class="su-badge inline-flex shrink-0 items-center gap-0.5 whitespace-nowrap px-1.5 py-0.5 text-[10px] font-medium"
          :class="speedLabels.get(row.id) === 'Fast'
            ? 'bg-blue-50 text-blue-700 dark:bg-blue-900/30 dark:text-blue-300'
            : 'bg-amber-50 text-amber-700 dark:bg-amber-900/30 dark:text-amber-300'"
          :title="t('requestSpeed.badgeTitle', { tier: speedLabels.get(row.id) })"
          data-testid="key-request-speed-badge"
        >
          <Icon name="bolt" size="xs" aria-hidden="true" />{{ speedLabels.get(row.id) }}
        </span>
        <Icon
          v-if="row.ip_whitelist?.length > 0 || row.ip_blacklist?.length > 0"
          name="shield"
          size="sm"
          class="text-blue-500"
          :title="t('keys.ipRestrictionEnabled')"
        />
      </div>
    </template>

    <template #cell-group="{ row }">
      <KeyGroupPicker
        :row="row"
        :groups="groups"
        :rates="userGroupRates"
        :disabled="busyIds.has(row.id)"
        @change="emit('changeGroup', row, $event)"
        @edit="emit('edit', row)"
      />
    </template>

    <template #cell-current_concurrency="{ value }">
      <span
        :class="[
          'inline-flex min-w-8 items-center justify-center rounded px-2 py-1 text-sm font-semibold tabular-nums',
          (value ?? 0) > 0
            ? 'bg-emerald-50 text-emerald-700 ring-1 ring-emerald-200 dark:bg-emerald-900/25 dark:text-emerald-300 dark:ring-emerald-800'
            : 'bg-gray-100 text-gray-500 dark:bg-dark-700 dark:text-dark-400'
        ]"
      >
        {{ value ?? 0 }}
      </span>
    </template>

    <template #cell-usage="{ row }">
      <div class="text-sm">
        <div class="flex items-center gap-1.5">
          <span class="text-gray-500 dark:text-gray-400">{{ t('keys.today') }}:</span>
          <span
            v-if="usageLoading"
            data-test="usage-pending"
            class="console-placeholder inline-block h-2.5 w-14 rounded bg-gray-200 dark:bg-dark-600" aria-hidden="true"
          />
          <span v-else-if="usageStats[row.id]" class="font-medium text-gray-900 dark:text-white">
            ${{ usageStats[row.id].today_actual_cost.toFixed(4) }}
          </span>
          <span v-else :title="t('usage.statsUnavailable')">—</span>
        </div>
        <div class="mt-0.5 flex items-center gap-1.5">
          <span class="text-gray-500 dark:text-gray-400">{{ t('keys.total') }}:</span>
          <span
            v-if="usageLoading"
            class="console-placeholder inline-block h-2.5 w-14 rounded bg-gray-200 dark:bg-dark-600" aria-hidden="true"
          />
          <span v-else-if="usageStats[row.id]" class="font-medium text-gray-900 dark:text-white">
            ${{ usageStats[row.id].total_actual_cost.toFixed(4) }}
          </span>
          <span v-else :title="t('usage.statsUnavailable')">—</span>
        </div>
        <!-- Quota progress (if quota is set) -->
        <div v-if="row.quota > 0" class="mt-1.5">
          <div class="flex flex-wrap items-center gap-1.5">
            <span class="text-gray-500 dark:text-gray-400">{{ t('keys.quota') }}:</span>
            <span class="font-medium" :class="usageColor(row.quota_used, row.quota, 'text-gray-900 dark:text-white')">
              ${{ row.quota_used?.toFixed(2) || '0.00' }} / ${{ row.quota.toFixed(2) }}
            </span>
          </div>
          <div class="mt-1 h-1.5 w-full overflow-hidden rounded-full bg-gray-200 dark:bg-dark-600">
            <div
              class="h-full rounded-full transition-all"
              :class="progressColor(row.quota_used, row.quota, 'bg-primary-500')"
              :style="{ width: percentage(row.quota_used, row.quota) }"
            />
          </div>
        </div>
      </div>
    </template>

    <template #cell-rate_limit="{ row }">
      <div v-if="hasRateLimits(row)" class="min-w-[140px] space-y-1.5">
        <template v-for="{ label, limit, usage, reset } in rateWindows" :key="limit">
          <div v-if="row[limit] > 0">
            <div class="flex items-center justify-between text-xs">
              <span class="text-gray-500 dark:text-gray-400">{{ label }}</span>
              <span
                class="font-medium tabular-nums"
                :class="usageColor(row[usage], row[limit], 'text-gray-700 dark:text-gray-300')"
              >
                ${{ row[usage]?.toFixed(2) || '0.00' }}/${{ row[limit].toFixed(2) }}
              </span>
            </div>
            <div class="h-1 w-full overflow-hidden rounded-full bg-gray-200 dark:bg-dark-600">
              <div
                class="h-full rounded-full transition-all"
                :class="progressColor(row[usage], row[limit], 'bg-emerald-500')"
                :style="{ width: percentage(row[usage], row[limit]) }"
              />
            </div>
            <div v-if="row[reset]" class="text-[10px] tabular-nums text-gray-400 dark:text-gray-500">
              ⟳ {{ formatResetTime(row[reset]) }}
            </div>
          </div>
        </template>
        <button
          type="button"
          :disabled="busyIds.has(row.id)"
          v-if="row.usage_5h > 0 || row.usage_1d > 0 || row.usage_7d > 0"
          @click.stop="emit('resetRate', row)"
          class="mt-0.5 inline-flex items-center gap-1 rounded px-1.5 py-0.5 text-xs text-gray-500 transition-colors hover:bg-gray-100 hover:text-primary-600 dark:hover:bg-dark-700 dark:hover:text-primary-400"
          :title="t('keys.resetRateLimitUsage')"
        >
          <Icon name="refresh" size="xs" />
          {{ t('keys.resetUsage') }}
        </button>
      </div>
      <span v-else class="text-sm text-gray-400 dark:text-dark-500">-</span>
    </template>

    <template #cell-expires_at="{ value }">
      <span v-if="value" :class="[
        'text-sm',
        new Date(value).getTime() < now ? 'text-red-500 dark:text-red-400' : 'text-gray-500 dark:text-dark-400'
      ]">
        {{ formatDateTime(value) }}
      </span>
      <span v-else class="text-sm text-gray-400 dark:text-dark-500">{{ t('keys.noExpiration') }}</span>
    </template>

    <template #cell-status="{ value }">
      <span :class="[
        'badge',
        value === 'active' ? 'badge-success' :
        value === 'quota_exhausted' ? 'badge-warning' :
        value === 'expired' ? 'badge-danger' :
        'badge-gray'
      ]">
        {{ t('keys.status.' + (value === 'disabled' ? 'inactive' : value)) }}
      </span>
    </template>

    <template #cell-last_used_at="{ value }">
      <span v-if="value" class="text-sm text-gray-500 dark:text-dark-400">
        {{ formatDateTime(value) }}
      </span>
      <span v-else class="text-sm text-gray-400 dark:text-dark-500">-</span>
    </template>

    <template #cell-last_used_ip="{ value }">
      <span v-if="value" class="text-sm text-gray-500 dark:text-dark-400">
        {{ value }}
      </span>
      <span v-else class="text-sm text-gray-400 dark:text-dark-500">-</span>
    </template>

    <template #cell-created_at="{ value }">
      <span class="text-sm text-gray-500 dark:text-dark-400">{{ formatDateTime(value) }}</span>
    </template>

    <template #cell-actions="{ row }">
      <div class="flex flex-wrap items-center justify-between gap-1 md:flex-nowrap md:justify-start">
        <!-- Use Key Button -->
        <button
          type="button"
          @click="emit('use', row)"
          class="flex min-h-11 min-w-10 flex-col items-center justify-center gap-0.5 rounded-lg p-1.5 text-gray-500 transition-colors hover:bg-green-50 hover:text-green-600 dark:hover:bg-green-900/20 dark:hover:text-green-400"
        >
          <Icon name="terminal" size="sm" />
          <span class="text-xs">{{ t('keys.useKey') }}</span>
        </button>
        <!-- Import to CC Switch Button -->
        <button
          type="button"
          v-if="!hideCcsImport && !keyGroup(row, groups)?.model_hub"
          @click="emit('importCcs', row)"
          class="flex min-h-11 min-w-10 flex-col items-center justify-center gap-0.5 rounded-lg p-1.5 text-gray-500 transition-colors hover:bg-blue-50 hover:text-blue-600 dark:hover:bg-blue-900/20 dark:hover:text-blue-400"
        >
          <Icon name="upload" size="sm" />
          <span class="text-xs">{{ t('keys.importToCcSwitch') }}</span>
        </button>
        <!-- Toggle Status Button -->
        <button
          type="button"
          :disabled="busyIds.has(row.id)"
          @click="emit('toggle', row)"
          :class="[
            'flex min-h-11 min-w-10 flex-col items-center justify-center gap-0.5 rounded-lg p-1.5 transition-colors',
            row.status === 'active'
              ? 'text-gray-500 hover:bg-yellow-50 hover:text-yellow-600 dark:hover:bg-yellow-900/20 dark:hover:text-yellow-400'
              : 'text-gray-500 hover:bg-green-50 hover:text-green-600 dark:hover:bg-green-900/20 dark:hover:text-green-400'
          ]"
        >
          <Icon v-if="row.status === 'active'" name="ban" size="sm" />
          <Icon v-else name="checkCircle" size="sm" />
          <span class="text-xs">{{ row.status === 'active' ? t('keys.disable') : t('keys.enable') }}</span>
        </button>
        <!-- Edit Button -->
        <button
          type="button"
          :disabled="busyIds.has(row.id)"
          @click="emit('edit', row)"
          class="flex min-h-11 min-w-10 flex-col items-center justify-center gap-0.5 rounded-lg p-1.5 text-gray-500 transition-colors hover:bg-gray-100 hover:text-primary-600 dark:hover:bg-dark-700 dark:hover:text-primary-400"
        >
          <Icon name="edit" size="sm" />
          <span class="text-xs">{{ t('common.edit') }}</span>
        </button>
        <!-- Delete Button -->
        <button
          type="button"
          :disabled="busyIds.has(row.id)"
          @click="emit('delete', row)"
          class="flex min-h-11 min-w-10 flex-col items-center justify-center gap-0.5 rounded-lg p-1.5 text-gray-500 transition-colors hover:bg-red-50 hover:text-red-600 dark:hover:bg-red-900/20 dark:hover:text-red-400"
        >
          <Icon name="trash" size="sm" />
          <span class="text-xs">{{ t('common.delete') }}</span>
        </button>
      </div>
    </template>

    <template #empty>
      <EmptyState
        :title="t('keys.noKeysYet')"
        :description="t('keys.createFirstKey')"
        :action-text="t('keys.createKey')"
        @action="emit('create')"
      />
    </template>
  </DataTable>
</template>

<script setup lang="ts">
import { computed, onMounted, onScopeDispose, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import type { BatchApiKeyUsageStats } from '@/api/usage'
import DataTable from '@/components/common/DataTable.vue'
import EmptyState from '@/components/common/EmptyState.vue'
import type { Column } from '@/components/common/types'
import Icon from '@/components/icons/Icon.vue'
import type { ApiKey, Group } from '@/types'
import { formatDateTime } from '@/utils/format'
import { maskApiKey } from '@/utils/maskApiKey'
import KeyGroupPicker from './KeyGroupPicker.vue'
import { keyGroup, keyRequestSpeed } from './keyGroups'
import { hasRateLimits, percentage, progressColor, rateWindows, usageColor } from './keyLimits'
import { useKeyCopy } from './useKeyCopy'

const props = defineProps<{
  columns: Column[]
  apiKeys: ApiKey[]
  loading: boolean
  selectedIds: number[]
  groups: Group[]
  userGroupRates: Record<number, number>
  usageLoading: boolean
  usageStats: Record<string, BatchApiKeyUsageStats>
  hideCcsImport: boolean
  busyIds: Set<number>
}>()
const emit = defineEmits<{
  select: [ids: Array<string | number>]
  sort: [key: string, order: 'asc' | 'desc']
  create: []
  use: [key: ApiKey]
  importCcs: [key: ApiKey]
  toggle: [key: ApiKey]
  edit: [key: ApiKey]
  delete: [key: ApiKey]
  resetRate: [key: ApiKey]
  changeGroup: [key: ApiKey, group: Group]
}>()
const { t } = useI18n()
const { copied: copiedKeyId, copy } = useKeyCopy<number>(800)
const speedLabels = computed(() => {
  const labels = new Map<number, string>()
  for (const key of props.apiKeys) {
    const tier = keyRequestSpeed(key, props.groups)
    if (tier) labels.set(key.id, tier === 'fast' ? 'Fast' : 'Ultrafast')
  }
  return labels
})

const now = ref(Date.now())
let timer: ReturnType<typeof setInterval>
onMounted(() => { timer = setInterval(() => { now.value = Date.now() }, 60_000) })
onScopeDispose(() => clearInterval(timer))

function formatResetTime(resetAt: string | null): string {
  if (!resetAt) return ''
  const diff = new Date(resetAt).getTime() - now.value
  if (diff <= 0) return t('keys.resetNow')
  const days = Math.floor(diff / 86400000)
  const hours = Math.floor((diff % 86400000) / 3600000)
  const mins = Math.floor((diff % 3600000) / 60000)
  if (days > 0) return `${days}d ${hours}h`
  if (hours > 0) return `${hours}h ${mins}m`
  return `${mins}m`
}
</script>
