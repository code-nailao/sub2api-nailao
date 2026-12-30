<template>
  <div class="model-plaza min-w-0 space-y-5">
    <PlazaToolbar
      ref="toolbar"
      :platforms="platformTabs"
      :groups="groups"
      :platform="selectedPlatform"
      :group-id="selectedGroupId"
      :capabilities="hubCapabilities"
      :capability="selectedCapability"
      :search="searchQuery"
      :model-count="filteredRows.length"
      :total-models="allRows.length"
      :group="selectedGroup"
      :show-official="showOfficial"
      :server-utc-offset="serverUtcOffset"
      :translate="t"
      :platform-label="segmentLabel"
      :cn-group-ids="cnGroupIds"
      :scope="selectedScope"
      :recommendation-available="recommendation.available"
      :recommendation-label="recommendationSettings.label"
      @update:platform="onPlatformChange"
      @update:group-id="onGroupChange"
      @update:capability="selectedCapability = $event"
      @update:search="searchQuery = $event"
      @update:scope="selectedScope = $event"
      @update:show-official="showOfficial = $event"
    >
      <template v-if="$slots.actions" #actions>
        <slot
          name="actions"
          :rows="filteredRows"
          :all-rows="exportRows"
          :tool-rows="filteredToolRows"
          :all-tool-rows="exportToolRows"
          :response="response"
          :filename-scope="selectedGroup?.name ?? selectedPlatform"
        />
      </template>
    </PlazaToolbar>

    <!-- 普通报价按模型合并，按实费结算的模型保留分组与能力。 -->
    <PlazaResults
      v-if="visibleSections.length > 0"
      :sections="visibleSections"
      :show-groups="isAllGroups"
      :is-group-mode="!isAllGroups"
      :show-official="showOfficial"
      :translate="t"
      @select-group="onGroupChange"
      @copy-model="$emit('copy-model', $event)"
    >
      <template #section-footer="{ section }">
        <PlazaToolPricing
          :rows="toolsBySegment.get(section.platform) ?? []"
          :translate="t"
          @select-group="onGroupChange"
        />
      </template>
    </PlazaResults>
    <div
      v-else
      class="su-card border border-dashed border-accented px-5 py-12 text-center text-sm text-muted"
    >
      <p role="status">{{ searchActive ? t('modelPlaza.noSearchResult') : t('modelPlaza.empty') }}</p>
      <button
        v-if="searchActive"
        type="button"
        class="btn btn-secondary btn-sm mt-3 max-md:min-h-11"
        @click="toolbar?.clearSearch()"
      >
        {{ t('modelPlaza.toolbar.clearSearch') }}
      </button>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { readRecommendationSettings, resolveRecommendationScope, type RecommendationScope } from '../recommendationScope'
import PlazaToolbar from './PlazaToolbar.vue'
import PlazaToolPricing from './PlazaToolPricing.vue'
import PlazaResults from './PlazaResults.vue'
import { buildPlazaToolRows, filterPlazaToolRows, type PlazaToolNames, type PlazaToolRow } from './plazaTools'
import {
  buildPlazaRows, CN_SEGMENT, HUB_SEGMENT, createDomesticMatcher, groupSegment, isDomesticSection,
  publishedHubModels, rowSegment, sortPlatforms, type PlazaRow
} from './plazaDisplay'
import { defaultPlatformLabel } from './platformLabel'
import { translatePlazaTable, type PlazaTranslate } from './tableMessages'
import type { ModelPlazaGroup, ModelPlazaResponse } from './types'

const props = defineProps<{
  response: ModelPlazaResponse | null
  publicSettings?: unknown
  serverUtcOffset?: string | null
  initialScope: RecommendationScope
  translate?: PlazaTranslate
  platformLabel?: (platform: string) => string
}>()

defineEmits<{ 'copy-model': [name: string] }>()
const t: PlazaTranslate = (key, values) => (props.translate ?? translatePlazaTable)(key, values)

