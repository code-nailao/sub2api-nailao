<script setup lang="ts">
import { computed, onScopeDispose, reactive, ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import UButton from '@nuxt/ui/components/Button.vue'
import { getAll } from '@/api/admin/groups'
import BaseDialog from '@/components/common/BaseDialog.vue'
import PlatformIcon from '@/components/common/PlatformIcon.vue'
import Icon from '@/components/icons/Icon.vue'
import type { AdminGroup } from '@/types'
import { visibilityAPI, type QualityVisibility } from './visibilityApi'
import './probePending.css'

const zh = {
  title: '按分组管理探针与指标',
  rule: '每列单独判断：账号的所有启用分组都勾选时才排除。没有启用分组则保留。',
  effect: '排除探针会隐藏「未检测」，并跳过全量和新建检测。已启用、暂停、待核对和隔离的入口仍保留。隐藏指标只影响列表。',
  safe: '保存不会启停计划或发起检测。',
  search: '搜索分组名或编号', placeholder: '名称或编号', sort: '分组排序', order: '分组顺序', name: '按名称', id: '按编号',
  groups: '分组', matches: '匹配 {count} 组', probe: '排除探针', metrics: '隐藏指标', all: '切换匹配的有效分组：{column}',
  missing: '分组不可用', empty: '暂无分组', noMatch: '没有匹配的分组', loading: '加载中…',
  loadFailed: '无法读取排除设置或分组。', retry: '重试', close: '关闭', save: '保存排除设置', saving: '保存中…',
  saved: '已保存，未更改检测计划。', failed: '保存失败，请核对分组或重新载入。',
  conflict: '设置已在别处更新。重新载入会替换当前草稿。', reload: '重新载入'
}
const en: typeof zh = {
  title: 'Group exclusions',
  rule: 'Each column applies only when all active groups of an account are checked. Ungrouped accounts stay visible.',
  effect: 'Skip bulk and new probes without hiding active, paused, unresolved or isolated probes. Metrics are hidden only in the list.',
  safe: 'Saving never starts a probe or changes a schedule.',
  search: 'Group name or ID', placeholder: 'Name or ID', sort: 'Sort groups', order: 'Group order', name: 'By name', id: 'By ID',
  groups: 'Groups', matches: 'Matches: {count}', probe: 'Skip probes', metrics: 'Hide metrics', all: 'Toggle matching active groups: {column}',
  missing: 'Unavailable group', empty: 'No groups', noMatch: 'No matching groups', loading: 'Loading…',
  loadFailed: 'Could not load the settings or groups.', retry: 'Retry', close: 'Close', save: 'Save exclusions', saving: 'Saving…',
  saved: 'Saved. No schedules changed.', failed: 'Save failed. Check the groups or reload.',
  conflict: 'Settings changed elsewhere. Reloading will replace this draft.', reload: 'Reload'
}
const { t: tr, locale } = useI18n({ useScope: 'local', messages: { zh, en } })
const props = defineProps<{ open: boolean }>()
const emit = defineEmits<{ close: []; changed: [] }>()
const saved = shallowRef<QualityVisibility>()
const groups = shallowRef<AdminGroup[]>([])
const selected = reactive({ probe: new Set<number>(), metrics: new Set<number>() })
const search = ref('')
const order = ref<'order' | 'name' | 'id'>('order')
const list = ref<HTMLElement>()
const pending = ref<'load' | 'save'>()
const writing = computed(() => pending.value === 'save')
const notice = ref<'saved' | 'failed' | 'conflict'>()
let generation = 0

const keys = ['probe', 'metrics'] as const
type Column = typeof keys[number]
const original = computed(() => ({
  probe: new Set(saved.value?.probe_excluded_group_ids),
  metrics: new Set(saved.value?.metrics_excluded_group_ids)
}))
const dirty = computed(() => keys.some(key => selected[key].size !== original.value[key].size ||
  [...selected[key]].some(id => !original.value[key].has(id))))
const canSave = computed(() => !!saved.value && dirty.value && !pending.value && notice.value !== 'conflict')

const options = computed(() => {
  const active = groups.value.filter(group => group.status === 'active')
  const byID = new Map(active.map(group => [group.id, group]))
  // Retain previously selected IDs no longer returned by the active-group API.
  // They can be cleared explicitly, not silently lost by editing the other column.
  const ids = new Set([...byID.keys(), ...original.value.probe, ...original.value.metrics])
  const collator = new Intl.Collator(locale.value, { numeric: true, sensitivity: 'base' })
  return [...ids].map(id => {
    const group = byID.get(id)
    return { id, group, name: group?.name ?? tr('missing') }
  }).sort((a, b) => {
    if (!a.group || !b.group) return Number(!!b.group) - Number(!!a.group) || a.id - b.id
    if (order.value === 'name') return collator.compare(a.name, b.name) || a.id - b.id
    if (order.value === 'order') return a.group.sort_order - b.group.sort_order || a.id - b.id
    return a.id - b.id
  })
})
const matches = computed(() => {
  const term = search.value.trim().toLowerCase()
  return term ? options.value.filter(row => row.name.toLowerCase().includes(term) || ('#' + row.id).includes(term)) : options.value
})
const activeMatches = computed(() => matches.value.filter(row => row.group))
const columns = computed(() => keys.map(key => {
  const count = activeMatches.value.filter(row => selected[key].has(row.id)).length
  const all = count > 0 && count === activeMatches.value.length
  return { key, all, some: count > 0 && !all }
}))

function toggleMatches(key: Column, check: boolean) {
  for (const { id } of activeMatches.value) {
    if (check) selected[key].add(id)
    else selected[key].delete(id)
  }
}

function seed(data: QualityVisibility) {
  saved.value = data
  for (const key of keys) selected[key] = new Set(original.value[key])
}

async function load() {
  if (!props.open || pending.value) return
  const request = ++generation
  pending.value = 'load'
  notice.value = undefined
  saved.value = undefined
  try {
    const [policy, available] = await Promise.all([visibilityAPI.get(), getAll('openai')])
    if (request !== generation || !Array.isArray(available)) return
    groups.value = available.filter(group => group.platform === 'openai')
    seed(policy)
  } catch {
    // A partial read must not become an editable empty policy.
    if (request === generation) saved.value = undefined
  } finally {
    if (request === generation) pending.value = undefined
  }
}

async function save() {
  if (!canSave.value || !saved.value) return
  const request = ++generation
  pending.value = 'save'
  notice.value = undefined
  const ids = (key: Column) => [...selected[key]].sort((a, b) => a - b)
  try {
    const data = await visibilityAPI.save({
      revision: saved.value.revision,
      probe_excluded_group_ids: ids('probe'),
      metrics_excluded_group_ids: ids('metrics')
    })
    if (request !== generation) return
    seed(data)
    notice.value = 'saved'
    emit('changed')
  } catch (error) {
    if (request === generation) notice.value = (error as { status?: number })?.status === 409 ? 'conflict' : 'failed'
  } finally {
    if (request === generation) pending.value = undefined
  }
}

watch([search, order], () => { if (list.value) list.value.scrollTop = 0 })
watch(dirty, changed => { if (changed && notice.value === 'saved') notice.value = undefined })
watch(() => props.open, open => {
  generation++
  pending.value = undefined
  if (!open) return
  order.value = 'order'
  search.value = ''
  void load()
}, { immediate: true })
onScopeDispose(() => { generation++ })
</script>

<template>
  <BaseDialog :show="open" :title="tr('title')" width="wide"
    :close-button-disabled="writing" :close-on-escape="!writing" :close-on-click-outside="!writing && !dirty"
    @close="!writing && emit('close')">
    <div class="quality-visibility text-sm text-default" :aria-busy="!!pending">
      <div v-if="!saved" class="flex min-h-48 flex-col items-center justify-center gap-3 text-muted">
        <span v-if="pending" role="status" class="probe-delayed">{{ tr('loading') }}</span>
        <template v-else>
          <p role="alert" class="text-error">{{ tr('loadFailed') }}</p>
          <UButton type="button" variant="outline" color="neutral" @click="load">{{ tr('retry') }}</UButton>
        </template>
      </div>
      <template v-else>
        <p class="leading-5 text-highlighted">{{ tr('rule') }}</p>
        <p class="mt-1 text-xs leading-5 text-muted">{{ tr('effect') }}</p>
        <div class="my-3 flex gap-2">
          <label class="relative min-w-0 flex-1">
            <Icon name="search" size="sm" aria-hidden="true" class="pointer-events-none absolute left-3 top-1/2 -translate-y-1/2 text-muted" />
            <input v-model="search" type="search" autocomplete="off" :aria-label="tr('search')" :placeholder="tr('placeholder')"
              class="input w-full min-w-0 pl-9 text-base sm:text-sm" />
          </label>
          <select v-model="order" :aria-label="tr('sort')" class="input w-auto! shrink-0 text-sm">
            <option v-for="key in ['order', 'name', 'id']" :key="key" :value="key">{{ tr(key) }}</option>
          </select>
        </div>
        <div ref="list" class="h-[min(40dvh,20rem)] scroll-pt-16 overflow-auto overscroll-contain rounded-lg border border-default [scrollbar-gutter:stable]">
          <table class="w-full table-fixed text-left">
            <thead class="sticky top-0 z-10 bg-elevated text-xs text-toned">
              <tr>
                <th scope="col" class="px-2 font-medium sm:px-3">
                  {{ tr('groups') }} · {{ options.length }}
                  <span v-if="search.trim()" role="status" class="block font-normal text-muted">{{ tr('matches', { count: matches.length }) }}</span>
                </th>
                <th v-for="{ key, all, some } in columns" :key="key" scope="col" class="w-20 text-center font-medium sm:w-28">
                  <label class="flex min-h-12 cursor-pointer flex-col items-center justify-center gap-1 py-1.5 has-disabled:cursor-not-allowed">
                    <span>{{ tr(key) }} <span class="whitespace-nowrap tabular-nums">· {{ selected[key].size }}</span></span>
                    <input type="checkbox" class="size-4 cursor-[inherit] accent-primary" :checked="all" :indeterminate="some"
                      :aria-label="tr('all', { column: tr(key) })" :title="tr('all', { column: tr(key) })"
                      :disabled="writing || !activeMatches.length" @change="toggleMatches(key, !all)" />
                  </label>
                </th>
              </tr>
            </thead>
            <tbody class="divide-y divide-default">
              <tr v-for="row in matches" :key="row.id" class="hover:bg-elevated/50 focus-within:bg-elevated/50">
                <th scope="row" class="px-2 py-1.5 font-normal sm:px-3">
                  <div class="flex items-center gap-1.5">
                    <PlatformIcon v-if="row.group" :platform="row.group.platform" size="sm" aria-hidden="true" class="shrink-0" />
                    <span class="min-w-0 [overflow-wrap:anywhere]" :class="row.group ? 'text-highlighted' : 'text-muted'">
                      {{ row.name }} <span class="text-xs tabular-nums text-muted">#{{ row.id }}</span>
                    </span>
                  </div>
                </th>
                <td v-for="key in keys" :key="key" :class="{ 'bg-primary/5': selected[key].has(row.id) }">
                  <label class="flex min-h-11 cursor-pointer items-center justify-center has-disabled:cursor-not-allowed">
                    <input v-model="selected[key]" :value="row.id" type="checkbox" :name="key"
                      :aria-label="tr(key) + ' · ' + row.name + ' #' + row.id" class="size-4 cursor-[inherit] accent-primary"
                      :disabled="writing || (!row.group && !original[key].has(row.id))" />
                  </label>
                </td>
              </tr>
            </tbody>
          </table>
          <p v-if="!matches.length" role="status" class="py-8 text-center text-muted">{{ tr(options.length ? 'noMatch' : 'empty') }}</p>
        </div>
      </template>
    </div>
    <template #footer>
      <div class="flex w-full flex-wrap items-center justify-end gap-2">
        <p v-if="saved" class="mr-auto w-full text-xs leading-5 sm:w-auto sm:flex-1"
          :role="notice && notice !== 'saved' ? 'alert' : 'status'"
          :class="notice === 'saved' ? 'text-success' : notice ? 'text-error' : 'text-muted'">{{ tr(notice ?? 'safe') }}</p>
        <UButton type="button" color="neutral" variant="outline" :disabled="writing" @click="emit('close')">{{ tr('close') }}</UButton>
        <UButton v-if="notice === 'conflict' || notice === 'failed'" type="button" color="neutral" variant="outline" @click="load">{{ tr('reload') }}</UButton>
        <UButton v-if="saved && notice !== 'conflict'" type="button" :disabled="!canSave" :aria-busy="writing"
          @click="save">{{ tr(writing ? 'saving' : 'save') }}</UButton>
      </div>
    </template>
  </BaseDialog>
</template>

<style scoped>
:global(.modal-content:has(.quality-visibility)) { max-width: 39rem; }
</style>
