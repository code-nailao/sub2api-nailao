<script setup lang="ts">
import { reactive, ref } from 'vue'
import { invoicesAPI, type Header } from '@/api/invoices'
import Input from '@/components/common/Input.vue'
import { useAppStore } from '@/stores/app'
import { useSupportAccess } from '../console/useSupportAccess'
import { useInvoiceI18n } from './messages'
import { validEmail } from './useInvoicePage'

const props = defineProps<{ initial?: Header, first: boolean }>()
const emit = defineEmits<{ saved: [header: Header], cancel: [], busy: [value: boolean] }>()
const { t: copyText } = useInvoiceI18n()
const app = useAppStore()
const { mode, handleAccessError } = useSupportAccess()
const saving = ref(false)
const form = reactive<Header>(props.initial ? { ...props.initial } : {
  id: 0, kind: 'company', name: '', tax: '', email: '', address: '', phone: '', bank: '', account: '',
  is_default: props.first
})
const fields = ['address', 'phone', 'bank', 'account'] as const

async function save() {
  if (mode.value !== 'enabled' || saving.value) return
  const company = form.kind === 'company'
  const header = {
    ...form, name: form.name.trim(), tax: company ? form.tax.trim().toUpperCase() : '', email: form.email.trim()
  }
  for (const key of fields) header[key] = company ? form[key].trim() : ''
  header.address = header.address.replace(/[\r\n]+/g, ' ')
  if (!/^.{2,80}$/u.test(header.name) || !/[\p{L}\p{N}]/u.test(header.name)) {
    app.showError(copyText('invalidName'))
    return
  }
  if (company && !/^(?:\d{15}|[A-Z0-9]{18}|[A-Z0-9]{20})$/.test(header.tax)) {
    app.showError(copyText('invalidTax'))
    return
  }
  if (header.email && !validEmail(header.email)) {
    app.showError(copyText('invalidEmail'))
    return
  }
  const limits = { address: 120, phone: 32, bank: 80, account: 40 }
  for (const key of fields) {
    if ([...header[key]].length > limits[key]) {
      app.showError(copyText(key) + ' · ' + copyText('tooLong', { count: limits[key] }))
      return
    }
  }
  saving.value = true
  emit('busy', true)
  try {
    const result = await invoicesAPI.saveHeader(header)
    app.showSuccess(copyText('saved'))
    emit('saved', result)
  } catch (error) {
    if (!handleAccessError(error)) app.showError(copyText('saveError'))
  } finally {
    saving.value = false
    emit('busy', false)
  }
}
</script>

<template>
  <form class="iv-header-form" autocomplete="off" @submit.prevent="save">
    <fieldset class="min-w-0 space-y-3" :disabled="saving">
      <div>
        <div class="input-label mb-2">{{ copyText('kind') }}</div>
        <div class="flex gap-3">
          <label v-for="kind in ['company', 'person']" :key="kind" class="iv-choice flex-1">
            <input v-model="form.kind" type="radio" name="kind" :value="kind" />{{ copyText(kind) }}
          </label>
        </div>
      </div>
      <Input id="invoice-name" v-model="form.name" :label="copyText(form.kind === 'company' ? 'companyName' : 'personName')" required />
      <Input v-if="form.kind === 'company'" id="invoice-tax" v-model="form.tax" :label="copyText('tax')" required />
      <div v-if="form.kind === 'company'">
        <label class="input-label mb-1.5 block" for="invoice-address">{{ copyText('address') }}</label>
        <textarea id="invoice-address" v-model="form.address" rows="1" class="input block" autocomplete="street-address"></textarea>
      </div>
      <div class="grid gap-3" :class="{ 'sm:grid-cols-2': form.kind === 'company' }">
        <div class="min-w-0">
          <label class="input-label mb-1.5 block" for="invoice-email">
            {{ copyText('contact') }}
            <span class="text-xs font-normal text-muted">{{ copyText('contactHint') }}</span>
          </label>
          <Input id="invoice-email" v-model="form.email" type="email" />
        </div>
        <template v-if="form.kind === 'company'">
          <Input id="invoice-phone" v-model="form.phone" type="tel" :label="copyText('phone')" />
          <Input id="invoice-bank" v-model="form.bank" :label="copyText('bank')" />
          <Input id="invoice-account" v-model="form.account" :label="copyText('account')" />
        </template>
      </div>
      <label class="flex items-center gap-2 text-sm">
        <input v-model="form.is_default" type="checkbox" :disabled="first || initial?.is_default" />{{ copyText('defaultHeader') }}
      </label>
      <div class="flex justify-end gap-2 border-t border-default pt-4">
        <button type="button" class="btn btn-secondary" @click="emit('cancel')">{{ copyText('cancel') }}</button>
        <button class="btn btn-primary" type="submit">{{ copyText('save') }}</button>
      </div>
    </fieldset>
  </form>
</template>