const toolbar = ref<InstanceType<typeof PlazaToolbar> | null>(null)
const selectedPlatform = ref<string>('all')
const selectedGroupId = ref<number | 'all'>('all')
const selectedCapability = ref('all')
const searchQuery = ref('')
const selectedScope = ref<RecommendationScope>(props.initialScope)
const showOfficial = ref(true)

const searchActive = computed(() => searchQuery.value.trim() !== '')
// The page shell loads public settings; asynchronous updates do not change the chosen scope.
const recommendationSettings = computed(() => readRecommendationSettings(
  props.publicSettings,
  t('keys.groupScope.recommendedDefault')
))
// An empty dedicated catalog must not hide other groups on the recommended homepage.
const catalogGroups = computed(() => (props.response?.groups ?? []).filter(group =>
  !group.model_hub || publishedHubModels(group).length > 0
))
const recommendation = computed(() => resolveRecommendationScope(
  catalogGroups.value, recommendationSettings.value.ids, selectedScope.value
))
const groups = computed(() => recommendation.value.groups)
const isAllGroups = computed(() => selectedGroupId.value === 'all')
const selectedGroup = computed<ModelPlazaGroup | null>(() =>
  isAllGroups.value ? null : (groups.value.find((g) => g.id === selectedGroupId.value) ?? null)
)

/** 国产模型识别前缀由管理员配置，留空时前端回退内置列表。 */
const isDomestic = computed(() => createDomesticMatcher(props.response?.cn_prefixes))

/** 完整导出只用已授权的原始响应，不受推荐范围、搜索或分组筛选影响。 */
const exportRows = computed(() => buildPlazaRows(catalogGroups.value, 'all'))
const exportToolRows = computed(() => buildPlazaToolRows(catalogGroups.value))

/** 当前推荐范围内未按平台、搜索过滤的行：用于界面计数。 */
const allRows = computed(() => groups.value === catalogGroups.value
  ? exportRows.value : buildPlazaRows(groups.value, 'all'))
const allToolRows = computed(() => groups.value === catalogGroups.value
  ? exportToolRows.value : buildPlazaToolRows(groups.value))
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
const rows = computed(() => isAllGroups.value ? allRows.value : buildPlazaRows(groups.value, selectedGroupId.value))

const hubCapabilities = computed(() => {
  if (selectedPlatform.value !== HUB_SEGMENT && !selectedGroup.value?.model_hub && !groups.value.every(group => group.model_hub)) return []
  const capabilities = new Set(rows.value.flatMap(row => row.primary.hub ? [row.primary.hub.capability] : []))
  return capabilities.size > 1 ? [...capabilities] : []
})

watch(hubCapabilities, options => {
  if (!options.includes(selectedCapability.value)) selectedCapability.value = 'all'
})

const filteredRows = computed(() => {
  let list = rows.value
  if (selectedPlatform.value !== 'all') {
    list = list.filter((row) => rowSegment(row, isDomestic.value) === selectedPlatform.value)
  }
  if (selectedCapability.value !== 'all') {
    list = list.filter(row => row.primary.hub?.capability === selectedCapability.value)
  }
  const q = searchQuery.value.trim().toLowerCase()
  if (q) {
    list = list.filter((row) => row.name.toLowerCase().includes(q) || row.primary.hub?.name?.toLowerCase().includes(q))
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
  if (segment === HUB_SEGMENT) return t('modelPlaza.hub.category')
  return segment === CN_SEGMENT ? t('modelPlaza.segments.cn') : (props.platformLabel ?? defaultPlatformLabel)(segment)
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
.model-plaza {
  color: var(--console-text);
  overflow-wrap: anywhere;
}
.model-plaza :deep(:is(button, summary, input, [tabindex]):focus-visible) {
  outline: 2px solid var(--color-primary-700);
  outline-offset: 2px;
}
.dark .model-plaza :deep(:is(button, summary, input, [tabindex]):focus-visible) {
  outline-color: var(--color-primary-300);
}
@media (prefers-reduced-motion: reduce) {
  .model-plaza { --su-transition: 0s; }
  .model-plaza :deep(*), .model-plaza :deep(*::before), .model-plaza :deep(*::after) {
    transition: none;
    animation: none;
  }
}
</style>
