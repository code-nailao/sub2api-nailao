<script setup lang="ts">
import { computed, ref, useId, watch } from 'vue'
import Icon from '@/components/icons/Icon.vue'
import { cancelDisclosure, collapseHeight, disposeDisclosure, expandHeight } from '@/features/sources/key-settings/disclosureMotion'
import BaseDialog from '@/components/common/BaseDialog.vue'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import TextArea from '@/components/common/TextArea.vue'
import type { ProbeQuestion } from './api'
import { previewQuestions } from './probeBank'
import { useProbeText } from './probeMessages'

const props = defineProps<{ existing: ProbeQuestion[] }>()
const emit = defineEmits<{ append: [rows: ProbeQuestion[]]; cancel: [] }>()
const { tr, issueText } = useProbeText()
const source = ref('')
const discard = ref(false)
const uid = useId()
const expanded = ref<string>()
const vDisposeDisclosure = { beforeUnmount: disposeDisclosure }
watch(source, () => { expanded.value = undefined })
const example = '[{"code":"Q1","title":"Sum","prompt":"2 + 3 = ?","answer":"5"}]'
const preview = computed(() => previewQuestions(source.value, props.existing))
const error = computed(() => {
  const result = preview.value
  if (!source.value.trim() || !('error' in result)) return ''
  if (result.error === 'jsonShape') return tr(result.error, { row: result.row })
  if (result.error === 'jsonField') {
    return tr(result.error, { row: result.row, field: tr(result.field), reason: issueText(result.field, result.issue) })
  }
  return tr(result.error)
})
function close() {
  if (source.value.trim()) discard.value = true
  else emit('cancel')
}
</script>

<template>
  <BaseDialog show :title="tr('importTitle')" @close="close">
    <div class="space-y-3 text-sm">
      <p class="text-muted">{{ tr('importHint') }}</p>
      <code class="block whitespace-pre-wrap rounded-[var(--su-control-radius)] bg-elevated p-2 text-xs [overflow-wrap:anywhere]">{{ example }}</code>
      <TextArea v-model="source" :rows="5" :label="tr('importField')" />
      <p v-if="error" class="text-xs text-error" role="alert">{{ error }}</p>
      <div v-if="'rows' in preview">
        <h4 class="mb-2 font-medium" role="status">{{ tr('preview') }} · {{ preview.rows.length }}</h4>
        <div class="max-h-48 divide-y divide-default overflow-y-auto rounded-[var(--su-control-radius)] border border-default">
          <div v-for="(row, index) in preview.rows" :key="row.code" class="text-[13px] [overflow-wrap:anywhere]">
            <button type="button" class="flex w-full items-center gap-2 px-3 py-2 text-left hover:bg-elevated motion-safe:transition-colors"
              :aria-expanded="expanded === row.code" :aria-controls="uid + '-' + index"
              @click="expanded = expanded === row.code ? undefined : row.code">
              <span class="min-w-0 flex-1"><span class="font-mono text-xs text-muted">{{ row.code }}</span> · {{ row.title }}</span>
              <Icon name="chevronDown" size="sm" aria-hidden="true" class="shrink-0 text-muted motion-safe:transition-transform"
                :class="{ 'rotate-180': expanded === row.code }" />
            </button>
            <Transition :css="false" @enter="expandHeight" @leave="collapseHeight"
              @enter-cancelled="cancelDisclosure" @leave-cancelled="cancelDisclosure">
              <div v-show="expanded === row.code" :id="uid + '-' + index" v-dispose-disclosure :inert="expanded !== row.code || undefined">
                <div class="space-y-1 px-3 pb-2">
                  <p class="whitespace-pre-wrap">{{ row.prompt }}</p>
                  <p class="whitespace-pre-wrap text-muted">{{ tr('answer') }} · {{ row.answer }}</p>
                </div>
              </div>
            </Transition>
          </div>
        </div>
      </div>
    </div>
    <template #footer>
      <div class="flex flex-wrap justify-end gap-2">
        <button type="button" class="btn btn-secondary" @click="close">{{ tr('cancel') }}</button>
        <button type="button" class="btn btn-primary bg-none!" :disabled="!('rows' in preview)"
          @click="'rows' in preview && emit('append', preview.rows)">{{ tr('append') }}</button>
      </div>
    </template>
  </BaseDialog>
  <ConfirmDialog v-if="discard" show danger :title="tr('discardTitle')" :message="tr('discardPaste')"
    :cancel-text="tr('keepEditing')" :confirm-text="tr('discard')" @cancel="discard = false" @confirm="emit('cancel')" />
</template>
