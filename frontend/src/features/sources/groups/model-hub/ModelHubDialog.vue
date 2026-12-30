<template>
  <BaseDialog
    show
    width="extra-wide"
    :title="t('admin.groups.modelHub.title')"
    :close-button-disabled="busy"
    :close-on-escape="!busy"
    @close="request('close')"
  >
    <div class="mb-4 flex flex-wrap gap-1 border-b border-default pb-2">
      <UButton v-for="key in ['catalog', 'pending'] as const" :key="key"
        :aria-pressed="tab === key" :disabled="busy"
        :color="tab === key ? 'primary' : 'neutral'"
        :variant="tab === key ? 'soft' : 'ghost'" @click="tab = key">
        {{ t('admin.groups.modelHub.' + key) }}
      </UButton>
    </div>

    <ModelHubReview v-if="tab === 'pending'" @busy="reviewBusy = $event" />
    <div v-else class="space-y-3 text-sm">
      <div v-if="error" ref="alert" role="alert" tabindex="-1" class="flex flex-wrap items-center justify-between gap-2 text-error">
        {{ t('admin.groups.modelHub.' + error) }}
        <UButton color="neutral" variant="outline" :disabled="busy" @click="request('reload')">
          {{ t('admin.groups.modelHub.reload') }}
        </UButton>
      </div>
      <p v-if="operation === 'load'" role="status" class="py-6 text-center text-muted">
        {{ t('common.loading') }}
      </p>
      <template v-else-if="draft">
        <div class="flex flex-wrap items-center gap-x-4 gap-y-2">
          <Select
            :model-value="draft.group_id" :aria-label="t('admin.groups.modelHub.group')"
            :options="groups" class="w-full min-w-0 sm:w-64" :disabled="busy || dirty"
            @update:model-value="switchGroup(Number($event))"
          />
          <div class="flex items-center gap-2">
            <Toggle v-model="draft.paused" :disabled="busy || !draft.revision" :aria-label="t('admin.groups.modelHub.paused')" />
            {{ t('admin.groups.modelHub.paused') }}
          </div>
          <div class="flex flex-wrap items-center gap-2 sm:ml-auto">
            <span class="text-xs text-muted">
              {{ draft.synced_at && !draft.synced_at.startsWith('0001-')
                ? t('admin.groups.modelHub.syncedAt', { time: formatDateTimeToMinute(draft.synced_at) })
                : t('admin.groups.modelHub.notSynced') }}
            </span>
            <UButton color="neutral" variant="outline" :disabled="busy || dirty || stale"
              data-testid="hub-sync" @click="submit('sync')">
              <Icon name="refresh" size="sm" :class="{ 'animate-spin': operation === 'sync' }" />
              {{ operation === 'sync' ? t('admin.groups.modelHub.syncing') : t('admin.groups.modelHub.sync') }}
            </UButton>
          </div>
        </div>
        <p class="text-xs" :class="draft.paused ? 'text-warning' : 'text-muted'">
          {{ draft.paused ? t('admin.groups.modelHub.pausedHint') : t('admin.groups.modelHub.guidance') }}
        </p>

        <div v-if="draft.models.length" class="grid gap-4 md:grid-cols-[2fr_3fr]">
          <div class="min-w-0 space-y-2">
            <div class="flex gap-2">
              <input v-model="search" type="search" class="input min-w-0 flex-1"
                :aria-label="t('admin.groups.modelHub.search')" :placeholder="t('admin.groups.modelHub.search')" />
              <Select v-model="capability" class="w-32" :aria-label="t('admin.groups.modelHub.all')" :options="capabilities" />
            </div>
            <div class="flex flex-wrap items-center justify-between gap-2 text-xs text-muted">
              <label class="flex items-center gap-2">
                <input v-model="selectedOnly" type="checkbox" />
                {{ t('admin.groups.modelHub.onlyEnabled') }}
              </label>
              {{ t('admin.groups.modelHub.selected', { count: selected.length, total: draft.models.length }) }}
            </div>
            <div ref="list" class="max-h-44 overflow-y-auto rounded-lg border border-default md:max-h-[45vh]">
              <div v-for="{ item, index } in filtered" :key="index" :data-index="index"
                class="flex items-center gap-2 border-b border-default px-3 last:border-0"
                :class="active?.index === index ? 'bg-primary/10' : 'hover:bg-elevated'">
                <input type="checkbox" :aria-label="item.id" :checked="item.enabled"
                  :disabled="busy || !item.available" @change="toggleModel(index)" />
                <button type="button" class="min-w-0 flex-1 py-2 text-left [overflow-wrap:anywhere]"
                  :aria-pressed="active?.index === index" @click="focus = index">
                  <span class="block font-medium text-highlighted">{{ item.name || item.id }}</span>
                  <span v-if="item.name && item.name !== item.id" class="block font-mono text-xs text-muted">{{ item.id }}</span>
                  <span class="flex flex-wrap gap-x-2 text-xs text-muted">
                    {{ t('admin.groups.modelHub.capability.' + item.capability) }}
                    <span v-if="!item.available">{{ t('admin.groups.modelHub.unavailable') }}</span>
                    <span v-else-if="item.enabled" :class="ready(item) ? 'text-success' : 'text-warning'">
                      {{ ready(item) ? t('admin.groups.modelHub.verified') : t('admin.groups.modelHub.unverified') }}
                    </span>
                  </span>
                </button>
              </div>
              <p v-if="!filtered.length" class="p-5 text-center text-muted">{{ t('admin.groups.modelHub.noMatch') }}</p>
            </div>
          </div>
          <ModelHubFields v-if="active" :key="[draft.group_id, draft.revision, active.index, active.item.enabled].join(':')"
            v-model="draft.models[active.index]" :busy="busy" />
        </div>
        <p v-else class="py-6 text-center text-muted">{{ t('admin.groups.modelHub.empty') }}</p>
      </template>
      <p v-else-if="!error" class="py-6 text-center text-muted">{{ t('admin.groups.modelHub.unbound') }}</p>
    </div>
    <template #footer>
      <div class="flex flex-wrap items-center justify-end gap-2">
        <div v-if="tab === 'catalog' && invalid.length" class="mr-auto flex flex-wrap items-center gap-1 text-sm text-warning">
          {{ t('admin.groups.modelHub.invalid', { count: invalid.length }) }}
          <UButton variant="link" size="sm" @click="showInvalid">{{ t('admin.groups.modelHub.findInvalid') }}</UButton>
        </div>
        <UButton color="neutral" variant="outline" :disabled="busy" @click="request('close')">
          {{ t('common.close') }}
        </UButton>
        <template v-if="tab === 'catalog' && draft">
          <UButton v-if="dirty" color="neutral" variant="outline" :disabled="busy" @click="request('reload')">
            {{ t('admin.groups.modelHub.discard') }}
          </UButton>
          <UButton :disabled="!canSave" data-testid="hub-save" @click="submit('save')">
            {{ operation === 'save' ? t('common.saving') : t('common.save') }}
          </UButton>
        </template>
      </div>
    </template>
  </BaseDialog>
  <ConfirmDialog :show="!!confirm" :title="t('admin.groups.modelHub.discard')"
    :message="t('admin.groups.modelHub.discardHint')" :confirm-text="t('admin.groups.modelHub.discard')"
    danger @cancel="confirm = null" @confirm="confirm && proceed(confirm)" />
