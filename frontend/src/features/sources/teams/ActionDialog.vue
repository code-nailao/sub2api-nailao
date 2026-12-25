<script setup lang="ts">
import { onScopeDispose, ref, watch } from 'vue'
import { onBeforeRouteLeave, onBeforeRouteUpdate } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { isStepUpBlocked, isStepUpCancelled, useStepUp } from '@/composables/useStepUp'
import TotpStepUpDialog from '@/components/auth/TotpStepUpDialog.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { errorKey, useTeamText } from './text'

const props = defineProps<{
  title: string
  submit: () => Promise<unknown>
  confirm?: string
  danger?: boolean
  disabled?: boolean
  hint?: string
  formId?: string
}>()
const emit = defineEmits<{ close: []; done: [] }>()
const t = useTeamText()
const { t: translate } = useI18n()
const verification = useStepUp()
onScopeDispose(verification.onCancel)
const busy = ref(false)
onBeforeRouteLeave(() => !busy.value)
onBeforeRouteUpdate(() => !busy.value)
const error = ref<ReturnType<typeof errorKey>>()
const alert = ref<HTMLElement>()
watch(error, value => {
  if (props.formId && value) alert.value?.scrollIntoView?.({ block: 'nearest' })
}, { flush: 'post' })
watch(() => props.disabled, disabled => {
  if (props.formId && !disabled && !busy.value) error.value = undefined
})

async function run() {
  if (busy.value || props.disabled) return
  busy.value = true
  error.value = undefined
  try {
    verification.blockedReason.value = ''
    await verification.run(props.submit)
    emit('done')
  } catch (e) {
    if (isStepUpCancelled(e)) emit('close')
    else if (!isStepUpBlocked(e)) error.value = errorKey(e)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <BaseDialog :show="!verification.visible.value" :title="title" :width="formId ? 'normal' : 'narrow'" :close-on-click-outside="false" :show-close-button="!busy" @close="!busy && emit('close')">
    <form :id="formId" class="team-form" @input="error = undefined" @submit.prevent="run">
      <p v-if="hint" class="text-muted">{{ hint }}</p>
      <fieldset :disabled="busy" class="grid min-w-0 gap-4"><slot /></fieldset>
      <p v-if="error" ref="alert" role="alert" class="text-error">{{ t[error] }}</p>
      <p v-if="verification.blockedReason.value" role="alert" class="text-error">
        {{ translate(verification.blockedReason.value === 'STEP_UP_TOTP_NOT_ENABLED' ? 'stepUp.notEnabled' : 'stepUp.adminApiKeyForbidden') }}
      </p>
      <div v-if="!formId" class="team-actions justify-end">
        <button type="button" class="btn btn-secondary" :disabled="busy" @click="emit('close')">{{ t.cancel }}</button>
        <button type="submit" class="btn" :class="danger ? 'btn-danger' : 'btn-primary'" :disabled="disabled || busy">{{ busy ? t.loading : confirm || t.confirm }}</button>
      </div>
    </form>
    <template v-if="formId" #footer>
      <button type="button" class="btn btn-secondary" :disabled="busy" @click="emit('close')">{{ t.cancel }}</button>
      <button :form="formId" type="submit" class="btn btn-primary" :aria-busy="busy" :disabled="disabled || busy">{{ busy ? t.loading : confirm || t.confirm }}</button>
    </template>
  </BaseDialog>
  <TotpStepUpDialog :controller="verification" />
</template>
