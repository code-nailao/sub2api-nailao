<template>
  <AppLayout>
    <TablePageLayout>
      <template #filters>
        <div
          class="flex flex-col justify-between gap-4 lg:flex-row lg:items-start"
        >
          <!-- Left: fuzzy search + filters (can wrap to multiple lines) -->
          <div class="flex flex-1 flex-wrap items-center gap-3">
            <div class="relative w-full sm:w-64">
              <Icon
                name="search"
                size="md"
                class="absolute left-3 top-1/2 -translate-y-1/2 text-gray-400 dark:text-gray-500"
              />
              <input
                v-model="searchQuery"
                type="text"
                :placeholder="t('admin.groups.searchGroups')"
                class="input pl-10"
                @input="handleSearch"
              />
            </div>
            <Select
              v-model="filters.platform"
              :options="platformFilterOptions"
              :placeholder="t('admin.groups.allPlatforms')"
              class="w-44"
              @change="loadGroups"
            />
            <Select
              v-model="filters.status"
              :options="statusOptions"
              :placeholder="t('admin.groups.allStatus')"
              class="w-40"
              @change="loadGroups"
            />
            <Select
              v-if="!authStore.isSimpleMode"
              v-model="filters.is_exclusive"
              :options="exclusiveOptions"
              :placeholder="t('admin.groups.allGroups')"
              class="w-44"
              @change="loadGroups"
            />
          </div>

          <!-- Right: actions -->
          <div
            class="flex w-full flex-shrink-0 flex-wrap items-center justify-end gap-3 lg:w-auto"
          >
            <button
              @click="loadGroups"
              :disabled="loading"
              class="btn btn-secondary"
              :title="t('common.refresh')"
            >
              <Icon
                name="refresh"
                size="md"
                :class="loading ? 'animate-spin' : ''"
              />
            </button>
            <div class="relative" ref="columnDropdownRef">
              <button
                @click="showColumnDropdown = !showColumnDropdown"
                :aria-expanded="showColumnDropdown"
                class="btn btn-secondary"
                :title="t('admin.groups.columnSettings')"
              >
                <Icon name="grid" size="md" class="mr-2" />
                <span class="hidden md:inline">{{
                  t("admin.groups.columnSettings")
                }}</span>
              </button>
              <div
                v-if="showColumnDropdown"
                :style="columnMenuStyle"
                class="absolute z-50 overflow-y-auto overscroll-contain rounded-lg border border-gray-200 bg-white py-1 shadow-lg dark:border-dark-600 dark:bg-dark-800"
              >
                <button
                  v-for="col in toggleableColumns"
                  :key="col.key"
                  @click="toggleColumn(col.key)"
                  class="flex w-full items-center justify-between px-4 py-2 text-left text-sm text-gray-700 hover:bg-gray-100 dark:text-gray-300 dark:hover:bg-dark-700"
                >
                  <span>{{ col.label }}</span>
                  <Icon
                    v-if="isColumnVisible(col.key)"
                    name="check"
                    size="sm"
                    class="text-primary-600 dark:text-primary-300"
                    :stroke-width="2"
                  />
                </button>
              </div>
            </div>
            <button
              v-if="authStore.isAdmin && !authStore.isSimpleMode"
              class="btn btn-secondary"
              data-testid="admin-model-hub"
              @click="showModelHub = true"
            >
              <Icon name="cube" size="md" class="mr-2" />
              {{ t('admin.groups.modelHub.title') }}
            </button>
            <button
              v-if="!authStore.isSimpleMode"
              @click="sortDialog?.open()"
              class="btn btn-secondary"
              :title="t('admin.groups.sortOrder')"
            >
              <Icon name="arrowsUpDown" size="md" class="mr-2" />
              {{ t("admin.groups.sortOrder") }}
            </button>
            <button
              @click="editor?.open()"
              class="btn btn-primary"
              data-tour="groups-create-btn"
            >
              <Icon name="plus" size="md" class="mr-2" />
              {{ t("admin.groups.createGroup") }}
            </button>
          </div>
        </div>
      </template>

      <template #table>
        <GroupListTable
          :columns="columns"
          :groups="groups"
          :loading="loading"
          :usage-loading="usageLoading"
          :usage-map="usageMap"
          :capacity-map="capacityMap"
          :duplicating-group-ids="duplicatingGroupIds"
          @sort="handleSort"
          @create="editor?.open()"
          @edit="editor?.open($event)"
          @duplicate="handleDuplicate"
          @delete="deletingGroup = $event"
          @composite-routes="compositeRoutesGroup = $event"
          @rate-multipliers="handleRateMultipliers"
          @rpm-overrides="handleRPMOverrides"
        />
      </template>

      <template #pagination>
        <Pagination
          v-if="pagination.total > 0"
          :page="pagination.page"
          :total="pagination.total"
          :page-size="pagination.page_size"
          @update:page="handlePageChange"
          @update:pageSize="handlePageSizeChange"
        />
      </template>
    </TablePageLayout>

    <GroupFormDialog ref="editor" :groups="groups" @saved="loadGroups" />
    <ModelHubDialog
      v-if="showModelHub && authStore.isAdmin && !authStore.isSimpleMode"
      @close="showModelHub = false"
      @saved="loadGroups"
    />
    <GroupSortDialog ref="sortDialog" @saved="loadGroups" />
    <GroupCompositeRoutesDialog
      :group="compositeRoutesGroup"
      :platform-options="compositeRoutePlatformOptions"
      @close="compositeRoutesGroup = null"
    />

    <ConfirmDialog
      :show="!!deletingGroup"
      :title="t('admin.groups.deleteGroup')"
      :message="deleteConfirmMessage"
      :confirm-text="t('common.delete')"
      :cancel-text="t('common.cancel')"
      :danger="true"
      @confirm="confirmDelete"
      @cancel="deletingGroup = null"
    />

    <!-- Group Rate Multipliers Modal -->
    <GroupRateMultipliersModal
      :show="showRateMultipliersModal"
      :group="rateMultipliersGroup"
      @close="showRateMultipliersModal = false"
      @success="loadGroups"
    />

    <!-- Group RPM Overrides Modal -->
    <GroupRPMOverridesModal
      :show="showRPMOverridesModal"
      :group="rpmOverridesGroup"
      @close="showRPMOverridesModal = false"
      @success="loadGroups"
    />
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, defineAsyncComponent, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminAPI } from '@/api/admin'
import type { AdminGroup } from '@/types'
import { useAppStore } from '@/stores/app'
import { useAuthStore } from '@/stores/auth'
import { CONCRETE_PLATFORM_OPTIONS, GROUP_PLATFORM_OPTIONS } from '@/constants/platforms'
import AppLayout from '@/components/layout/AppLayout.vue'
import TablePageLayout from '@/components/layout/TablePageLayout.vue'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import Pagination from '@/components/common/Pagination.vue'
import Select from '@/components/common/Select.vue'
import Icon from '@/components/icons/Icon.vue'
import GroupRateMultipliersModal from '@/components/admin/group/GroupRateMultipliersModal.vue'
import GroupRPMOverridesModal from '@/components/admin/group/GroupRPMOverridesModal.vue'
import { useToolbarMenu } from '@/features/sources/console/useToolbarMenu'
import GroupListTable from '@/features/sources/groups/GroupListTable.vue'
import GroupFormDialog from '@/features/sources/groups/GroupFormDialog.vue'
import GroupSortDialog from '@/features/sources/groups/GroupSortDialog.vue'
import GroupCompositeRoutesDialog from '@/features/sources/groups/GroupCompositeRoutesDialog.vue'
import { useGroupList } from '@/features/sources/groups/useGroupList'

