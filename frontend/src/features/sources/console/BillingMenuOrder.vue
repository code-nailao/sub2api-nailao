<script setup lang="ts">
import { computed, nextTick, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { VueDraggable } from 'vue-draggable-plus'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import { billingOrder } from './navigation'

const props = defineProps<{ modelValue?: string[] }>()
const emit = defineEmits<{ 'update:modelValue': [value: string[]] }>()
const { t } = useI18n()
const labels = { purchase: 'nav.recharge', vouchers: 'admin.settings.customMenu.vouchers', redeem: 'nav.redeem', orders: 'nav.myOrders' }
const items = computed(() => billingOrder(props.modelValue))
const draft = ref(billingOrder())
const show = ref(false)

function open() {
  draft.value = [...items.value]
  show.value = true
}
function apply() {
  emit('update:modelValue', [...draft.value])
  show.value = false
}
async function move(event: KeyboardEvent, index: number, offset: number) {
  const target = index + offset
  if (target < 0 || target >= draft.value.length) return
  const row = event.currentTarget as HTMLElement
  const [item] = draft.value.splice(index, 1)
  draft.value.splice(target, 0, item)
  await nextTick()
  row.focus()
}
</script>

<template>
  <div class="card flex flex-wrap items-center justify-between gap-4 p-6" data-test="billing-menu-order">
    <div>
      <h2 class="text-lg font-semibold text-gray-900 dark:text-white">{{ t('admin.settings.customMenu.billingOrder') }}</h2>
      <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">{{ items.map(item => t(labels[item])).join(' → ') }}</p>
    </div>
    <button type="button" class="btn btn-secondary" @click="open">
      <Icon name="arrowsUpDown" size="md" />{{ t('admin.groups.sortOrder') }}
    </button>
  </div>
  <BaseDialog :show="show" :title="t('admin.settings.customMenu.billingOrder')" width="normal" @close="show = false">
    <p id="billing-order-hint" class="mb-4 text-sm text-gray-500 dark:text-gray-400">{{ t('admin.settings.customMenu.billingHint') }}</p>
    <VueDraggable v-model="draft" :animation="200" tag="ol" class="space-y-2" data-test="billing-sort-list">
      <li v-for="(item, index) in draft" :key="item" tabindex="0" aria-describedby="billing-order-hint"
        class="flex cursor-grab touch-none items-center gap-3 rounded-lg border border-gray-200 bg-white p-3 transition-shadow hover:shadow-md focus-visible:ring-2 focus-visible:ring-primary-500 active:cursor-grabbing dark:border-dark-600 dark:bg-dark-700"
        @keydown.up.prevent="move($event, index, -1)" @keydown.down.prevent="move($event, index, 1)">
        <Icon name="menu" size="md" class="text-gray-400" />
        <span class="flex-1 font-medium text-gray-900 dark:text-white">{{ t(labels[item]) }}</span>
        <span class="text-sm tabular-nums text-gray-500 dark:text-gray-400">#{{ index + 1 }}</span>
      </li>
    </VueDraggable>
    <template #footer>
      <div class="flex w-full items-center gap-3">
        <button type="button" class="btn btn-ghost mr-auto" @click="draft = billingOrder()">{{ t('common.reset') }}</button>
        <button type="button" class="btn btn-secondary" @click="show = false">{{ t('common.cancel') }}</button>
        <button type="button" class="btn btn-primary" data-test="billing-sort-apply" @click="apply">{{ t('common.apply') }}</button>
      </div>
    </template>
  </BaseDialog>
</template>
