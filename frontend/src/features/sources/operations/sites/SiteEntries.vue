<script setup lang="ts">
import { computed, ref, shallowRef, watch } from 'vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import type { StepUpController } from '@/composables/useStepUp'
import { sitesAPI, type SiteNotice, type SiteActivity, type SitePage } from './api'
import { boundedSitePage, useSiteRead, useSiteText, useSiteWrite } from './console'
import SitePagination from './SitePagination.vue'

const props = defineProps<{ siteId: number; mode: 'notices' | 'activity'; stepUp: StepUpController }>()
const { copy, errorText, formatTime } = useSiteText()
type Entries = { mode: 'notices'; result: SitePage<SiteNotice> } | { mode: 'activity'; result: SitePage<SiteActivity> }
const { data, pending, error, load } = useSiteRead<Entries>()
const { write, busy, failure } = useSiteWrite(props.stepUp)
const page = ref(1)
const editor = shallowRef<{ current?: SiteNotice; remove?: boolean }>()
const title = ref('')
const body = ref('')
const ready = computed(() => Boolean(editor.value && !busy.value && (editor.value.remove || title.value.trim() && body.value.trim())))

async function read(retain = false) {
  const params = { page: page.value, page_size: 10 }
  const result = await load(async signal => props.mode === 'activity'
    ? { mode: 'activity', result: await sitesAPI.activity(props.siteId, params, signal) }
    : { mode: 'notices', result: await sitesAPI.notices(props.siteId, params, signal) }, retain)
  if (result) page.value = boundedSitePage(page.value, result.result)
}
watch(page, () => { void read() }, { immediate: true })

function edit(current?: SiteNotice, remove = false) {
  failure.value = undefined
  editor.value = { current, remove }
  title.value = current?.title ?? ''
  body.value = current?.body ?? ''
}
function close() {
  if (!busy.value) editor.value = undefined
}
async function save() {
  if (!ready.value) return
  const current = editor.value?.current
  const input = { title: title.value, body: body.value }
  const result = editor.value?.remove && current
    ? await write(() => sitesAPI.deleteNotice(props.siteId, current))
    : await write(() => sitesAPI.saveNotice(props.siteId, input, current))
  if (result) {
    editor.value = undefined
    void read(true)
  }
}
</script>

<template>
  <div class="space-y-3 p-4">
    <div v-if="mode === 'notices'" class="flex items-center justify-end">
      <button type="button" class="btn btn-secondary btn-sm" @click="edit()">{{ copy.addNotice }}</button>
    </div>
    <div v-if="error" role="alert" class="flex flex-wrap items-center gap-2 text-sm text-red-700 dark:text-red-300">
      {{ errorText(error) }} <button type="button" class="btn btn-secondary btn-sm" @click="read(true)">{{ copy.retry }}</button>
    </div>
    <p v-if="pending && !data" role="status" class="py-3 text-sm text-muted">{{ copy.loading }}</p>
    <p v-if="data && !data.result.items.length" class="py-3 text-sm text-muted">{{ mode === 'notices' ? copy.noNotices : copy.noActivity }}</p>
    <div v-else-if="data" class="overflow-hidden rounded-lg border border-default">
      <ul v-if="data.mode === 'notices'" class="divide-y divide-default">
        <li v-for="notice in data.result.items" :key="notice.id" class="space-y-1.5 px-3 py-3">
          <div class="flex flex-wrap items-start justify-between gap-2">
            <div class="min-w-0">
              <h3 class="text-sm font-semibold text-highlighted [overflow-wrap:anywhere]">{{ notice.title }}</h3>
              <time :datetime="notice.updated_at" class="text-xs text-muted">{{ formatTime(notice.updated_at) }}</time>
            </div>
            <div class="flex gap-2">
              <button type="button" class="btn btn-secondary btn-sm" :disabled="busy" @click="edit(notice)">{{ copy.editNotice }}</button>
              <button type="button" class="btn btn-ghost btn-sm" :disabled="busy" @click="edit(notice, true)">{{ copy.remove }}</button>
            </div>
          </div>
          <p class="whitespace-pre-wrap text-sm text-toned [overflow-wrap:anywhere]">{{ notice.body }}</p>
        </li>
      </ul>
      <ol v-else class="divide-y divide-default">
        <li v-for="item in data.result.items" :key="item.id" class="flex flex-wrap items-center justify-between gap-2 px-3 py-2 text-sm">
          {{ copy.actions[item.action] }} <time :datetime="item.occurred_at" class="text-xs text-muted">{{ formatTime(item.occurred_at) }}</time>
        </li>
      </ol>
      <SitePagination :result="data.result" @page="page = $event" />
    </div>
    <BaseDialog
      v-if="editor" :show="true" :title="editor.remove ? copy.removeNotice : editor.current ? copy.editNotice : copy.addNotice"
      :close-on-escape="!busy" :close-button-disabled="busy" @close="close"
    >
      <form id="site-notice-form" class="space-y-3" @submit.prevent="save">
        <p v-if="editor.remove" class="whitespace-pre-wrap text-sm text-toned [overflow-wrap:anywhere]">{{ editor.current?.title }}</p>
        <fieldset v-else :disabled="busy" class="space-y-3">
          <label class="block text-sm font-medium">
            {{ copy.noticeTitle }} <input v-model="title" class="input mt-1" maxlength="160" required />
          </label>
          <label class="block text-sm font-medium">
            {{ copy.noticeBody }} <textarea v-model="body" class="input mt-1 resize-y" maxlength="4000" rows="6" required />
          </label>
        </fieldset>
        <p v-if="failure" role="alert" class="text-sm text-red-700 dark:text-red-300">{{ errorText(failure, true) }}</p>
      </form>
      <template #footer>
        <button type="button" class="btn btn-secondary" :disabled="busy" @click="close">{{ copy.cancel }}</button>
        <button type="submit" form="site-notice-form" class="btn btn-primary" :disabled="!ready">
          {{ busy ? copy.working : editor.remove ? copy.remove : copy.save }}
        </button>
      </template>
    </BaseDialog>
  </div>
</template>
