<script setup lang="ts">
import { computed, ref, shallowRef, watch } from 'vue'
import { invoicesAPI, type Header, type Order } from '@/api/invoices'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Input from '@/components/common/Input.vue'
import Skeleton from '@/components/common/Skeleton.vue'
import Icon from '@/components/icons/Icon.vue'
import { useAppStore } from '@/stores/app'
import { useSupportAccess } from '../console/useSupportAccess'
import HeaderForm from './HeaderForm.vue'
import { useInvoiceI18n } from './messages'
import { money, validEmail } from './useInvoicePage'

const props = defineProps<{ orders: Order[], sum: string }>()
const show = defineModel<boolean>('show', { required: true })
const emit = defineEmits<{ submitted: [] }>()
const { t: copyText } = useInvoiceI18n()
const app = useAppStore()
const { mode, handleAccessError } = useSupportAccess()
const headers = shallowRef<Header[]>([])
const headerId = ref<number>()
const active = computed(() => headers.value.find(h => h.id === headerId.value))
const email = ref('')
const note = ref('')
const adding = ref(false)
const loading = ref(false)
const failed = ref(false)
const busy = ref(false)
let sequence = 0

function choose(header: Header) {
  headerId.value = header.id
  email.value = header.email
}

async function load(preferred?: number) {
  const ticket = ++sequence
  loading.value = true
  failed.value = false
  try {
    const list = await invoicesAPI.headers()
    if (ticket !== sequence) return
    headers.value = list
    const target = list.find(h => h.id === preferred) ?? list.find(h => h.is_default) ?? list[0]
    if (target) choose(target)
  } catch (error) {
    if (ticket === sequence && !handleAccessError(error)) failed.value = true
  } finally {
    if (ticket === sequence) loading.value = false
  }
}

watch(show, open => {
  if (!open) {
    sequence++
    return
  }
  adding.value = false
  note.value = ''
  email.value = ''
  headerId.value = undefined
  void load()
})

function saved(header?: Header) {
  adding.value = false
  void load(header?.id)
}

async function submit() {
  if (mode.value !== 'enabled' || busy.value || loading.value || failed.value || !active.value || !props.orders.length) return
  if (!validEmail(email.value)) {
    app.showError(copyText('invalidEmail'))
    return
  }
  busy.value = true
  try {
    await invoicesAPI.apply({
      header_id: active.value.id, order_ids: props.orders.map(o => o.id),
      email: email.value.trim(), note: note.value.trim()
    })
    app.showSuccess(copyText('submitted'))
    emit('submitted')
  } catch (error) {
    if (!handleAccessError(error)) app.showError(copyText('saveError'))
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <BaseDialog :show="show" :title="copyText(adding ? 'create' : 'preview')" body-class="invoice-dialog"
    @close="!busy && (show = false)">
    <HeaderForm v-if="adding" :first="!headers.length" @busy="busy = $event" @cancel="adding = false" @saved="saved" />
    <form v-else id="invoice-preview" class="space-y-4 text-sm" @submit.prevent="submit">
      <section class="rounded-[var(--su-panel-radius)] border border-default bg-muted px-4 py-3">
        <div class="flex items-center justify-between gap-2">
          <span>{{ copyText('amount') }}</span><strong class="text-lg tabular-nums text-highlighted">{{ sum }}</strong>
        </div>
        <p class="mt-1 text-xs leading-5 text-muted">{{ copyText('previewHint') }} {{ copyText('hint') }}</p>
        <details class="mt-2 border-t border-default pt-2">
          <summary class="cursor-pointer text-xs">{{ copyText('summary') }} · {{ orders.length }}</summary>
          <div v-for="order in orders" :key="order.id" class="mt-2 flex justify-between gap-2 text-xs">
            <span class="[overflow-wrap:anywhere]">{{ order.order_no }}</span>
            <span class="shrink-0 tabular-nums">{{ money(order.paid_cents, order.currency) }}</span>
          </div>
        </details>
      </section>
      <fieldset class="min-w-0 space-y-2" :disabled="busy">
        <div class="flex items-center justify-between gap-2">
          <span class="font-medium">{{ copyText('headers') }}</span>
          <button type="button" class="iv-link flex items-center gap-1" :disabled="loading || failed" @click="adding = true">
            <Icon name="plus" size="sm" aria-hidden="true" />{{ copyText('create') }}
          </button>
        </div>
        <Skeleton v-if="loading" height="68px" class="animate-none" />
        <p v-else-if="failed" role="alert">
          {{ copyText('loadError') }} <button type="button" class="iv-link" @click="load()">{{ copyText('retry') }}</button>
        </p>
        <p v-else-if="!headers.length" class="py-3 text-muted">{{ copyText('noHeaders') }}</p>
        <template v-else>
          <label v-for="h in headers" :key="h.id" class="iv-choice">
            <input type="radio" name="header" :checked="headerId === h.id" :value="h.id" @change="choose(h)" />
            <span class="min-w-0 flex-1 [overflow-wrap:anywhere]">
              {{ h.name }}
              <span class="mt-0.5 block text-xs text-muted">{{ [copyText(h.kind), h.tax].filter(Boolean).join(' · ') }}</span>
            </span>
            <span v-if="h.is_default" class="iv-tag">{{ copyText('default') }}</span>
          </label>
        </template>
      </fieldset>
      <Input v-model="email" type="email" :label="copyText('email')" required :disabled="busy" />
      <label class="block">
        <span class="input-label">{{ copyText('note') }}</span>
        <textarea v-model="note" class="input block" rows="2" maxlength="160" :placeholder="copyText('optional')" :disabled="busy"></textarea>
      </label>
    </form>
    <template v-if="!adding" #footer>
      <button class="btn btn-secondary" :disabled="busy" @click="show = false">{{ copyText('cancel') }}</button>
      <button class="btn btn-primary" type="submit" form="invoice-preview"
        :disabled="busy || loading || failed || !active || !orders.length">{{ copyText('submit') }}</button>
    </template>
  </BaseDialog>
</template>
