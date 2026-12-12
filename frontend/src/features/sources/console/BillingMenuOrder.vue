<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import { billingOrder } from './navigation'

const props = defineProps<{ modelValue?: string[] }>()
const emit = defineEmits<{ 'update:modelValue': [value: string[]] }>()
const { t } = useI18n()
const labels = { purchase: 'nav.recharge', vouchers: 'admin.settings.customMenu.vouchers', redeem: 'nav.redeem', orders: 'nav.myOrders' }
const items = computed(() => billingOrder(props.modelValue))
function move(index: number, offset: number) {
  const updated = [...items.value]
  const [item] = updated.splice(index, 1)
  updated.splice(index + offset, 0, item)
  emit('update:modelValue', updated)
}
</script>

<template>
  <div class="card p-6" data-test="billing-menu-order">
    <div class="flex flex-wrap items-center justify-between gap-2">
      <h2 class="text-lg font-semibold text-gray-900 dark:text-white">{{ t('admin.settings.customMenu.billingOrder') }}</h2>
      <button type="button" class="btn btn-secondary btn-sm" @click="emit('update:modelValue', billingOrder())">{{ t('common.reset') }}</button>
    </div>
    <p class="mb-3 mt-1 text-sm text-gray-500 dark:text-gray-400">{{ t('admin.settings.customMenu.billingHint') }}</p>
    <ol class="divide-y divide-gray-100 dark:divide-dark-700">
      <li v-for="(item, index) in items" :key="item" class="flex items-center gap-2 py-1 text-sm">
        <span class="w-6 tabular-nums text-gray-500 dark:text-dark-400">{{ index + 1 }}</span>
        <span class="flex-1">{{ t(labels[item]) }}</span>
        <button v-for="offset in [-1, 1]" :key="offset" type="button" class="btn btn-ghost p-2"
          :aria-label="`${t(offset < 0 ? 'admin.settings.customMenu.moveUp' : 'admin.settings.customMenu.moveDown')} ${t(labels[item])}`"
          :disabled="index + offset < 0 || index + offset >= items.length" @click="move(index, offset)">
          <Icon :name="offset < 0 ? 'arrowUp' : 'arrowDown'" size="sm" />
        </button>
      </li>
    </ol>
  </div>
</template>
