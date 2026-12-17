<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { RouterLink } from 'vue-router'
import { createTicket, type Ticket, type TicketCategory, type TicketCreate, type TicketQuota } from '@/api/tickets'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Select from '@/components/common/Select.vue'
import Icon from '@/components/icons/Icon.vue'
import { useAppStore } from '@/stores/app'
import { isChannelMonitorRouteEnabled } from '@/utils/featureFlags'
import OfficialStatus from '@/features/sources/official-status/OfficialStatus.vue'
import TicketImages from './TicketImages.vue'
import { characters, fieldLimits, ticketFields, useTicketUpload, type TicketField } from './ticketForm'
import { useTicketText } from './ticketText'
import { useSupportAccess } from '../console/useSupportAccess'

const props = defineProps<{ show: boolean; quota?: TicketQuota; atLimit: boolean; refreshing: boolean }>()
const emit = defineEmits<{ close: []; created: [ticket: Ticket]; refresh: []; limit: [] }>()
const app = useAppStore()
const { mode, handleAccessError } = useSupportAccess()
const { text, categoryOptions, quotaLabel, uploadError } = useTicketText()
const monitorEnabled = computed(isChannelMonitorRouteEnabled)
const category = ref<TicketCategory | ''>('')
const title = ref('')
const body = ref('')
const contact = ref('')
const apiDraft = ref<Partial<Record<TicketField, string>>>({})
const billingDraft = ref<Partial<Record<TicketField, string>>>({})
const draft = computed(() => category.value === 'api' ? apiDraft.value : billingDraft.value)
const fields = computed(() => ticketFields(category.value))
const extraFields = computed(() => fields.value.filter(key => key !== 'contact' && key !== 'occurred_at'))
const bodyHint = computed(() => category.value === 'api' ? text.value.apiHint :
  category.value === 'billing' ? text.value.billingHint : text.value.bodyHint)
const input = computed<TicketCreate | undefined>(() => {
  if (!category.value) return
  const data: TicketCreate = { category: category.value, title: title.value.trim(), body: body.value.trim() }
  for (const key of fields.value) {
    const value = (key === 'contact' ? contact.value : draft.value[key])?.trim()
    if (value) data[key] = value
  }
  return data
})
const images = ref<InstanceType<typeof TicketImages>>()
const { files, progress, retry, submit: upload, reset } = useTicketUpload(() => input.value)
const busy = ref(false)
const valid = computed(() => {
  const data = input.value
  if (props.atLimit || !data) return false
  const subject = characters(data.title)
  const description = characters(data.body)
  return subject >= 3 && subject <= 60 && description >= 8 && description <= 10000 &&
    fields.value.every(key => characters(data[key] ?? '') <= fieldLimits[key])
})
let request: AbortController | undefined
onBeforeUnmount(() => request?.abort())

watch(() => props.show, () => {
  request?.abort()
  reset()
  busy.value = false
  category.value = ''
  title.value = ''
  body.value = ''
  contact.value = ''
  apiDraft.value = {}
  billingDraft.value = {}
})

async function submit() {
  const data = input.value
  if (mode.value !== 'enabled' || !props.show || busy.value || !data || !valid.value) return
  request = new AbortController()
  const { signal } = request
  busy.value = true
  try {
    const ticket = await upload(signal, options => createTicket(data, options))
    if (signal.aborted || !props.show) return
    app.showSuccess(text.value.createdOk)
    emit('created', ticket)
  } catch (error) {
    if (signal.aborted || !props.show || handleAccessError(error)) return
    busy.value = false
    const failure = error as { status?: number; reason?: string } | null
    if (failure?.status === 409 && failure.reason === 'TICKET_DAILY_LIMIT') {
      app.showWarning(text.value.limitReached)
      emit('limit')
    } else if (!retry.value) app.showError(text.value.savingFailed)
  }
}
</script>

