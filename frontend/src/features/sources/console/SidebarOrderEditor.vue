<script setup lang="ts">
import { computed, nextTick, ref, useId } from 'vue'
import { useI18n } from 'vue-i18n'
import { VueDraggable } from 'vue-draggable-plus'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import { useAppStore } from '@/stores'
import { useAdminSettingsStore } from '@/stores/adminSettings'
import type { CustomMenuItem, SidebarOrder } from '@/types'
import { FeatureFlags } from '@/utils/featureFlags'
import { resolveSiteBillingMode } from '@/utils/siteBillingMode'
import { billingOrder as defaultBillingOrder } from './navigation'
import {
  projectBillingOrder, serializeSidebar, sidebarDraft,
  type SidebarDraft, type SidebarEntry, type SidebarRole,
} from './sidebarOrder'

const props = defineProps<{
  userOrder?: SidebarOrder
  adminOrder?: SidebarOrder
  billingOrder?: string[]
  customMenuItems?: CustomMenuItem[]
}>()
const emit = defineEmits<{
  'update:userOrder': [value: SidebarOrder]
  'update:adminOrder': [value: SidebarOrder]
  'update:billingOrder': [value: string[]]
}>()

const { t } = useI18n()
const { t: text } = useI18n({
  useScope: 'local',
  messages: {
    zh: {
      title: '侧边栏排序', user: '用户区', admin: '管理区',
      hint: '管理员的个人菜单沿用用户区顺序。应用后请保存系统设置。',
      sort: '拖动手柄或按 ↑ ↓ 调整顺序。一级菜单可用 ← → 或「移至」跨组移动，子菜单只能在原父级内排序。',
      visibility: '这里列出所有可排序的入口。实际显示取决于已保存的功能开关、模式和权限。',
      pending: '新增的自定义链接需要先保存系统设置，再调整位置。',
      empty: '拖到这里加入此组，空组在侧栏中隐藏', simple: '仅简单模式', conditional: '按设置显示',
      hidden: '当前隐藏', move: '移至', moveItem: '将「{name}」移至其他分组', reset: '恢复默认',
      collapse: '收起全部', expand: '展开全部',
    },
    en: {
      title: 'Sidebar order', user: 'User menu', admin: 'Admin menu',
      hint: 'Personal links for admins follow the user menu. Save system settings after applying changes.',
      sort: 'Drag a handle or press ↑ ↓ to reorder. Use ← → or “Move to” to switch groups. Submenus stay under their parent.',
      visibility: 'All sortable entries are listed. Saved feature settings, mode and permissions determine which ones appear.',
      pending: 'Save system settings before arranging new custom links.',
      empty: 'Drop here to add a link. Empty groups are hidden.', simple: 'Simple mode only', conditional: 'Conditional',
      hidden: 'Currently hidden', move: 'Move to', moveItem: 'Move {name} to another group', reset: 'Restore defaults',
      collapse: 'Collapse all', expand: 'Expand all',
    },
  },
})
const app = useAppStore()
const admin = useAdminSettingsStore()
const id = useId()
const show = ref(false)
const role = ref<SidebarRole>('user')
const collapsed = ref(false)
const draft = ref<SidebarDraft>([])
const editor = ref<HTMLElement>()
const pending = computed(() => Array.isArray(props.customMenuItems) && props.customMenuItems.some(item =>
  item?.visibility === role.value && (typeof item.id !== 'string' || !item.id.trim())))
let resetSnapshot: string | undefined

function open(target: SidebarRole) {
  role.value = target
  const order = target === 'user' ? props.userOrder : props.adminOrder
  draft.value = sidebarDraft(target, props.customMenuItems, window.location.origin, order, props.billingOrder)
  resetSnapshot = undefined
  collapsed.value = false
  show.value = true
}

function reset() {
  draft.value = sidebarDraft(role.value, props.customMenuItems, window.location.origin)
  // An untouched reset should follow future defaults instead of pinning today's menu.
  resetSnapshot = JSON.stringify(serializeSidebar(draft.value))
}

function apply() {
  const order = serializeSidebar(draft.value)
  const useDefaults = resetSnapshot !== undefined && resetSnapshot === JSON.stringify(order)
  const value = useDefaults ? {} : order
  if (role.value === 'admin') {
    emit('update:adminOrder', value)
  } else {
    emit('update:userOrder', value)
    const previous = resetSnapshot ? undefined : props.billingOrder
    const billing = useDefaults ? defaultBillingOrder()
      : projectBillingOrder(draft.value, props.customMenuItems, window.location.origin, previous)
    emit('update:billingOrder', billing)
  }
  show.value = false
}

