<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Input from '@/components/common/Input.vue'
import Select from '@/components/common/Select.vue'
import Toggle from '@/components/common/Toggle.vue'
import { useChannelMonitorFormat } from '@/composables/useChannelMonitorFormat'
import { PROVIDERS } from '@/constants/channelMonitor'
import { DOMESTIC_PROVIDERS } from '../monitor-v2-cards/display'
import { STATUS_FEED, statusGroups, useAdminStatusText, validStatusName, validStatusUrl, type AdminStatusItem } from './AdminStatus'

const props = defineProps<{ item: AdminStatusItem | null | undefined }>()
const emit = defineEmits<{ close: []; apply: [item: AdminStatusItem] }>()
const { t } = useI18n()
const text = useAdminStatusText()
const { providerLabel } = useChannelMonitorFormat()
const form = ref<AdminStatusItem>()
const submitted = ref(false)
// Keep the last draft intact during leave. Each opening starts a fresh edit.
watch(() => props.item, item => {
  if (item === undefined) return
  submitted.value = false
  form.value = item ? { ...item } : {
    id: '', name: '', group: 'global', platform: '', url: '', feed: '', enabled: true,
  }
}, { immediate: true })

const groups = computed(() => statusGroups.map(value => ({ value, label: text.value[value] })))
const platforms = computed(() => {
  const codes = new Set(['', ...PROVIDERS, ...DOMESTIC_PROVIDERS, 'kiro', form.value?.platform || ''])
  return Array.from(codes, value => ({ value, label: value ? providerLabel(value) : text.value.none }))
})
const feeds = computed(() => [
  { value: '', label: text.value.redirect },
  { value: STATUS_FEED, label: text.value.sync },
])

function apply() {
  if (!form.value || props.item === undefined) return
  submitted.value = true
  const name = form.value.name.trim()
  const url = form.value.url.trim()
  if (!validStatusName(name) || !validStatusUrl(url)) return
  emit('apply', { ...form.value, id: form.value.id || crypto.randomUUID(), name, url })
}
</script>

<template>
  <BaseDialog :show="item !== undefined" :title="form?.id ? text.edit : text.add" body-class="[scrollbar-gutter:stable]" @close="emit('close')">
    <form v-if="form" id="official-page" class="grid min-w-0 gap-4" novalidate @submit.prevent="apply">
      <Input
        id="official-name" v-model="form.name" :label="text.name" required autocomplete="off"
        :error="submitted && !validStatusName(form.name.trim()) ? text.invalidName : undefined"
      />
      <Input
        id="official-url" v-model="form.url" type="url" :label="text.url" required autocomplete="off"
        placeholder="https://" :hint="text.urlHint"
        :error="submitted && !validStatusUrl(form.url.trim()) ? text.urlHint : undefined"
      />
      <div>
        <div class="grid grid-cols-2 gap-3">
          <div class="min-w-0">
            <label class="input-label" for="official-group">{{ text.group }}</label>
            <Select id="official-group" v-model="form.group" :options="groups" :aria-label="text.group" />
          </div>
          <div class="min-w-0">
            <label class="input-label" for="official-platform">{{ text.platform }}</label>
            <Select id="official-platform" v-model="form.platform" :options="platforms" :aria-label="text.platform" />
          </div>
        </div>
        <p class="input-hint">{{ text.mappingHint }}</p>
      </div>
      <div>
        <label class="input-label" for="official-feed">{{ text.access }}</label>
        <Select id="official-feed" v-model="form.feed" :options="feeds" :aria-label="text.access" />
        <p class="input-hint">{{ text.feedHint }} <code>{{ STATUS_FEED }}</code></p>
      </div>
      <div class="flex items-center justify-between gap-2">
        <span class="text-sm font-medium text-default">{{ text.enable }}</span>
        <Toggle v-model="form.enabled" :aria-label="text.enable" />
      </div>
    </form>
    <template #footer>
      <div class="flex justify-end gap-3">
        <button type="button" class="btn btn-secondary" @click="emit('close')">{{ t('common.cancel') }}</button>
        <button type="submit" form="official-page" class="btn btn-primary">{{ t('common.apply') }}</button>
      </div>
    </template>
  </BaseDialog>
</template>