<template>
  <BaseDialog
    :show="show" :title="text.create" body-class="ticket-new-scroll" :close-on-escape="!busy" :show-close-button="!busy"
    @close="emit('close')"
  >
    <form
      id="ticket-new" autocomplete="off" :aria-busy="busy" @submit.prevent="submit"
      @paste="images?.paste($event)" @dragover.prevent @drop="images?.drop($event)"
    >
      <div class="ticket-new-info">
        <span aria-live="polite" class="tabular-nums">
          {{ quota ? quotaLabel(quota) : refreshing ? text.loading : text.quotaUnavailable }}
          <span v-if="quota?.limit"> · {{ text.quotaReset }}</span>
        </span>
        <button
          class="btn btn-ghost btn-icon shrink-0 p-1.5" type="button" :disabled="busy || refreshing"
          :aria-label="text.refreshQuota" :title="text.refreshQuota" @click="emit('refresh')"
        >
          <Icon name="refresh" size="sm" />
        </button>
        <p v-if="atLimit" class="basis-full text-default" role="status">{{ text.limitReached }}</p>
      </div>
      <div v-if="monitorEnabled && (!category || category === 'api')" class="ticket-service-help">
        <span>{{ text.statusHint }}</span>
        <div class="flex flex-wrap items-center gap-x-3 gap-y-1">
          <RouterLink to="/monitor" target="_blank" rel="noopener noreferrer" class="ticket-service-link">
            {{ text.serviceStatus }}<Icon name="externalLink" size="xs" aria-hidden="true" />
          </RouterLink>
          <OfficialStatus inline />
        </div>
      </div>
      <label class="ticket-field">
        <span>
          {{ text.title }}
          <small class="ml-auto tabular-nums">{{ characters(title) }} / 60</small>
        </span>
        <input
          v-model="title" name="title" class="input" :disabled="busy" :placeholder="text.titleHint"
          minlength="3" maxlength="60" required
        />
      </label>
      <div class="ticket-field">
        <label for="ticket-category">{{ text.problemCategory }}</label>
        <Select
          id="ticket-category" v-model="category" class="min-w-0" :aria-label="text.problemCategory"
          :options="categoryOptions" :placeholder="text.choose" :searchable="false" :disabled="busy"
        />
      </div>
      <label class="ticket-field">
        <span>
          {{ text.description }}
          <small class="ml-auto tabular-nums">{{ characters(body) }} / 10000</small>
        </span>
        <textarea
          id="ticket-body" v-model="body" name="body" class="input resize-y leading-6"
          :disabled="busy" :placeholder="bodyHint" rows="4" minlength="8" maxlength="10000"
          aria-describedby="ticket-privacy" required
        />
      </label>
      <TicketImages ref="images" v-model="files" :busy="busy" :progress="progress" />
      <p id="ticket-privacy" class="flex items-start gap-1.5 text-xs leading-5 text-muted">
        <Icon name="shield" size="sm" class="mt-0.5 shrink-0" aria-hidden="true" />{{ text.privacy }}
      </p>
      <div class="ticket-supplement">
        <div class="ticket-field-row">
          <label class="ticket-field">
            <span>{{ text.fields.contact }}<small>{{ text.optional }}</small></span>
            <input
              v-model="contact" class="input" name="contact" :maxlength="fieldLimits.contact"
              :disabled="busy" :placeholder="text.contactHint"
            />
          </label>
          <label v-if="fields.includes('occurred_at')" :key="category" class="ticket-field">
            <span>{{ text.fields.occurred_at }}<small>{{ text.beijing }} · {{ text.optional }}</small></span>
            <input
              v-model="draft.occurred_at" class="input" type="datetime-local"
              name="occurred_at" :disabled="busy" max="9999-12-31T23:59"
            />
          </label>
        </div>
        <Transition name="ticket-fields">
          <div v-if="extraFields.length" class="ticket-field-group">
            <div class="min-h-0">
              <div class="ticket-field-row" :class="{ 'ticket-api-row': category === 'api' }">
                <label v-for="key in extraFields" :key="key" class="ticket-field">
                  <span>{{ text.fields[key] }}<small>{{ text.optional }}</small></span>
                  <input
                    v-model="draft[key]" class="input" :name="key" :maxlength="fieldLimits[key]"
                    :disabled="busy" :placeholder="key === 'order_no' ? text.orderHint : undefined" spellcheck="false"
                  />
                </label>
              </div>
            </div>
          </div>
        </Transition>
      </div>
    </form>
    <template #footer>
      <div class="ticket-new-actions">
        <p v-if="retry && !busy && !atLimit" role="alert" class="ticket-upload-error">{{ uploadError(retry.error) }}</p>
        <button type="button" class="btn btn-secondary" :disabled="busy" @click="emit('close')">{{ text.cancel }}</button>
        <button type="submit" form="ticket-new" class="btn btn-primary" :disabled="busy || !valid">
          {{ busy ? text.sending : retry ? text.retrySubmit : text.submit }}
        </button>
      </div>
    </template>
  </BaseDialog>
</template>