</template>

<script setup lang="ts">
import { computed, nextTick, onMounted, ref, shallowRef } from 'vue'
import { useI18n } from 'vue-i18n'
import UButton from '@nuxt/ui/components/Button.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import Select from '@/components/common/Select.vue'
import Toggle from '@/components/common/Toggle.vue'
import Icon from '@/components/icons/Icon.vue'
import { useAppStore } from '@/stores/app'
import { formatDateTimeToMinute } from '@/utils/format'
import { modelHubAdmin, type HubCatalog } from './api'
import { ready } from './settings'
import ModelHubFields from './ModelHubFields.vue'
import ModelHubReview from './ModelHubReview.vue'

const emit = defineEmits<{ close: [], saved: [] }>()
const { t } = useI18n()
const app = useAppStore()
const tab = ref<'catalog' | 'pending'>('catalog')
const confirm = ref<'close' | 'reload' | null>(null)
const operation = ref<'load' | 'save' | 'sync' | null>(null)
const reviewBusy = ref(false)
const busy = computed(() => !!operation.value || reviewBusy.value)
const error = ref('')
const alert = ref<HTMLElement>()
const stale = computed(() => !!error.value && error.value !== 'saveFailed')
const catalogs = shallowRef<HubCatalog[]>([])
const draft = ref<HubCatalog>()
const groups = computed(() => catalogs.value.map(g => ({ value: g.group_id, label: [g.name, '#' + g.group_id].join(' ') })))
const original = computed(() => catalogs.value.find(g => g.group_id === draft.value?.group_id))
const dirty = computed(() => JSON.stringify(draft.value) !== JSON.stringify(original.value))
const search = ref('')
const capability = ref('')
const selectedOnly = ref(false)
const focus = ref(0)
const list = ref<HTMLElement>()
const entries = computed(() => (draft.value?.models ?? []).map((item, index) => ({ item, index })))
const selected = computed(() => entries.value.filter(({ item }) => item.enabled))
const invalid = computed(() => selected.value.filter(({ item }) => !ready(item)))
const canSave = computed(() => !!draft.value?.revision && !busy.value && !stale.value && dirty.value && !invalid.value.length)
const capabilities = computed(() => [
  { value: '', label: t('admin.groups.modelHub.all') },
  ...Array.from(new Set(entries.value.map(({ item }) => item.capability)), value => ({
    value, label: t('admin.groups.modelHub.capability.' + value)
  }))
])
const filtered = computed(() => {
  const query = search.value.trim().toLowerCase()
  return (selectedOnly.value ? selected.value : entries.value).filter(({ item }) =>
    (!capability.value || item.capability === capability.value) &&
    (!query || item.id.toLowerCase().includes(query) || item.name?.toLowerCase().includes(query))
  )
})
const active = computed(() => filtered.value.find(entry => entry.index === focus.value) ?? filtered.value[0])

