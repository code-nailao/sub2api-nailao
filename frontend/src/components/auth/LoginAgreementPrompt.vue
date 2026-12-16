<template>
  <div
    v-if="mode === 'checkbox' && documents.length > 0"
    class="px-0.5 [overflow-wrap:anywhere]"
  >
    <div class="flex items-start gap-2">
      <input
        id="login-agreement-consent"
        type="checkbox"
        :checked="accepted"
        class="mt-0.5 size-4 shrink-0 cursor-pointer accent-primary focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
        @change="handleCheckboxChange"
      />
      <div class="min-w-0 flex-1">
        <p class="text-[13px] leading-5 text-gray-600 dark:text-dark-300">
          <label
            for="login-agreement-consent"
            class="cursor-pointer text-gray-700 dark:text-dark-200"
          >
            {{ t('legal.loginAgreementPrompt.checkboxPrefix') }}
          </label>
          <template v-for="(doc, index) in documents" :key="doc.id || doc.title">
            <RouterLink
              :to="documentRoute(doc)"
              target="_blank"
              rel="noopener noreferrer"
              class="rounded-sm font-medium text-primary underline underline-offset-4 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
            >
              {{ doc.title }}
            </RouterLink>
            <span v-if="index < documents.length - 1">{{ t('legal.loginAgreementPrompt.documentSeparator') }}</span>
          </template>
        </p>
      </div>
    </div>
  </div>

  <div
    v-else-if="!accepted && documents.length > 0"
    class="rounded-[var(--su-panel-radius)] border border-default bg-muted p-3 text-sm"
  >
    <div class="flex flex-wrap items-start gap-3">
      <Icon name="shield" size="sm" aria-hidden="true" class="mt-0.5 shrink-0 text-primary" />
      <div class="min-w-0 flex-1">
        <p class="font-medium text-highlighted">{{ t('legal.loginAgreementPrompt.noticeTitle') }}</p>
        <p class="mt-1 leading-5 text-toned">
          {{ t('legal.loginAgreementPrompt.noticeDescription') }}
        </p>
      </div>
      <button
        ref="viewTerms"
        type="button"
        class="btn btn-secondary min-h-10 w-full sm:w-auto"
        aria-haspopup="dialog"
        :aria-expanded="dialogVisible"
        @click="emit('open')"
      >
        {{ t('legal.loginAgreementPrompt.viewTerms') }}
      </button>
    </div>
  </div>

  <UModal
    :open="dialogVisible"
    :close="false"
    :dismissible="false"
    scrollable
    :content="{ onOpenAutoFocus: focusFirstDocument, onCloseAutoFocus: restoreFocus }"
    :ui="{
      overlay: 'z-[140] bg-black/50 motion-reduce:animate-none',
      content: 'max-w-[600px] [overflow-wrap:anywhere] motion-reduce:animate-none',
      wrapper: 'min-w-0',
      title: 'flex flex-wrap items-center gap-2 text-lg',
      description: 'leading-6 text-toned',
      footer: 'grid grid-cols-2 items-stretch gap-3'
    }"
  >
    <template #title>
      <Icon name="shield" size="md" class="shrink-0 text-primary" aria-hidden="true" />
      {{ t('legal.loginAgreementPrompt.dialogTitle') }}
      <UBadge v-if="updatedAt" color="neutral" variant="soft">{{ updatedAt }}</UBadge>
    </template>
    <template #description>
      {{ t('legal.loginAgreementPrompt.dialogDescription', { date: updatedAt || t('legal.loginAgreementPrompt.recently') }) }}
    </template>
    <template #body>
      <p class="mb-3 text-sm font-semibold text-highlighted">
        {{ t('legal.loginAgreementPrompt.relatedDocuments') }}
      </p>
      <div ref="documentList" class="grid grid-cols-1 gap-3 sm:grid-cols-2">
        <RouterLink
          v-for="(doc, index) in documents"
          :key="doc.id || doc.title"
          :to="documentRoute(doc)"
          target="_blank"
          rel="noopener noreferrer"
          class="flex min-h-14 items-center gap-3 rounded-[var(--su-control-radius)] border border-default bg-muted px-3 py-3 hover:border-primary hover:bg-elevated focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
        >
          <Icon :name="documentIcon(index, doc.title)" size="md" aria-hidden="true" class="shrink-0 text-primary" />
          <span class="min-w-0 flex-1 text-sm font-medium text-highlighted">{{ doc.title }}</span>
          <Icon name="externalLink" size="sm" aria-hidden="true" class="shrink-0 text-muted" />
        </RouterLink>
      </div>
    </template>
    <template #footer>
      <UButton type="button" block color="neutral" variant="outline" class="min-h-11 whitespace-normal" @click="emit('reject')">
        {{ t('legal.loginAgreementPrompt.reject') }}
      </UButton>
      <UButton type="button" block class="min-h-11 whitespace-normal" @click="emit('accept')">
        {{ t('legal.loginAgreementPrompt.accept') }}
      </UButton>
    </template>
  </UModal>
</template>

<script setup lang="ts">
import UBadge from '@nuxt/ui/components/Badge.vue'
import UButton from '@nuxt/ui/components/Button.vue'
import UModal from '@nuxt/ui/components/Modal.vue'
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import type { LoginAgreementDocument } from '@/types'

const { t } = useI18n()

const props = withDefaults(defineProps<{
  accepted: boolean
  documents: LoginAgreementDocument[]
  mode: 'modal' | 'checkbox' | string
  updatedAt?: string
  visible: boolean
}>(), {
  updatedAt: ''
})

const emit = defineEmits<{
  accept: []
  reject: []
  open: []
}>()

const dialogVisible = computed(() => props.visible && documents.value.length > 0)
const documents = computed(() => props.documents.filter((doc) => doc.title.trim()))
const updatedAt = computed(() => props.updatedAt || '')
const accepted = computed(() => props.accepted)
const mode = computed(() => props.mode === 'checkbox' ? 'checkbox' : 'modal')

const viewTerms = ref<HTMLButtonElement | null>(null)
const documentList = ref<HTMLElement | null>(null)
let form: HTMLFormElement | null = null

function focusFirstDocument(event: Event) {
  form = viewTerms.value?.form ?? null
  const link = documentList.value?.querySelector('a')
  if (link) {
    event.preventDefault()
    link.focus()
  }
}

function restoreFocus(event: Event) {
  event.preventDefault()
  // Acceptance removes the trigger and enables the first form field.
  const target = accepted.value ? form?.querySelector<HTMLInputElement>('input:enabled') : viewTerms.value
  target?.focus()
  form = null
}

function documentRoute(doc: LoginAgreementDocument) {
  return {
    name: 'LegalDocument',
    params: {
      documentId: doc.id || doc.title,
    },
  }
}

function handleCheckboxChange(event: Event): void {
  const checked = (event.target as HTMLInputElement).checked
  if (checked) {
    emit('accept')
  } else {
    emit('reject')
  }
}

function documentIcon(index: number, title: string): 'document' | 'shield' | 'globe' | 'cog' {
  const normalizedTitle = title.toLowerCase()
  if (
    normalizedTitle.includes('policy') ||
    normalizedTitle.includes('privacy') ||
    title.includes('政策') ||
    title.includes('隐私')
  ) {
    return 'shield'
  }
  if (
    normalizedTitle.includes('country') ||
    normalizedTitle.includes('region') ||
    title.includes('国家') ||
    title.includes('地区')
  ) {
    return 'globe'
  }
  if (index === 3) {
    return 'cog'
  }
  return 'document'
}
</script>
