<template>
  <div class="space-y-5">
    <!-- 页头（独立形态下展示标题；后台形态 AppHeader 已有页面标题） -->
    <div v-if="!embedded">
      <h1 class="text-2xl font-bold tracking-tight text-gray-900 dark:text-white sm:text-3xl">
        {{ t('modelPlaza.title') }}
      </h1>
      <p class="mt-1.5 text-sm text-gray-500 dark:text-dark-400">{{ t('modelPlaza.description') }}</p>
    </div>

    <!-- 全局价格说明（管理员配置，Markdown） -->
    <div
      v-if="descriptionHtml"
      class="plaza-description rounded-2xl border border-gray-100 bg-white px-5 py-4 text-sm shadow-card dark:border-dark-700/50 dark:bg-dark-800/50"
      v-html="descriptionHtml"
    ></div>

    <!-- 未登录提示 -->
    <p v-if="!isAuthenticated" class="flex items-center gap-1.5 text-xs text-gray-400 dark:text-dark-500">
      <Icon name="infoCircle" size="xs" class="h-3.5 w-3.5" />
      {{ t('modelPlaza.anonymousHint') }}
    </p>

    <!-- 加载 / 错误 / 空 -->
    <div v-if="loading" class="flex min-h-[240px] items-center justify-center">
      <div class="h-8 w-8 animate-spin rounded-full border-2 border-primary-600/25 border-t-primary-600 dark:border-primary-400/25 dark:border-t-primary-400"></div>
    </div>
    <div
      v-else-if="error"
      class="rounded-2xl border border-red-200 bg-red-50 px-5 py-8 text-center text-sm text-red-600 dark:border-red-500/30 dark:bg-red-500/10 dark:text-red-300"
    >
      {{ t('modelPlaza.loadFailed') }}
    </div>
    <template v-else>
      <PlazaToolbar
        :platforms="platformTabs"
        :groups="groups"
        :platform="selectedPlatform"
        :group-id="selectedGroupId"
        :search="searchQuery"
        :model-count="filteredRows.length"
        :total-models="allRows.length"
        :group="selectedGroup"
        :rows="filteredRows"
        :all-rows="allRows"
        :cn-group-ids="cnGroupIds"
        :scope="selectedScope"
        :recommendation-available="recommendation.available"
        :recommendation-label="recommendationSettings.label"
        @update:platform="onPlatformChange"
        @update:group-id="onGroupChange"
        @update:search="searchQuery = $event"
        @update:scope="selectedScope = $event"
      />

      <!-- 按平台分节的模型清单：一个模型只出现一次 -->
      <PlazaResults
        v-if="visibleSections.length > 0"
        :sections="visibleSections"
        :show-groups="isAllGroups"
        :is-group-mode="!isAllGroups"
        :translate="t"
        @select-group="onGroupChange"
        @copy-model="copyToClipboard"
      >
        <template #section-footer="{ section }">
          <PlazaToolPricing
            :rows="toolsBySegment.get(section.platform) ?? []"
            @select-group="onGroupChange"
          />
        </template>
      </PlazaResults>
      <div
        v-else
        class="rounded-2xl border border-dashed border-gray-300 px-5 py-12 text-center text-sm text-gray-500 dark:border-dark-600 dark:text-dark-400"
      >
        {{ searchActive ? t('modelPlaza.noSearchResult') : t('modelPlaza.empty') }}
      </div>
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { marked } from 'marked'
import DOMPurify from 'dompurify'
import Icon from '@/components/icons/Icon.vue'
import PlazaToolbar from './PlazaToolbar.vue'
import PlazaToolPricing from './PlazaToolPricing.vue'
import { buildPlazaToolRows, filterPlazaToolRows, type PlazaToolNames, type PlazaToolRow } from './plazaTools'
import PlazaResults from '../../../../../extensions/sources-ui/model-plaza/PlazaResults.vue'
import { useClipboard } from '@/composables/useClipboard'
import {
  buildPlazaRows,
  CN_SEGMENT,
  createDomesticMatcher,
  groupSegment,
  isDomesticSection,
  rowSegment,
  sortPlatforms,
  type PlazaRow
} from './plazaDisplay'
import type { ModelPlazaGroup, ModelPlazaResponse } from '@/api/modelPlaza'
import { useAuthStore } from '@/stores/auth'
import { useAppStore } from '@/stores/app'
import {
  readRecommendationSettings,
  resolveRecommendationScope,
  type RecommendationScope
} from '../../../../../extensions/sources-ui/recommendationScope'
import { platformLabel } from '@/utils/platformColors'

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

const selectedPlatform = ref<string>('all')
const selectedGroupId = ref<number | 'all'>('all')
const searchQuery = ref('')
// Main keeps its complete catalog until the user explicitly selects recommendations.
const selectedScope = ref<RecommendationScope>('all')

const searchActive = computed(() => searchQuery.value.trim() !== '')
// The page shell loads public settings; asynchronous updates do not change the chosen scope.
const recommendationSettings = computed(() => readRecommendationSettings(
  appStore.cachedPublicSettings,
  t('keys.groupScope.recommendedDefault')
))
const recommendation = computed(() => resolveRecommendationScope(
  props.response?.groups ?? [], recommendationSettings.value.ids, selectedScope.value
))
const groups = computed(() => recommendation.value.groups)
const isAllGroups = computed(() => selectedGroupId.value === 'all')
const selectedGroup = computed<ModelPlazaGroup | null>(() =>
  isAllGroups.value ? null : (groups.value.find((g) => g.id === selectedGroupId.value) ?? null)
)