function resetFilters() {
  search.value = capability.value = ''
  selectedOnly.value = false
}

async function showInvalid() {
  const first = invalid.value[0]
  if (!first) return
  resetFilters()
  focus.value = first.index
  await nextTick()
  list.value?.querySelector<HTMLElement>(`[data-index="${first.index}"] button`)?.focus()
}

function toggleModel(index: number) {
  const item = draft.value?.models[index]
  if (busy.value || !item?.available || !draft.value || !original.value) return
  focus.value = index
  if (item.enabled) {
    draft.value.models[index] = { ...structuredClone(original.value.models[index]), enabled: false, verified: false }
  } else {
    item.enabled = true
    item.verified = false
  }
}

function selectGroup(id: number) {
  const group = catalogs.value.find(g => g.group_id === id)
  draft.value = group && structuredClone(group)
  resetFilters()
  focus.value = 0
}

function switchGroup(id: number) {
  if (busy.value || dirty.value) return
  if (stale.value) void load(id)
  else selectGroup(id)
}

function request(action: 'close' | 'reload') {
  if (busy.value) return
  if (dirty.value) confirm.value = action
  else proceed(action)
}

function proceed(action: 'close' | 'reload') {
  confirm.value = null
  if (action === 'close') emit('close')
  else void load()
}

async function load(id = draft.value?.group_id) {
  operation.value = 'load'
  try {
    const data = await modelHubAdmin.list()
    catalogs.value = data.map(group => ({ ...group, models: group.models ?? [] }))
    selectGroup(catalogs.value.find(group => group.group_id === id)?.group_id ?? catalogs.value[0]?.group_id)
    error.value = ''
  } catch {
    error.value = 'loadFailed'
  } finally {
    operation.value = null
  }
}

async function submit(action: 'save' | 'sync') {
  const group = draft.value
  if (!group || busy.value || stale.value || (action === 'save' ? !canSave.value : dirty.value)) return
  operation.value = action
  try {
    const result = await modelHubAdmin[action](group)
    if (result.group_id !== group.group_id || !Number.isSafeInteger(result.revision) ||
        result.revision <= group.revision || !Array.isArray(result.models) || typeof result.paused !== 'boolean') {
      throw new Error('Invalid catalog response')
    }
    catalogs.value = catalogs.value.map(g => g.group_id === group.group_id ? result : g)
    selectGroup(group.group_id)
    error.value = ''
    emit('saved')
    app.showSuccess(t(action === 'sync' ? 'admin.groups.modelHub.synced' : 'admin.groups.modelHub.saved'))
  } catch (cause) {
    const status = (cause as { status?: number })?.status
    if (status === 409) error.value = 'conflict'
    else if (action === 'sync') error.value = 'syncFailed'
    else error.value = status === 400 ? 'saveFailed' : 'saveUnknown'
  } finally {
    operation.value = null
    if (error.value) await nextTick(() => alert.value?.focus())
  }
}

onMounted(() => load())
</script>
