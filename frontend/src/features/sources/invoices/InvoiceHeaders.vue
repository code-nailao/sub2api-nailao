<script setup lang="ts">
import { computed, ref, shallowRef, watch } from 'vue'
import { useRouter } from 'vue-router'
import { invoicesAPI, type Header } from '@/api/invoices'
import BaseDialog from '@/components/common/BaseDialog.vue'
import InvoiceListState from './InvoiceListState.vue'
import Icon from '@/components/icons/Icon.vue'
import { useAppStore } from '@/stores/app'
import { useSupportAccess } from '../console/useSupportAccess'
import HeaderForm from './HeaderForm.vue'
import { useInvoiceI18n } from './messages'

const props = defineProps<{ create: boolean, editId?: number }>()
const { t: copyText } = useInvoiceI18n()
const router = useRouter()
const app = useAppStore()
const { mode, handleAccessError } = useSupportAccess()
const headers = shallowRef<Header[]>()
const editor = shallowRef<Header | 'new'>()
const saving = ref(false)
const linked = computed(() => props.create || props.editId !== undefined)
const missing = computed(() => props.editId !== undefined && headers.value && !headers.value.some(h => h.id === props.editId))
const removing = shallowRef<Header>()
const busy = ref(false)
const failed = ref(false)

async function load() {
  busy.value = true
  failed.value = false
  try {
    headers.value = await invoicesAPI.headers()
  } catch (error) {
    if (!handleAccessError(error)) failed.value = true
  } finally {
    busy.value = false
  }
}

async function change(header: Header, action: 'prefer' | 'remove') {
  if (mode.value !== 'enabled' || busy.value) return
  busy.value = true
  try {
    if (action === 'prefer') await invoicesAPI.saveHeader({ ...header, is_default: true })
    else await invoicesAPI.deleteHeader(header.id)
    removing.value = undefined
    app.showSuccess(copyText(action === 'prefer' ? 'saved' : 'removed'))
    await load()
  } catch (error) {
    if (!handleAccessError(error)) app.showError(copyText('saveError'))
  } finally {
    busy.value = false
  }
}

// Preserve deep links without navigating away from a mounted list for ordinary edits.
watch([() => props.create, () => props.editId, headers], ([create, id, list]) => {
  if (linked.value && list) editor.value = create ? 'new' : list.find(h => h.id === id)
  else if (!linked.value) editor.value = undefined
}, { immediate: true })

async function closeEditor() {
  if (saving.value) return
  editor.value = undefined
  if (linked.value) await router.replace('/invoices/headers')
}

async function saved() {
  saving.value = false
  await closeEditor()
  await load()
}

void load()
</script>

<template>
  <div class="iv-tools justify-between">
    <p class="text-sm text-muted">{{ copyText('reuse') }}</p>
    <button class="btn btn-primary shrink-0" :disabled="busy || !headers" @click="editor = 'new'">
      <Icon name="plus" size="sm" aria-hidden="true" />{{ copyText('create') }}
    </button>
  </div>
  <div class="iv-panel iv-list" :aria-busy="busy">
    <InvoiceListState v-if="failed || !headers?.length || missing" :pending="!headers" :failed="failed"
      :title="copyText(missing ? 'missing' : 'noHeaders')" @retry="load" />
    <template v-else-if="headers">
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
          <button class="btn btn-secondary btn-sm" :disabled="busy" @click="editor = h">{{ copyText('edit') }}</button>
          <button class="text-error" :disabled="busy" @click="removing = h">{{ copyText('remove') }}</button>
        </div>
      </div>
    </template>
  </div>
  <BaseDialog :show="!!editor" :title="copyText(editor === 'new' ? 'create' : 'editHeader')"
    body-class="invoice-dialog" @close="closeEditor">
    <HeaderForm v-if="editor" :key="editor === 'new' ? 'new' : editor.id"
      :initial="editor === 'new' ? undefined : editor" :first="!headers?.length"
      @busy="saving = $event" @cancel="closeEditor" @saved="saved" />
  </BaseDialog>
  <BaseDialog :show="!!removing" :title="copyText('removeHeader')" body-class="invoice-dialog" width="narrow"
    :show-close-button="!busy" @close="!busy && (removing = undefined)">
    <p class="text-sm [overflow-wrap:anywhere]">{{ copyText('confirmRemove', { name: removing?.name }) }}</p>
    <template #footer>
      <button class="btn btn-secondary" :disabled="busy" @click="removing = undefined">{{ copyText('cancel') }}</button>
      <button class="btn btn-danger" :disabled="busy" @click="removing && change(removing, 'remove')">{{ copyText('remove') }}</button>
    </template>
  </BaseDialog>
</template>