const descriptionHtml = computed(() => {
  const md = props.response?.description?.trim()
  if (!md) return ''
  return DOMPurify.sanitize(marked.parse(md) as string)
})

/** 国产模型识别前缀由管理员配置，留空时前端回退内置列表。 */
const isDomestic = computed(() => createDomesticMatcher(props.response?.cn_prefixes))

/** 未按平台、搜索过滤的行：用于计数与全量导出。 */
const allRows = computed(() => buildPlazaRows(groups.value, 'all'))
const allToolRows = computed(() => buildPlazaToolRows(groups.value))
const toolNames = computed<PlazaToolNames>(() => ({
  search: t('modelPlaza.tools.names.search'),
  fetch: t('modelPlaza.tools.names.fetch'),
  ocr: t('modelPlaza.tools.names.ocr'),
  asr: t('modelPlaza.tools.names.asr'),
  tts: t('modelPlaza.tools.names.tts')
}))
const filteredToolRows = computed(() => filterPlazaToolRows(
  allToolRows.value,
  selectedGroupId.value,
  selectedPlatform.value,
  searchQuery.value,
  toolNames.value,
  isDomestic.value
))

const cnGroupIds = computed(() =>
  groups.value
    .filter((group) => groupSegment(group, isDomestic.value) === CN_SEGMENT)
    .map((group) => group.id)
)

const segments = computed(() => [...new Set([
  ...allRows.value.map((row) => rowSegment(row, isDomestic.value)),
  ...allToolRows.value.map((row) => groupSegment(row.group, isDomestic.value))
])])

const platformTabs = computed(() => {
  const counts = new Map<string, number>()
  for (const row of allRows.value) {
    const segment = rowSegment(row, isDomestic.value)
    counts.set(segment, (counts.get(segment) ?? 0) + 1)
  }
  return sortPlatforms(segments.value).map((platform) => ({
    platform,
    count: counts.get(platform) ?? 0
  }))
})

/** 选定分组时只保留该分组的模型。 */
const rows = computed(() => buildPlazaRows(groups.value, selectedGroupId.value))

const filteredRows = computed(() => {
  let list = rows.value
  if (selectedPlatform.value !== 'all') {
    list = list.filter((row) => rowSegment(row, isDomestic.value) === selectedPlatform.value)
  }
  const q = searchQuery.value.trim().toLowerCase()
  if (q) {
    list = list.filter((row) => row.name.toLowerCase().includes(q))
  }
  return list
})

const toolsBySegment = computed(() => {
  const bySegment = new Map<string, PlazaToolRow[]>()
  for (const row of filteredToolRows.value) {
    const segment = groupSegment(row.group, isDomestic.value)
    const list = bySegment.get(segment) ?? []
    list.push(row)
    bySegment.set(segment, list)
  }
  return bySegment
})

const visibleSections = computed(() => {
  const bySegment = new Map<string, PlazaRow[]>()
  for (const row of filteredRows.value) {
    const segment = rowSegment(row, isDomestic.value)
    const list = bySegment.get(segment) ?? []
    list.push(row)
    bySegment.set(segment, list)
  }
  const visiblePlatforms = new Set([...bySegment.keys(), ...toolsBySegment.value.keys()])
  return sortPlatforms([...visiblePlatforms]).map((platform) => ({
    platform,
    label: segmentLabel(platform),
    note: sectionNote(bySegment.get(platform) ?? []),
    rows: bySegment.get(platform) ?? []
  }))
})

const domesticNote = computed(
  () => props.response?.cn_note?.trim() || t('modelPlaza.section.cnPricing')
)

/** 只含国产模型的区块显示国模说明，其余区块不显示。 */
function sectionNote(rows: PlazaRow[]): string {
  return isDomesticSection(rows, isDomestic.value) ? domesticNote.value : ''
}

/** 国模集合单独命名，其余用平台显示名。 */
function segmentLabel(segment: string): string {
  return segment === CN_SEGMENT ? t('modelPlaza.segments.cn') : platformLabel(segment)
}

/** 选中分组时切到它所在的归集；切换平台时清掉不再匹配的分组。 */
function onGroupChange(value: number | 'all') {
  selectedGroupId.value = value
  if (value !== 'all') {
    const group = groups.value.find((g) => g.id === value)
    if (group) selectedPlatform.value = groupSegment(group, isDomestic.value)
  }
}

function onPlatformChange(value: string) {
  selectedPlatform.value = value
  if (selectedGroupId.value !== 'all') {
    const group = selectedGroup.value
    if (!group || (value !== 'all' && groupSegment(group, isDomestic.value) !== value)) {
      selectedGroupId.value = 'all'
    }
  }
}

/** 数据刷新后分组或平台可能不存在，回落到全部。 */
watch(groups, (list) => {
  if (selectedGroupId.value !== 'all' && !list.some((g) => g.id === selectedGroupId.value)) {
    selectedGroupId.value = 'all'
  }
  if (selectedPlatform.value !== 'all' && !segments.value.includes(selectedPlatform.value)) {
    selectedPlatform.value = 'all'
  }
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
  @apply mb-2 mt-3 font-semibold text-gray-900 first:mt-0 dark:text-white;
}

.plaza-description :deep(p) {
  @apply mb-2 text-gray-700 last:mb-0 dark:text-dark-200;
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
  @apply mb-0.5 text-gray-700 dark:text-dark-200;
}

.plaza-description :deep(code) {
  @apply rounded bg-gray-100 px-1.5 py-0.5 font-mono text-xs dark:bg-dark-800;
}

.plaza-description :deep(blockquote) {
  @apply my-2 border-l-4 border-gray-300 pl-3 text-gray-600 dark:border-dark-600 dark:text-dark-300;
}
</style>
