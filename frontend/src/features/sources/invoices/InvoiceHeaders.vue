<script setup lang="ts">
import { computed, ref, shallowRef } from 'vue'
import { RouterLink, useRouter } from 'vue-router'
import { invoicesAPI, type Header } from '@/api/invoices'
import BaseDialog from '@/components/common/BaseDialog.vue'
import EmptyState from '@/components/common/EmptyState.vue'
import Skeleton from '@/components/common/Skeleton.vue'
import Icon from '@/components/icons/Icon.vue'
import { useAppStore } from '@/stores/app'
import HeaderForm from './HeaderForm.vue'
import { useInvoiceI18n } from './messages'

const props = defineProps<{ create: boolean, editId?: number }>()
const { t: copyText } = useInvoiceI18n()
const router = useRouter()
const app = useAppStore()
const headers = shallowRef<Header[]>()
const current = computed(() => headers.value?.find(h => h.id === props.editId))
const removing = shallowRef<Header>()
const busy = ref(false)
const failed = ref(false)

async function load() {
  busy.value = true
  failed.value = false
  try {
    headers.value = await invoicesAPI.headers()
  } catch {
    failed.value = true
  } finally {
    busy.value = false
  }
}

async function change(header: Header, action: 'prefer' | 'remove') {
  if (busy.value) return
  busy.value = true
  try {
    if (action === 'prefer') await invoicesAPI.saveHeader({ ...header, is_default: true })
    else await invoicesAPI.deleteHeader(header.id)
    removing.value = undefined
    app.showSuccess(copyText(action === 'prefer' ? 'saved' : 'removed'))
    await load()
  } catch {
    app.showError(copyText('saveError'))
  } finally {
    busy.value = false
  }
}

function back() {
  void router.push('/invoices/headers')
}

void load()
</script>

<template>
  <div v-if="create || editId !== undefined" class="mb-4 flex items-center gap-3">
    <button class="btn btn-secondary btn-sm" :aria-label="copyText('back')" @click="back">
      <Icon name="arrowLeft" size="sm" aria-hidden="true" />
    </button>
    <h2 class="font-semibold text-highlighted">{{ copyText(create ? 'create' : 'editHeader') }}</h2>
  </div>
  <div v-else class="mb-4 flex items-center justify-between gap-3">
    <p class="text-sm text-muted">{{ copyText('reuse') }}</p>
    <RouterLink class="btn btn-primary shrink-0" to="/invoices/headers/new">
      <Icon name="plus" size="sm" aria-hidden="true" />{{ copyText('create') }}
    </RouterLink>
  </div>
  <div class="iv-panel" :class="{ 'max-w-xl': create || editId !== undefined }">
    <EmptyState v-if="failed" :title="copyText('loadError')" :action-text="copyText('retry')" :action-icon="false" @action="load" />
    <div v-else-if="!headers" class="space-y-5 p-5" aria-busy="true">
      <Skeleton v-for="n in 4" :key="n" height="44px" class="animate-none" />
    </div>
    <HeaderForm v-else-if="create || current" class="p-4 sm:p-6" :initial="current" :first="!headers.length"
      @cancel="back" @saved="back" />
    <EmptyState v-else-if="editId !== undefined || !headers.length" :title="copyText(editId !== undefined ? 'missing' : 'noHeaders')" />
    <template v-else>
      <div v-for="h in headers" :key="h.id" class="iv-header-row">
        <div class="min-w-0 flex-1">
          <div class="flex items-center gap-2">
            <strong class="truncate font-medium text-highlighted" :title="h.name">{{ h.name }}</strong>
            <span v-if="h.is_default" class="iv-tag">{{ copyText('default') }}</span>
          </div>
          <p class="mt-1 text-xs text-muted [overflow-wrap:anywhere]">{{ [copyText(h.kind), h.tax, h.email].filter(Boolean).join(' · ') }}</p>
        </div>
        <div class="flex shrink-0 items-center gap-4">
          <button v-if="!h.is_default" class="iv-link" :disabled="busy" @click="change(h, 'prefer')">{{ copyText('prefer') }}</button>
          <RouterLink class="btn btn-secondary btn-sm" :to="`/invoices/headers/${h.id}/edit`">{{ copyText('edit') }}</RouterLink>
          <button class="text-error" :disabled="busy" @click="removing = h">{{ copyText('remove') }}</button>
        </div>
      </div>
    </template>
  </div>
  <BaseDialog :show="!!removing" :title="copyText('removeHeader')" body-class="invoice-dialog" width="narrow"
    :show-close-button="!busy" @close="!busy && (removing = undefined)">
    <p class="text-sm [overflow-wrap:anywhere]">{{ copyText('confirmRemove', { name: removing?.name }) }}</p>
    <template #footer>
      <button class="btn btn-secondary" :disabled="busy" @click="removing = undefined">{{ copyText('cancel') }}</button>
      <button class="btn btn-danger" :disabled="busy" @click="removing && change(removing, 'remove')">{{ copyText('remove') }}</button>
    </template>
  </BaseDialog>
</template>
