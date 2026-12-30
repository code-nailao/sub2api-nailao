<script setup lang="ts">
import { computed, onMounted, onScopeDispose, ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import GroupBadge from '@/components/common/GroupBadge.vue'
import GroupOptionItem from '@/components/common/GroupOptionItem.vue'
import PlatformIcon from '@/components/common/PlatformIcon.vue'
import Select from '@/components/common/Select.vue'
import Icon from '@/components/icons/Icon.vue'
import { isStepUpBlocked, isStepUpRequired } from '@/composables/useStepUp'
import { useAppStore } from '@/stores/app'
import { useAuthStore } from '@/stores/auth'
import { getKeyGroupProvider, KEY_GROUP_PROVIDERS, KEY_GROUP_PROVIDER_ICONS, type KeyGroupProvider } from '@/utils/keyGroupProviders'
import { platformBadgeLightClass, platformLabel } from '@/utils/platformColors'
import { pickRecommendedGroups, readStoredGroupScope, resolveGroupScope, storeGroupScope, type KeyGroupScope } from '@/utils/recommendedGroups'
import { teamAPI, validGroupVersion, type Team, type TeamGroup } from './api'
import { canManage, useResource } from './state'
import { useTeamText } from './text'
import ActionDialog from './ActionDialog.vue'
import SecretDialog from './SecretDialog.vue'

const props = defineProps<{ team: Team }>()
const emit = defineEmits<{ close: []; created: [] }>()
const { t: translate } = useI18n()
const t = useTeamText()
const app = useAppStore()
const auth = useAuthStore()
const actor = auth.user?.id
const teamId = props.team.id
const api = teamAPI(teamId)
const name = ref('')
const quota = ref<number | ''>(0)
const showSecret = ref(false)
let secret = ''
const changed = ref(false)
// Only an explicit choice may pin a new version, including across step-up.
const selected = shallowRef<Readonly<TeamGroup>>()
const groups = useResource(api.groups)
let disposed = false
onScopeDispose(() => {
  disposed = true
  secret = ''
})

// Share the personal picker's scope preference, never its authorization list.
const preferred = ref(readStoredGroupScope())
const available = computed(() => (groups.value ?? []).filter(group =>
  !group.model_hub && Number.isSafeInteger(group.id) && group.id > 0 && group.name?.trim() &&
  group.platform?.trim() && Number.isFinite(group.rate_multiplier) && validGroupVersion(group.group_version)))
const missingVersion = computed(() => groups.value?.some(group => !group.model_hub && !validGroupVersion(group.group_version)))
const recommended = computed(() => pickRecommendedGroups(available.value, app.cachedPublicSettings?.key_recommended_group_ids))
const scope = computed(() => resolveGroupScope(preferred.value, recommended.value.length))
const scoped = computed(() => scope.value === 'recommended' ? recommended.value : available.value)
const scopeOptions = computed(() => [
  { id: 'recommended', label: app.cachedPublicSettings?.key_recommended_label?.trim() || translate('keys.groupScope.recommendedDefault') },
  { id: 'all', label: translate('keys.groupScope.all') },
] as const)
const provider = ref<KeyGroupProvider>()
const cards = computed(() => KEY_GROUP_PROVIDERS.flatMap(id => {
  const options = scoped.value.filter(group => getKeyGroupProvider(group.platform) === id)
  if (!options.length) return []
  const platforms = new Set(options.map(group => group.platform))
  // Keep the personal icon order, but show only platforms the team actually has.
  const icons = [...new Set([...KEY_GROUP_PROVIDER_ICONS[id].filter(icon => platforms.has(icon)), ...platforms])].slice(0, 2)
  const label = platforms.size === 1 ? platformLabel(icons[0]) : id === 'domestic' ? t.value.domestic : t.value.other
  return [{ id, label, icons, options }]
}))
const visible = computed(() => cards.value.find(item => item.id === provider.value)?.options ?? [])
const options = computed(() => visible.value.map(group => ({
  value: group.id, label: group.name, description: platformLabel(group.platform),
  badge: { name: group.name, platform: group.platform, rateMultiplier: group.rate_multiplier },
})))
type Option = (typeof options.value)[number]

watch(cards, items => {
  if (!items.some(item => item.id === provider.value)) provider.value = items[0]?.id
  if (selected.value && !visible.value.some(group => group.id === selected.value?.id)) selected.value = undefined
}, { immediate: true, flush: 'sync' })

function chooseScope(next: KeyGroupScope) {
  if (scope.value === next) return
  preferred.value = next
  storeGroupScope(next)
  changed.value = false
}

function chooseProvider(next: KeyGroupProvider) {
  if (provider.value === next) return
  provider.value = next
  selected.value = undefined
  changed.value = false
}

function chooseGroup(value: unknown) {
  if (groups.loading || typeof value !== 'number') return
  const group = visible.value.find(item => item.id === value)
  if (!group) return
  selected.value = { ...group }
  changed.value = false
}

function sameGroup(previous: TeamGroup, current?: TeamGroup) {
  return current?.id === previous.id && current.group_version === previous.group_version && current.name === previous.name &&
    current.platform === previous.platform && current.rate_multiplier === previous.rate_multiplier
}

async function refresh(updateSettings = true) {
  const previous = selected.value
  if (updateSettings) void app.fetchPublicSettings(true)
  await groups.load()
  const latest = available.value.find(group => group.id === previous?.id)
  if (previous && (!sameGroup(previous, latest) || previous !== selected.value)) {
    selected.value = undefined
    changed.value = true
  }
}
onMounted(() => refresh())

const authorized = computed(() => !!actor && actor === auth.user?.id && teamId === props.team.id &&
  (canManage(props.team.my_role) || (props.team.my_role === 'member' && props.team.allow_member_key_creation)))
const canIssue = computed(() => authorized.value && !groups.loading && !!selected.value &&
  !!name.value.trim() && typeof quota.value === 'number' && Number.isFinite(quota.value) && quota.value >= 0)

async function issue() {
  const before = selected.value
  if (disposed || !authorized.value) throw { reason: 'TEAM_GROUP_DENIED' }
  if (!before || !canIssue.value) throw { reason: 'TEAM_GROUP_CHANGED' }
  await refresh(false)
  if (disposed || !authorized.value || groups.error === 'forbidden') throw { reason: 'TEAM_GROUP_DENIED' }
  if (groups.error) throw { status: 0 }
  if (before !== selected.value || !canIssue.value || typeof quota.value !== 'number') {
    changed.value = false
    throw { reason: 'TEAM_GROUP_CHANGED' }
  }
  try {
    const result = await api.issue({ name: name.value.trim(), group_id: before.id, quota: quota.value }, before.group_version)
    if (!disposed && authorized.value) secret = result.key
  } catch (e) {
    const error = e as { status?: number; reason?: string; code?: string }
    const conflict = error.status === 409 && (error.reason === 'TEAM_GROUP_CHANGED' || error.code === 'TEAM_GROUP_CHANGED')
    if (!conflict && (error.status !== 403 || isStepUpRequired(e) || isStepUpBlocked(e))) throw e
    selected.value = undefined
    await refresh(false)
    throw { reason: conflict ? 'TEAM_GROUP_CHANGED' : 'TEAM_GROUP_DENIED' }
  }
}

function created() {
  if (!authorized.value || !secret) {
    emit('close')
    return
  }
  showSecret.value = true
  emit('created')
}
</script>

<template>
  <SecretDialog v-if="showSecret && authorized" :title="t.keys" :value="secret" @close="emit('close')" />
  <ActionDialog v-else form-id="team-key-create" :title="t.createTeamKey" :submit="issue" :confirm="t.issue"
    :disabled="!canIssue" @close="emit('close')" @done="created">
    <div class="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1 text-sm text-muted">
      <Icon name="users" size="sm" aria-hidden="true" />
      <strong class="min-w-0 truncate font-medium text-highlighted" :title="team.name">{{ team.name }}</strong>
      <span class="hidden text-dimmed sm:inline" aria-hidden="true">·</span>
      <span class="text-[13px]">{{ t.teamKeyBilling }}</span>
    </div>
    <label for="team-key-name">{{ t.keyName }}
      <input id="team-key-name" v-model.trim="name" type="text" class="input" required maxlength="100" autocomplete="off" :placeholder="t.keyNameExample" />
    </label>

    <div v-if="recommended.length" class="flex min-w-0 gap-1 rounded-lg bg-gray-100 p-1 dark:bg-dark-700"
      role="group" :aria-label="translate('keys.groupScope.aria')" data-test="key-group-scope">
      <button v-for="option in scopeOptions" :key="option.id" type="button" :title="option.label"
        class="min-w-0 flex-1 truncate rounded-md px-2 py-1.5 text-sm font-medium transition-colors focus-visible:ring-2 focus-visible:ring-primary"
        :class="scope === option.id ? 'bg-white text-gray-900 shadow-sm dark:bg-dark-600 dark:text-white' : 'text-muted hover:text-highlighted'"
        :aria-pressed="scope === option.id" :data-test="'key-group-scope-' + option.id" @click="chooseScope(option.id)">
        {{ option.label }}
      </button>
    </div>

    <fieldset class="min-w-0" :aria-busy="groups.loading">
      <legend class="sr-only">{{ t.keyPlatform }}</legend>
      <div class="mb-2 flex items-center justify-between gap-3">
        <span class="font-medium">{{ t.keyPlatform }}</span>
        <button type="button" class="inline-flex items-center gap-1.5 rounded text-xs text-muted hover:text-highlighted focus-visible:ring-2 focus-visible:ring-primary"
          :disabled="groups.loading" @click="refresh()">
          <Icon name="refresh" size="xs" :class="groups.loading && 'motion-safe:animate-spin'" aria-hidden="true" />
          {{ t.refreshGroups }}
        </button>
      </div>
      <p v-if="groups.error" role="alert" class="text-error">{{ t[groups.error] }}</p>
      <p v-else-if="!cards.length && !missingVersion" role="status" class="rounded-lg border border-dashed border-default p-4 text-center text-muted">
        {{ groups.loading ? t.loading : t.noGroups }}
      </p>
      <div v-else-if="cards.length" class="team-key-platforms grid grid-cols-2 gap-2 sm:grid-cols-4" :class="{ 'opacity-60': groups.loading }">
        <label v-for="card in cards" :key="card.id" class="relative min-w-0 cursor-pointer">
          <input type="radio" name="team-key-provider" :value="card.id" :checked="provider === card.id"
            :disabled="groups.loading" class="peer sr-only" @change="chooseProvider(card.id)" />
          <span class="flex h-full flex-col items-center gap-2 rounded-xl border border-gray-200 bg-white px-2 py-3 text-center transition-colors hover:border-primary-300 peer-checked:border-primary-500 peer-checked:bg-primary-50/60 peer-checked:ring-1 peer-checked:ring-primary-500 peer-focus-visible:outline-2 peer-focus-visible:outline-offset-2 peer-focus-visible:outline-primary-500 dark:border-dark-600 dark:bg-dark-800 dark:hover:border-primary-700 dark:peer-checked:border-primary-500 dark:peer-checked:bg-primary-500/10">
            <span class="flex h-8 items-center justify-center gap-1.5" aria-hidden="true">
              <span v-for="icon in card.icons" :key="icon" class="flex size-8 items-center justify-center rounded-lg"
                :class="platformBadgeLightClass(icon)" :title="platformLabel(icon)">
                <PlatformIcon :platform="icon" size="lg" />
              </span>
            </span>
            <span class="flex max-w-full flex-wrap items-center justify-center gap-x-1.5 text-[13px] font-semibold text-highlighted">
              <span>{{ card.label }}</span>
              <span class="min-w-4 shrink-0 rounded-full bg-gray-100 px-1 text-[11px] font-medium tabular-nums text-muted dark:bg-dark-700">{{ card.options.length }}</span>
            </span>
          </span>
          <span v-if="card.id === provider" aria-hidden="true" class="absolute right-1 top-1 flex size-3.5 items-center justify-center rounded-full bg-primary-500 text-white">
            <Icon name="check" size="xs" :stroke-width="3" />
          </span>
        </label>
      </div>
      <p v-if="missingVersion && !groups.error" role="alert" class="mt-2 text-warning">{{ t.groupVersionMissing }}</p>
    </fieldset>

    <div v-if="cards.length" class="min-w-0">
      <label class="mb-1.5" for="team-key-group">{{ t.group }}</label>
      <Select id="team-key-group" :key="scope + '-' + provider" :aria-label="t.group"
        :model-value="selected?.id" :options="options" :disabled="groups.loading" :searchable="true"
        :placeholder="t.chooseGroup" :search-placeholder="t.searchGroup" :empty-text="t.noMatch" @update:model-value="chooseGroup">
        <template #selected="{ option }">
          <span v-if="option" class="flex min-w-0 items-center gap-2">
            <GroupBadge v-bind="(option as Option).badge" class="min-w-0 max-w-full" />
            <span class="shrink-0 text-xs text-muted">{{ option.description }}</span>
          </span>
          <span v-else class="text-muted">{{ t.chooseGroup }}</span>
        </template>
        <template #option="{option, selected: picked}">
          <GroupOptionItem v-bind="(option as Option).badge" :description="(option as Option).description" :selected="picked" class="team-key-option" />
        </template>
      </Select>
      <p class="mt-1.5 text-xs leading-5 text-muted">{{ t.groupScope }}</p>
    </div>
    <p v-if="changed && !groups.error" role="alert" class="text-warning">{{ t.groupChanged }}</p>

    <label for="team-key-quota">{{ t.lifetimeLimit }} (USD)
      <input id="team-key-quota" v-model.number="quota" class="input" type="number" inputmode="decimal" required min="0" step="0.00000001" aria-describedby="team-key-quota-hint" />
      <span id="team-key-quota-hint" class="text-xs font-normal leading-5 text-muted">{{ t.limitNote }}</span>
    </label>
  </ActionDialog>
</template>

<style>
.team-key-option .groupOptionItemBadge { max-width: 100%; }
#team-key-create > fieldset { gap: 1.125rem; grid-template-columns: minmax(0, 1fr); }
@media (max-width: 560px) {
  #team-key-create > fieldset { gap: .875rem; }
}
</style>