const ModelHubDialog = defineAsyncComponent(() => import('@/features/sources/groups/model-hub/ModelHubDialog.vue'))
const showModelHub = ref(false)
const { t } = useI18n()
const authStore = useAuthStore()
const appStore = useAppStore()
const {
  groups, loading, usageMap, usageLoading, capacityMap, duplicatingGroupIds,
  columns, toggleableColumns, isColumnVisible, toggleColumn,
  searchQuery, filters, pagination, loadGroups, handleSearch, handlePageChange,
  handlePageSizeChange, handleSort, handleDuplicate
} = useGroupList()
const { open: showColumnDropdown, root: columnDropdownRef, style: columnMenuStyle } = useToolbarMenu(192)
const editor = ref<InstanceType<typeof GroupFormDialog> | null>(null)
const sortDialog = ref<InstanceType<typeof GroupSortDialog> | null>(null)
const deletingGroup = ref<AdminGroup | null>(null)
const compositeRoutesGroup = ref<AdminGroup | null>(null)
const showRateMultipliersModal = ref(false)
const rateMultipliersGroup = ref<AdminGroup | null>(null)
const showRPMOverridesModal = ref(false)
const rpmOverridesGroup = ref<AdminGroup | null>(null)

const statusOptions = computed(() => [
  { value: '', label: t('admin.groups.allStatus') },
  { value: 'active', label: t('admin.accounts.status.active') },
  { value: 'inactive', label: t('admin.accounts.status.inactive') },
])

const exclusiveOptions = computed(() => [
  { value: '', label: t('admin.groups.allGroups') },
  { value: 'true', label: t('admin.groups.exclusive') },
  { value: 'false', label: t('admin.groups.nonExclusive') },
])

const platformFilterOptions = computed(() => [
  { value: '', label: t('admin.groups.allPlatforms') },
  ...GROUP_PLATFORM_OPTIONS,
])

const compositeRoutePlatformOptions = computed(() => [
  ...CONCRETE_PLATFORM_OPTIONS,
])

const handleRateMultipliers = (group: AdminGroup) => {
  rateMultipliersGroup.value = group
  showRateMultipliersModal.value = true
}

const handleRPMOverrides = (group: AdminGroup) => {
  rpmOverridesGroup.value = group
  showRPMOverridesModal.value = true
}

// 根据分组类型返回不同的删除确认消息
const deleteConfirmMessage = computed(() => {
  if (!deletingGroup.value) {
    return ''
  }
  if (deletingGroup.value.subscription_type === 'subscription') {
    return t('admin.groups.deleteConfirmSubscription', {
      name: deletingGroup.value.name,
    })
  }
  return t('admin.groups.deleteConfirm', { name: deletingGroup.value.name })
})

const confirmDelete = async () => {
  if (!deletingGroup.value) return

  try {
    await adminAPI.groups.delete(deletingGroup.value.id)
    appStore.showSuccess(t('admin.groups.groupDeleted'))
    deletingGroup.value = null
    loadGroups()
  } catch (error) {
    const detail = (error as { response?: { data?: { detail?: string } } })?.response?.data?.detail
    appStore.showError(
      detail || t('admin.groups.failedToDelete'),
    )
    console.error('Error deleting group:', error)
  }
}
</script>