function label(item: SidebarEntry) {
  if (item.path.startsWith('/custom/')) return item.label
  if (item.path === '/purchase') {
    const mode = resolveSiteBillingMode(app.cachedPublicSettings)
    if (mode === 'recharge_only') return t('nav.recharge')
    if (mode === 'subscription_only') return t('nav.subscribe')
  }
  return t(item.label)
}

function visibility(item: SidebarEntry) {
  const flag = item.flag
  if (!flag) return ''
  let enabled
  if (flag === 'adminPayment') enabled = admin.loaded ? admin.paymentEnabled : undefined
  else if (flag === 'ops') enabled = admin.loaded ? admin.opsMonitoringEnabled : undefined
  else enabled = app.cachedPublicSettings?.[FeatureFlags[flag].key]
  if (enabled === false) return text('hidden')
  return enabled === true ? '' : text('conditional')
}

async function move<T>(event: KeyboardEvent, list: T[], index: number, offset: number) {
  const target = index + offset
  if (target < 0 || target >= list.length) return
  const row = event.currentTarget as HTMLElement
  list.splice(target, 0, list.splice(index, 1)[0])
  await nextTick()
  row.focus()
  row.scrollIntoView?.({ block: 'nearest' })
}

async function moveTo(source: SidebarDraft[number], index: number, target?: SidebarDraft[number]) {
  if (!target || source === target) return
  const [item] = source.items.splice(index, 1)
  target.items.push(item)
  await nextTick()
  editor.value?.querySelector<HTMLElement>(`[data-sort-item="${item.path}"]`)?.focus()
}

function changeGroup(event: Event, group: SidebarDraft[number], index: number) {
  const name = (event.target as HTMLSelectElement).value
  return moveTo(group, index, draft.value.find(target => target.name === name))
}
</script>

