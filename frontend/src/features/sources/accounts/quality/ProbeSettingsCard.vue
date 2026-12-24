<script setup lang="ts">
import { defineAsyncComponent, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import { QualityVisibilityDialog, useVisibilityDialog } from './useVisibilityDialog'

const { t } = useI18n()
const { visibilityLabel, canEditVisibility, visibilityOpen } = useVisibilityDialog()
const settings = ref(false)
const library = ref(false)
const settingsVisited = ref(false)
const libraryVisited = ref(false)
// Each editor reads its own settings only when opened.
// The gateway tab's generic Save button never writes a probe configuration.
const PolicyDialog = defineAsyncComponent(() => import('./ProbePolicyDialog.vue'))
const ProbeDialog = defineAsyncComponent(() => import('./AccountProbeDialog.vue'))
</script>

<template>
  <section id="model-probes" class="card flex flex-wrap items-center justify-between gap-4 px-6 py-5">
    <div class="min-w-0 flex-1 basis-72">
      <h2 class="text-lg font-semibold text-highlighted">{{ t('admin.settings.probes.title') }}</h2>
      <p class="mt-1 text-sm text-muted">{{ t('admin.settings.probes.hint') }}</p>
    </div>
    <div class="flex flex-wrap gap-2">
      <button v-if="canEditVisibility" type="button" class="btn btn-secondary btn-sm" aria-haspopup="dialog" @click="visibilityOpen = true">
        <Icon name="eyeOff" size="sm" aria-hidden="true" />{{ visibilityLabel }}
      </button>
      <button type="button" class="btn btn-secondary btn-sm" @click="libraryVisited = library = true">
        <Icon name="book" size="sm" aria-hidden="true" />{{ t('admin.settings.probes.banks') }}
      </button>
      <button type="button" class="btn btn-primary btn-sm" @click="settingsVisited = settings = true">
        {{ t('admin.settings.probes.settings') }}
      </button>
    </div>
  </section>
  <QualityVisibilityDialog v-if="canEditVisibility && visibilityOpen !== undefined" :open="visibilityOpen" @close="visibilityOpen = false" />
  <PolicyDialog v-if="settingsVisited" :open="settings" @close="settings = false" />
  <ProbeDialog v-if="libraryVisited" :open="library" :account="null" @close="library = false" />
</template>
