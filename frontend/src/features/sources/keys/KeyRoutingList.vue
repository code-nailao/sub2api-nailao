<template>
  <ol
    v-if="rows.length"
    ref="list"
    class="@container rounded-lg border border-default bg-elevated/40"
    :aria-label="t('keys.routing.label')"
  >
    <template v-for="(row, index) in rows" :key="index">
      <Transition
        :css="false"
        @enter="expandHeight"
        @leave="collapseHeight"
        @enter-cancelled="cancelDisclosure"
        @leave-cancelled="cancelDisclosure"
      >
        <li
          v-show="!index || expanded"
          :id="positionId(index)"
          :data-test="index ? 'smart-route-item' : 'smart-route-primary'"
          :inert="index > 0 && !expanded"
        >
          <div
            class="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-x-2 gap-y-1 px-2 py-1.5 @sm:grid-cols-[auto_minmax(0,1fr)_auto] @sm:px-3"
            :class="index > 0 && 'border-t border-default'"
          >
            <span class="text-xs font-medium text-muted tabular-nums">
              {{ index ? t('keys.routing.position', { index: index + 1 }) : t('keys.routing.primary') }}
            </span>
            <div class="col-span-2 min-w-0 @sm:col-span-1">
              <GroupBadge
                v-if="row.badge"
                v-bind="row.badge"
                :title="row.name"
                :truncate="false"
                class="max-w-full flex-wrap align-middle"
              />
              <span v-else class="text-sm text-error">{{ row.name }}</span>
            </div>
            <div
              class="col-start-2 row-start-1 flex items-center @sm:col-start-3"
              @keydown="onKeydown($event, index)"
            >
              <button
                v-for="action in actions"
                :key="action.name"
                type="button"
                class="flex size-9 items-center justify-center rounded-md text-muted hover:bg-accented/60 focus-visible:ring-2 focus-visible:ring-primary disabled:cursor-not-allowed disabled:opacity-30 @sm:size-8"
                :class="action.delta ? 'hover:text-highlighted' : 'hover:text-error'"
                :data-test="`smart-route-${index ? '' : 'primary-'}${action.name}`"
                :data-action="action.name"
                :disabled="index + action.delta < 0 || index + action.delta >= rows.length"
                :aria-label="t(action.label, { name: row.name })"
                :aria-keyshortcuts="action.delta ? (action.delta < 0 ? 'Alt+ArrowUp' : 'Alt+ArrowDown') : undefined"
                :title="t(action.label, { name: row.name })"
                @click="change(index, action.delta)"
              >
                <Icon :name="action.icon" size="sm" aria-hidden="true" />
              </button>
            </div>
          </div>

          <button
            v-if="!index && rows.length > 1"
            type="button"
            class="flex w-full items-center justify-between gap-2 border-t border-default px-3 py-2 text-xs font-medium text-muted hover:text-highlighted focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-primary"
            :aria-expanded="expanded"
            :aria-controls="rows.slice(1).map((_, offset) => positionId(offset + 1)).join(' ')"
            data-test="smart-routes-toggle"
            @click="expanded = !expanded"
          >
            {{ t('keys.routing.others', { count: rows.length - 1 }) }}
            <Icon name="chevronDown" size="sm" aria-hidden="true" class="motion-safe:transition-transform" :class="{ 'rotate-180': expanded }" />
          </button>
        </li>
      </Transition>
    </template>
  </ol>
</template>

<script setup lang="ts">
import { computed, nextTick, ref, useId, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import GroupBadge from '@/components/common/GroupBadge.vue'
import Icon from '@/components/icons/Icon.vue'
import { cancelDisclosure, collapseHeight, expandHeight } from '@/features/sources/key-settings/disclosureMotion'
import type { Group } from '@/types'
import { groupBadge } from './keyGroups'
import { isImeKey } from './keyboard'

const props = defineProps<{ ids: number[]; groups: Group[]; rates: Record<number, number> }>()
const emit = defineEmits<{ change: [ids: number[]] }>()
const { t } = useI18n()
const list = ref<HTMLElement>()
const prefix = useId()
const positionId = (index: number) => `${prefix}-route-${index}`
const rows = computed(() => props.ids.map(id => {
  const group = props.groups.find(item => item.id === id)
  return group
    ? { name: group.name, badge: groupBadge(group, props.rates) }
    : { name: t('keys.routing.unavailable', { id }), badge: null }
}))
const expanded = ref(false)
const actions = [
  { name: 'up', icon: 'arrowUp', label: 'keys.routing.up', delta: -1 },
  { name: 'down', icon: 'arrowDown', label: 'keys.routing.down', delta: 1 },
  { name: 'remove', icon: 'x', label: 'keys.routing.remove', delta: 0 }
] as const

watch(() => props.ids.length, (count, before) => {
  if (count < 2) expanded.value = false
  else if (before === 1) expanded.value = true
})

function onKeydown(event: KeyboardEvent, index: number) {
  if (isImeKey(event) || !event.altKey || !['ArrowDown', 'ArrowUp'].includes(event.key)) return
  event.preventDefault()
  change(index, event.key === 'ArrowUp' ? -1 : 1)
}

async function change(index: number, delta: number) {
  const ids = [...props.ids]
  const next = index + delta
  if (next < 0 || next >= ids.length) return
  const [id] = ids.splice(index, 1)
  if (delta) {
    ids.splice(next, 0, id)
    expanded.value = true
  }
  emit('change', ids)
  await nextTick()
  // Follow the moved group, including when it crosses the disclosure boundary.
  const row = list.value?.children[Math.min(next, ids.length - 1)]
  const action = delta < 0 ? 'up' : delta > 0 ? 'down' : 'remove'
  const target = row?.querySelector<HTMLButtonElement>(`[data-action="${action}"]:enabled`) ??
    row?.querySelector<HTMLButtonElement>('[data-action]:enabled') ?? document.getElementById('key-form-group')
  target?.focus({ preventScroll: true })
  target?.scrollIntoView?.({ block: 'nearest' })
}
</script>