<template>
  <section class="card flex flex-wrap items-center justify-between gap-4 p-6" data-test="sidebar-order-editor">
    <div class="min-w-0 flex-[1_1_20rem]">
      <h2 class="text-lg font-semibold text-gray-900 dark:text-white">{{ text('title') }}</h2>
      <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">{{ text('hint') }}</p>
    </div>
    <div class="flex flex-wrap gap-2">
      <button v-for="target in (['user', 'admin'] as const)" :key="target" type="button" class="btn btn-secondary"
        :data-test="`sidebar-order-${target}`" @click="open(target)">
        <Icon name="arrowsUpDown" size="sm" aria-hidden="true" />{{ text(target) }}
      </button>
    </div>
  </section>
  <BaseDialog :show="show" :title="`${text('title')} · ${text(role)}`" width="wide" @close="show = false">
    <div ref="editor" class="text-sm text-gray-800 dark:text-gray-100">
      <p :id="id" class="mb-1">{{ text('sort') }}</p>
      <div class="mb-3 flex flex-wrap items-center justify-between gap-2 text-gray-500 dark:text-gray-400">
        <span class="flex-[1_1_18rem]">{{ text('visibility') }}</span>
        <button type="button" class="btn btn-ghost btn-sm" @click="collapsed = !collapsed">
          {{ text(collapsed ? 'expand' : 'collapse') }}
        </button>
      </div>
      <p v-if="pending" class="mb-3 text-xs text-amber-700 dark:text-amber-400">{{ text('pending') }}</p>
      <VueDraggable v-model="draft" tag="ol" handle=".section-grip" :animation="180" class="space-y-3">
        <li v-for="(group, g) in draft" :key="group.name" :data-sort-section="group.name" tabindex="0"
          :aria-label="t(`nav.sections.${group.name}`)" :aria-describedby="id"
          class="sort-row border border-gray-200 bg-gray-50 dark:border-dark-600 dark:bg-dark-900"
          @keydown.up.self.prevent="move($event, draft, g, -1)" @keydown.down.self.prevent="move($event, draft, g, 1)">
          <div class="flex items-center gap-2 px-3 py-2 font-semibold">
            <span class="sort-grip section-grip"><Icon name="menu" size="md" /></span>
            {{ t(`nav.sections.${group.name}`) }}
            <span class="ml-auto text-xs font-normal tabular-nums text-gray-500 dark:text-gray-400">#{{ g + 1 }}</span>
          </div>
          <VueDraggable v-show="!collapsed" v-model="group.items" tag="ol" :group="`sidebar-items-${id}`"
            handle=".item-grip" :animation="180" :swap-threshold="0.65" :fallback-on-body="true"
            class="item-list mx-2 mb-2 min-h-10 space-y-1.5" :data-empty="group.items.length ? undefined : text('empty')">
            <li v-for="(item, i) in group.items" :key="item.path" :data-sort-item="item.path" tabindex="0"
              :aria-label="label(item)" :aria-describedby="id"
              class="sort-row border border-gray-200 bg-white dark:border-dark-600 dark:bg-dark-800"
              @keydown.up.self.prevent="move($event, group.items, i, -1)" @keydown.down.self.prevent="move($event, group.items, i, 1)"
              @keydown.left.self.prevent="moveTo(group, i, draft[g - 1])" @keydown.right.self.prevent="moveTo(group, i, draft[g + 1])">
              <div class="flex items-center gap-2 px-3 py-1.5">
                <span class="sort-grip item-grip"><Icon name="menu" size="sm" /></span>
                <span class="sort-label">
                  <span class="min-w-0 flex-1 break-words font-medium">
                    {{ label(item) }}
                    <span v-if="item.path.startsWith('/custom/')" class="ml-1 text-xs font-normal text-gray-500 dark:text-gray-400">{{ item.path }}</span>
                  </span>
                  <span v-if="item.simpleOnly" class="sort-note">{{ text('simple') }}</span>
                  <span v-if="item.flag" class="sort-note">{{ visibility(item) }}</span>
                </span>
                <label class="relative flex shrink-0 items-center gap-1 rounded-md px-1.5 py-1 text-xs text-gray-500 hover:bg-gray-100 focus-within:ring-2 focus-within:ring-primary-500 dark:text-gray-400 dark:hover:bg-dark-700">
                  <span class="hidden sm:inline">{{ text('move') }}</span><Icon name="arrowRight" size="sm" />
                  <select :value="group.name" :aria-label="text('moveItem', { name: label(item) })" class="absolute inset-0 w-full cursor-pointer opacity-0"
                    @change="changeGroup($event, group, i)">
                    <option v-for="target in draft" :key="target.name" :value="target.name" :disabled="group.name === target.name">
                      {{ t(`nav.sections.${target.name}`) }}
                    </option>
                  </select>
                </label>
              </div>
              <VueDraggable v-if="item.children" v-model="item.children" tag="ol" handle=".child-grip" :animation="180"
                class="mb-2 ml-7 mr-2 space-y-1 border-l border-gray-200 pl-2 dark:border-dark-600">
                <li v-for="(child, c) in item.children" :key="child.path" :data-sort-child="child.path" tabindex="0"
                  :aria-label="label(child)" :aria-describedby="id"
                  class="sort-row flex items-center gap-2 bg-gray-50 px-2 py-1.5 dark:bg-dark-700"
                  @keydown.up.self.prevent="move($event, item.children, c, -1)" @keydown.down.self.prevent="move($event, item.children, c, 1)">
                  <span class="sort-grip child-grip"><Icon name="menu" size="sm" /></span>
                  <span class="sort-label">
                    <span class="min-w-0 flex-1 break-words">{{ label(child) }}</span>
                    <span v-if="item.flag || child.flag" class="sort-note">{{ visibility(item) || visibility(child) }}</span>
                  </span>
                </li>
              </VueDraggable>
            </li>
          </VueDraggable>
        </li>
      </VueDraggable>
    </div>
    <template #footer>
      <div class="flex w-full flex-wrap items-center gap-2 max-sm:[&>.btn]:px-2">
        <button type="button" class="btn btn-ghost mr-auto" data-test="sidebar-order-reset" @click="reset">{{ text('reset') }}</button>
        <button type="button" class="btn btn-secondary" data-test="sidebar-order-cancel" @click="show = false">{{ t('common.cancel') }}</button>
        <button type="button" class="btn btn-primary" data-test="sidebar-order-apply" @click="apply">{{ t('common.apply') }}</button>
      </div>
    </template>
  </BaseDialog>
</template>

<style scoped>
.sort-row {
  @apply rounded-lg focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary-500;
}
.sort-grip {
  @apply -m-2 inline-flex shrink-0 cursor-grab touch-none select-none p-2 text-gray-400 active:cursor-grabbing;
}
.sort-label {
  @apply flex min-w-0 flex-1 flex-col gap-x-2 sm:flex-row sm:items-center;
}
.sort-note {
  @apply text-xs text-gray-500 empty:hidden dark:text-gray-400;
}
.item-list[data-empty]::before {
  content: attr(data-empty);
  @apply block rounded-lg border border-dashed border-gray-300 p-2 text-center text-xs text-gray-500 dark:border-dark-600 dark:text-gray-400;
}
.sortable-ghost {
  @apply opacity-40;
}
</style>
