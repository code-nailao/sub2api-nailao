<template>
  <BaseDialog
    :show="showSortModal"
    :title="t('admin.groups.sortOrder')"
    width="normal"
    @close="closeSortModal"
  >
    <div class="space-y-4">
      <p class="text-sm text-gray-500 dark:text-gray-400">
        {{ t("admin.groups.sortOrderHint") }}
      </p>
      <VueDraggable
        v-model="sortableGroups"
        :animation="200"
        class="space-y-2"
      >
        <div
          v-for="group in sortableGroups"
          :key="group.id"
          class="flex cursor-grab items-center gap-3 rounded-lg border border-gray-200 bg-white p-3 transition-shadow hover:shadow-md active:cursor-grabbing dark:border-dark-600 dark:bg-dark-700"
        >
          <div class="text-gray-400">
            <Icon name="menu" size="md" />
          </div>
          <div class="min-w-0 flex-1 [overflow-wrap:anywhere]">
            <div class="font-medium text-gray-900 dark:text-white">
              {{ group.name }}
            </div>
            <div class="text-xs text-gray-500 dark:text-gray-400">
              <GroupPlatformBadge :platform="group.platform" />
            </div>
          </div>
          <div class="text-sm text-gray-400">#{{ group.id }}</div>
        </div>
      </VueDraggable>
    </div>

    <template #footer>
      <div class="flex flex-wrap justify-end gap-3 pt-4">
        <UButton type="button" color="neutral" variant="outline" @click="closeSortModal">
          {{ t('common.cancel') }}
        </UButton>
        <UButton type="button" :disabled="sortSubmitting" :aria-busy="sortSubmitting" @click="saveSortOrder">
          <Icon v-if="sortSubmitting" name="refresh" size="sm" class="animate-spin" />
          {{ sortSubmitting ? t('common.saving') : t('common.save') }}
        </UButton>
      </div>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { ref } from 'vue'
import UButton from '@nuxt/ui/components/Button.vue'
import { useI18n } from 'vue-i18n'
import { VueDraggable } from 'vue-draggable-plus'
import { adminAPI } from '@/api/admin'
import { useAppStore } from '@/stores/app'
import type { AdminGroup } from '@/types'
import Icon from '@/components/icons/Icon.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import GroupPlatformBadge from './GroupPlatformBadge.vue'

const emit = defineEmits<{ saved: [] }>()
const appStore = useAppStore()
const { t } = useI18n()
const showSortModal = ref(false)
const sortSubmitting = ref(false)
const sortableGroups = ref<AdminGroup[]>([])

const openSortModal = async () => {
  try {
    // 获取所有分组（不分页）
    const allGroups = await adminAPI.groups.getAll()
    // 按 sort_order 排序
    sortableGroups.value = [...allGroups].sort(
      (a, b) => a.sort_order - b.sort_order,
    )
    showSortModal.value = true
  } catch (error) {
    appStore.showError(t('admin.groups.failedToLoad'))
    console.error('Error loading groups for sorting:', error)
  }
}

// 关闭排序弹窗
const closeSortModal = () => {
  showSortModal.value = false
  sortableGroups.value = []
}

// 保存排序
const saveSortOrder = async () => {
  if (sortSubmitting.value) return
  sortSubmitting.value = true
  try {
    const updates = sortableGroups.value.map((g, index) => ({
      id: g.id,
      sort_order: index * 10,
    }))
    await adminAPI.groups.updateSortOrder(updates)
    appStore.showSuccess(t('admin.groups.sortOrderUpdated'))
    closeSortModal()
    emit('saved')
  } catch (error) {
    const detail = (error as { response?: { data?: { detail?: string } } })?.response?.data?.detail
    appStore.showError(
      detail || t('admin.groups.failedToUpdateSortOrder'),
    )
    console.error('Error updating sort order:', error)
  } finally {
    sortSubmitting.value = false
  }
}

defineExpose({ open: openSortModal })
</script>
