<script setup lang="ts">
import { computed, reactive, ref } from 'vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import type { StepUpController } from '@/composables/useStepUp'
import { sitesAPI, type SiteFields, type SiteRecord, type SiteSummary } from './api'
import { useSiteText, useSiteWrite } from './console'

const props = defineProps<{ initial?: SiteSummary; stepUp: StepUpController }>()
const emit = defineEmits<{ close: []; saved: [SiteRecord] }>()
const { copy, errorText } = useSiteText()
const { busy, failure, write } = useSiteWrite(props.stepUp)
const form = reactive<SiteFields>({
  name: props.initial?.name ?? '',
  origin: props.initial?.origin ?? '',
  category: props.initial?.category ?? '',
  notes: props.initial?.notes ?? ''
})
const state = ref<SiteRecord['state']>(props.initial?.state === 'archived' ? 'archived' : 'active')
const ready = computed(() => Boolean(form.name.trim() && form.origin.trim()) && !busy.value)
async function save() {
  if (!ready.value) return
  const inFields = { ...form }
  const initial = props.initial
  const revision = initial?.revision
  const nextState = state.value
  const result = await write(() => initial?.id && revision
    ? sitesAPI.update(initial.id, inFields, nextState, revision)
    : sitesAPI.create(inFields))
  if (result) emit('saved', result)
}
</script>

<template>
  <BaseDialog
    :show="true" :title="initial?.id ? copy.editSite : copy.addSite"
    :close-on-escape="!busy" :close-button-disabled="busy" @close="emit('close')"
  >
    <form id="site-registry-form" class="space-y-3" @submit.prevent="save">
      <fieldset :disabled="busy" class="space-y-3">
        <label class="block text-sm font-medium">
          {{ copy.name }} <input v-model="form.name" class="input mt-1" maxlength="100" required />
        </label>
        <label class="block text-sm font-medium">
          {{ copy.origin }}
          <input v-model="form.origin" class="input mt-1" type="url" spellcheck="false" maxlength="2048" required />
        </label>
        <p class="text-xs text-muted">{{ copy.originHint }}</p>
        <label class="block text-sm font-medium">
          {{ copy.category }} <input v-model="form.category" class="input mt-1" maxlength="64" />
        </label>
        <label v-if="initial?.id" class="block text-sm font-medium">
          {{ copy.stateLabel }}
          <select v-model="state" class="input mt-1">
            <option value="active">{{ copy.states.active }}</option>
            <option value="archived">{{ copy.states.archived }}</option>
          </select>
        </label>
        <label class="block text-sm font-medium">
          {{ copy.notes }} <textarea v-model="form.notes" class="input mt-1 resize-y" rows="4" maxlength="2000" />
        </label>
      </fieldset>
      <p v-if="failure" role="alert" class="text-sm text-red-700 dark:text-red-300">{{ errorText(failure, true) }}</p>
    </form>
    <template #footer>
      <button type="button" class="btn btn-secondary" :disabled="busy" @click="emit('close')">{{ copy.cancel }}</button>
      <button type="submit" form="site-registry-form" class="btn btn-primary" :disabled="!ready">{{ busy ? copy.working : copy.save }}</button>
    </template>
  </BaseDialog>
</template>
