<script setup lang="ts">
import { computed, useId } from 'vue'
import { useI18n } from 'vue-i18n'
import type { AccountPlatform, AccountType } from '@/types'
import type { UpstreamGroupSource } from '@/api/admin/accounts'
import UpstreamGroupSyncButton from '../UpstreamGroupSyncButton.vue'

const props = defineProps<{
  mode: 'create' | 'edit'
  nameOptional?: boolean
  platform: AccountPlatform
  type: AccountType
  source: UpstreamGroupSource | null
  auto: boolean
}>()
const name = defineModel<string>('name', { required: true })
const notes = defineModel<string>('notes', { required: true })
const emit = defineEmits<{ 'update:auto': [enabled: boolean] }>()
const { t } = useI18n()
const id = useId()
const allowAuto = computed(() => props.type === 'apikey')
const showSync = computed(() => allowAuto.value ||
  (props.mode === 'edit' && props.platform === 'antigravity' && props.type === 'upstream')
)
</script>

<template>
  <div>
    <div class="mb-1 flex flex-wrap items-center justify-between gap-2">
      <label :for="`${id}-name`" class="input-label mb-0">
        {{ t(mode === 'create' ? 'admin.accounts.accountName' : 'common.name') }}
      </label>
      <UpstreamGroupSyncButton
        v-if="showSync"
        v-model:name="name"
        v-model:notes="notes"
        :source="source"
        :allow-auto="allowAuto"
        :auto="auto"
        @update:auto="emit('update:auto', $event)"
      />
    </div>
    <input
      :id="`${id}-name`"
      v-model="name"
      type="text"
      :required="!nameOptional"
      class="input"
      :placeholder="mode === 'create' ? t('admin.accounts.enterAccountName') : undefined"
      :data-tour="mode === 'create' ? 'account-form-name' : 'edit-account-form-name'"
    />
    <p v-if="allowAuto && auto" class="input-hint">
      {{ t('admin.accounts.upstreamBilling.autoSyncGroupHint') }}
    </p>
  </div>
  <div>
    <label :for="`${id}-notes`" class="input-label">{{ t('admin.accounts.notes') }}</label>
    <textarea
      :id="`${id}-notes`"
      v-model="notes"
      rows="3"
      class="input"
      :placeholder="t('admin.accounts.notesPlaceholder')"
    ></textarea>
    <p class="input-hint">{{ t('admin.accounts.notesHint') }}</p>
  </div>
</template>
