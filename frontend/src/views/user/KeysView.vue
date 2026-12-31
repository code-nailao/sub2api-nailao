<template>
  <AppLayout>
    <TablePageLayout>
      <template #actions>
        <KeyToolbar
          :loading="loading"
          :options="options"
          @toggle="toggleColumn"
          @refresh="refresh"
          @create="create"
        />
      </template>

      <template #filters>
        <KeyFilters
          v-model:filters="filters"
          :groups="groups"
          :public-settings="publicSettings"
          :selected-count="selectedIds.length"
          :loading="loading"
          @change="changePage(1)"
          @bulk-edit="showBulkEditModal = true"
          @clear="select([])"
        />
      </template>

      <template #table>
        <KeyTable
          :columns="columns"
          :api-keys="apiKeys"
          :groups="groups"
          :user-group-rates="userGroupRates"
          :usage-stats="usageStats"
          :usage-loading="usageLoading"
          :loading="loading"
          :selected-ids="selectedIds"
          :hide-ccs-import="!!publicSettings?.hide_ccs_import_button"
          :busy-ids="busyIds"
          @select="select"
          @sort="changeSort"
          @create="create"
          @use="guideKey = $event"
          @import-ccs="ccsImport?.open($event)"
          @change-group="changeGroup"
          @toggle="toggleStatus"
          @edit="edit"
          @delete="confirmation = { action: 'delete', key: $event }"
          @reset-rate="confirmation = { action: 'resetRate', key: $event }"
        />
      </template>

      <template #pagination>
        <Pagination
          v-if="pagination.total > 0"
          :page="pagination.page"
          :total="pagination.total"
          :page-size="pagination.pageSize"
          @update:page="changePage"
          @update:page-size="changePageSize"
        />
      </template>
    </TablePageLayout>

    <KeyEditorDialog
      :editor="editor"
      :groups="groups"
      :rates="userGroupRates"
      :public-settings="publicSettings"
      :busy="!!editor?.key && busyIds.has(editor.key.id)"
      @saved="saved"
      @close="editor = null"
      @reset-quota="confirmation = { action: 'resetQuota', key: $event }"
      @reset-rate="confirmation = { action: 'resetRate', key: $event }"
    />

    <BulkEditKeysModal
      :show="showBulkEditModal"
      :selected-keys="selectedApiKeys"
      :groups="groups"
      @close="showBulkEditModal = false"
      @updated="bulkUpdated"
    />

    <ConfirmDialog
      :show="!!prompt"
      :title="prompt?.title ?? ''"
      :message="prompt?.message ?? ''"
      :confirm-text="prompt?.confirmText"
      :cancel-text="t('common.cancel')"
      danger
      @confirm="confirm"
      @cancel="confirmation = null"
    />

    <ModelHubGuide
      v-if="guideGroup?.model_hub"
      :group="guideGroup"
      :base-url="publicSettings?.api_base_url || ''"
      @close="guideKey = null"
    />
    <UseKeyModal
      v-else
      :show="!!guideKey"
      :api-key="guideKey?.key || ''"
      :base-url="publicSettings?.api_base_url || ''"
      :platform="guideKey?.group?.platform || null"
      :claude-code-only="guideKey?.group?.claude_code_only || false"
      :allow-messages-dispatch="guideKey?.group?.allow_messages_dispatch || false"
      @close="guideKey = null"
    />
    <CcSwitchImport ref="ccsImport" :public-settings="publicSettings" />
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, ref, useTemplateRef } from 'vue'
import { useI18n } from 'vue-i18n'
import AppLayout from '@/components/layout/AppLayout.vue'
import TablePageLayout from '@/components/layout/TablePageLayout.vue'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import Pagination from '@/components/common/Pagination.vue'
import BulkEditKeysModal from '@/components/keys/BulkEditKeysModal.vue'
import UseKeyModal from '@/components/keys/UseKeyModal.vue'
import CcSwitchImport from '@/features/sources/keys/CcSwitchImport.vue'
import ModelHubGuide from '@/features/sources/keys/guide/ModelHubGuide.vue'
import { keyGroup } from '@/features/sources/keys/keyGroups'
import KeyEditorDialog from '@/features/sources/keys/KeyEditorDialog.vue'
import KeyFilters from '@/features/sources/keys/KeyFilters.vue'
import KeyTable from '@/features/sources/keys/KeyTable.vue'
import KeyToolbar from '@/features/sources/keys/KeyToolbar.vue'
import { useKeyActions } from '@/features/sources/keys/useKeyActions'
import { useKeyColumns } from '@/features/sources/keys/useKeyColumns'
import { useKeyList } from '@/features/sources/keys/useKeyList'
import type { ApiKey } from '@/types'

const { t } = useI18n()
const { columns, options, toggleColumn } = useKeyColumns()
const {
  apiKeys, groups, userGroupRates, publicSettings, loading, usageStats, usageLoading,
  filters, pagination, selectedIds, selectedApiKeys, select, refresh, loadApiKeys,
  changePage, changePageSize, changeSort, bulkUpdated
} = useKeyList()
const {
  editor, busyIds, confirmation, prompt, create, edit, saved, toggleStatus, changeGroup, confirm
} = useKeyActions(apiKeys, groups, loadApiKeys)

const showBulkEditModal = ref(false)
const guideKey = ref<ApiKey | null>(null)
const guideGroup = computed(() => guideKey.value && keyGroup(guideKey.value, groups.value))
const ccsImport = useTemplateRef('ccsImport')
</script>
