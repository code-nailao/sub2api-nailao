<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import GroupBadge from '@/components/common/GroupBadge.vue'
import type { Group } from '@/types'
import { hubEndpoint } from '../../../../../../extensions/sources-ui/model-plaza/hubTypes'
import GuideFiles from './GuideFiles.vue'

const props = defineProps<{ group: Group; baseUrl: string }>()
const emit = defineEmits<{ close: [] }>()
const { t } = useI18n()
const files = computed(() => {
  const root = (props.baseUrl || window.location.origin).replace(/\/+$/, '').replace(/\/v1$/, '')
  return [{
    path: 'GET /v1/models',
    content: `GET ${root}/v1/models\nAuthorization: Bearer YOUR_API_KEY`
  }]
})

const endpoints = computed(() => {
  const results = new Map<string, string[]>()
  for (const model of props.group.model_hub?.models ?? []) {
    const endpoint = hubEndpoint(model.capability)
    if (!endpoint || !model.id || !model.enabled || !model.verified || !model.available) continue
    const models = results.get(endpoint) ?? []
    models.push(model.id)
    results.set(endpoint, models)
  }
  return results
})
</script>

<template>
  <BaseDialog :show="true" :title="t('keys.useKeyModal.title')" width="normal" @close="emit('close')">
    <section class="min-w-0 space-y-4 text-sm text-muted" data-test="key-hub-guide">
      <GroupBadge :name="group.name" :model-hub="group.model_hub" :truncate="false" />
      <p>{{ t('keys.modelHub.hint') }}</p>
      <p>{{ t('keys.modelHub.catalog') }}</p>
      <GuideFiles :files="files" class="[&_pre]:whitespace-pre-wrap [&_pre]:[overflow-wrap:anywhere] [&_pre]:text-xs" />
      <dl v-if="endpoints.size" class="space-y-3 font-mono text-xs [overflow-wrap:anywhere]">
        <div v-for="[endpoint, models] in endpoints" :key="endpoint">
          <dt class="font-semibold text-default">POST {{ endpoint }}</dt>
          <dd class="mt-1 flex flex-wrap gap-1">
            <code v-for="model in models" :key="model" class="rounded bg-elevated px-2 py-1">{{ model }}</code>
          </dd>
        </div>
      </dl>
      <p v-if="endpoints.has('/v1/videos')" class="text-xs leading-5">
        {{ t('keys.modelHub.video') }}
        <code class="inline-block text-default">GET /v1/videos/lookup</code>
      </p>
    </section>
    <template #footer>
      <div class="flex justify-end">
        <button type="button" class="btn btn-secondary" @click="emit('close')">{{ t('common.close') }}</button>
      </div>
    </template>
  </BaseDialog>
</template>
