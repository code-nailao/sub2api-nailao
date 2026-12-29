<script setup lang="ts">
import { computed, onBeforeUnmount, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { buildApiUrl } from '@/api/client'
import { ADMIN_UI_REQUEST_HEADER } from '@/api/adminUIRequest'
import type { WalletOverviewMember } from './overview'

interface Result {
  status: string
  checked_at: string
  duration_ms: number
  retry_at: string
  timed_out?: boolean
  http_status?: number
}
interface Preview { ticket?: string; previous_unknown?: boolean; retry_after?: string; model: string; protocol: string; route_id?: string; busy: boolean; health?: Result }
interface Row { member: WalletOverviewMember; preview?: Preview; state: string; selected: boolean }
const { t: copyText } = useI18n({ useScope: 'local', messages: {
  zh: {
    truncated: '本次仅预览当前页前 20 个异常渠道。可缩小筛选范围或在渠道行单独复测。',
    title: '异常账号复测', scope: '仅限完整管理员。只检测当前选择的异常渠道，每个渠道发起一次文本请求，可能产生上游费用。结果不会自动启停账号或切换路由。',
    limit: '全站每 5 分钟最多复测 5 个账号，并发上限 2，20 秒超时。同一账号冷却 5 分钟，预览有效期 2 分钟。',
    confirm: '我已核对范围和可能产生的费用', run: '复测所选（{n}）', loading: '核对配置中', running: '探测中',
    ready: '可复测', unavailable: '不可用或无权限', interrupted: '结果未知，可能已计费，请勿直接重试', changed: '配置或状态变化，请重新核对',
    warning: '结果未确认，可能已计费，请先核验。', reviewed: '我已核验之前的请求和费用，确认需要再次复测', stale: '请求发出后配置变化，结果未知', limited: '达到全站上限或账号冷却中', passed: '通过', wrong_answer: '响应内容不符', rejected: '上游拒绝', error: '复测失败', unknown: '结果未知', timeout: '超时，结果未知',
    retry: '可再次复测', previous: '最近结果', close: '关闭'
  },
  en: {
    truncated: 'Previewing the first 20 unhealthy channels. Narrow the filter or select a single row for other accounts.',
    title: 'Retest unhealthy accounts', scope: 'Full administrators only. One potentially billable text request per selected channel. No account or routing changes.',
    limit: 'Site-wide limit of 5 checks per 5 minutes, 2 concurrent. Timeout 20s. Each account cools down for 5 minutes. Previews expire in 2 minutes.',
    confirm: 'I reviewed the scope and possible cost', run: 'Retest selected ({n})', loading: 'Checking configuration', running: 'Probing',
    ready: 'Ready', unavailable: 'Unavailable or forbidden', interrupted: 'Unknown result. Charges may apply. Avoid repeating the request.', changed: 'Configuration or status changed. Review again.',
    warning: 'Outcome unconfirmed. Charges may apply. Verify before retrying.', reviewed: 'I checked the previous requests and charges and need another test', stale: 'Configuration changed after dispatch', limited: 'Shared limit reached or account cooling down', passed: 'Passed', wrong_answer: 'Unexpected answer', rejected: 'Rejected', error: 'Failed', unknown: 'Unknown', timeout: 'Timeout, outcome unknown',
    retry: 'Retry after', previous: 'Latest result', close: 'Close'
  }
} })
const rows = ref<Row[]>([])
const confirmed = ref(false)
const busy = ref(false)
const submitted = ref(false)
const reviewed = ref(false)
const previewLimit = 20
const truncated = ref(false)
const needsReview = computed(() => selected.value.some(row => row.preview?.previous_unknown))
const selected = computed(() => rows.value.filter(row => row.selected && row.state === 'ready'))
let session: AbortController | undefined
function close() {
  if (busy.value && submitted.value) return
  session?.abort()
  rows.value = []
}
onBeforeUnmount(() => session?.abort())

async function check(row: Row, run: boolean, signal: AbortSignal) {
  const model = row.member.retest_model!
  const url = buildApiUrl('/admin/accounts/' + row.member.account_id + '/test')
  row.state = run ? 'running' : 'loading'
  const controller = new AbortController()
  const abort = () => controller.abort()
  signal.addEventListener('abort', abort, { once: true })
  const timeout = window.setTimeout(abort, 25_000)
  try {
    // Explicit fetch avoids automatically replaying a billable POST on token refresh.
    const response = await fetch(run ? url : url + '?health=1&model_id=' + encodeURIComponent(model), {
      method: run ? 'POST' : 'GET', cache: 'no-store', redirect: 'error',
      signal: controller.signal,
      headers: { Authorization: 'Bearer ' + localStorage.getItem('auth_token'), [ADMIN_UI_REQUEST_HEADER]: '1', 'Content-Type': 'application/json' },
      body: run ? JSON.stringify({ mode: 'capability', capability: 'health', model_id: model, route_id: row.preview!.route_id,
        protocol: row.preview!.protocol, ticket: row.preview!.ticket, reviewed_previous: reviewed.value && !!row.preview?.previous_unknown, confirm_cost: true, confirm_max_turns: 1 }) : undefined
    })
    if (!response.ok) {
      const reason = (await response.json().catch(() => ({})))?.reason
      if (response.status === 429) row.state = 'limited'
      else if (reason === 'CAPABILITY_RESULT_STALE') row.state = 'stale'
      else if (response.status === 409 && ['RETEST_PREVIEW', 'CAPABILITY_ROUTE', 'RETEST_UNAVAILABLE'].includes(reason)) row.state = 'changed'
      else row.state = run ? 'interrupted' : 'unavailable'
      return
    }
    const { data } = await response.json() as { data: Preview }
    row.preview = data
    if (run) {
      row.state = data.health?.timed_out ? 'timeout' : data.health?.status || 'unknown'
    } else if (!data.route_id || !data.ticket) {
      row.state = 'unavailable'
    } else if (data.busy || (data.retry_after && Date.parse(data.retry_after) > Date.now()) || (data.health && Date.parse(data.health.retry_at) > Date.now())) {
      row.state = 'limited'
    } else {
      row.state = 'ready'
      row.selected = rows.value.length === 1
    }
  } catch {
    row.state = run ? 'interrupted' : 'unavailable'
  } finally {
    window.clearTimeout(timeout)
    signal.removeEventListener('abort', abort)
  }
}
async function batch(items: Row[], run: boolean) {
  const controller = new AbortController()
  session = controller
  busy.value = true
  const queue = [...items]
  async function next() {
    while (!controller.signal.aborted && queue.length) {
      await check(queue.shift()!, run, controller.signal)
    }
  }
  await Promise.all([next(), next()])
  if (session === controller) busy.value = false
}
function open(members: WalletOverviewMember[]) {
  if (rows.value.length) return
  const unique = new Map(members.filter(member => member.retest_model).map(member => [member.account_id, member]))
  truncated.value = unique.size > previewLimit
  rows.value = Array.from(unique.values()).slice(0, previewLimit).map(member => ({ member, state: 'loading', selected: false }))
  confirmed.value = submitted.value = reviewed.value = false
  if (rows.value.length) void batch(rows.value, false)
}
function run() {
  if ((needsReview.value && !reviewed.value) || busy.value || submitted.value || !confirmed.value || !selected.value.length || selected.value.length > 5) return
  submitted.value = true
  void batch(selected.value, true)
}
defineExpose({ open })
</script>

<template>
  <BaseDialog :show="!!rows.length" :title="copyText('title')" @close="close">
    <p class="text-sm leading-6 text-toned">{{ copyText('scope') }}</p>
    <p class="my-2 text-xs leading-5 text-muted">{{ copyText('limit') }}</p>
    <p v-if="truncated" class="text-sm text-warning">{{ copyText('truncated') }}</p>
    <div class="max-h-[40vh] divide-y divide-default overflow-y-auto" aria-live="polite">
      <label v-for="row in rows" :key="row.member.account_id" class="flex gap-3 py-3 text-sm">
        <input v-model="row.selected" class="mt-1 size-4 shrink-0 accent-primary-600" type="checkbox"
          :disabled="busy || submitted || row.state !== 'ready' || (!row.selected && selected.length >= 5)" @change="confirmed = reviewed = false" />
        <span class="min-w-0 break-words">
          <strong>{{ row.member.name }}</strong> · {{ row.preview?.model || row.member.retest_model }} {{ row.preview?.protocol }}
          <span class="block font-medium" :class="row.state === 'passed' ? 'text-success' : row.state === 'ready' ? 'text-muted' : 'text-warning'">{{ copyText(row.state) }}</span>
          <span v-if="row.preview?.previous_unknown || ['timeout', 'unknown', 'interrupted', 'stale'].includes(row.state)" role="alert" class="block text-sm font-semibold text-error">{{ copyText('warning') }}</span>
          <span v-if="row.preview?.retry_after && !row.preview.health && row.state === 'limited'" class="block text-xs">{{ copyText('retry') }} {{ new Date(row.preview.retry_after).toLocaleTimeString() }}</span>
          <span v-if="row.preview?.health" class="block text-xs leading-5 text-muted">
            {{ copyText('previous') }} · {{ copyText(row.preview.health.timed_out ? 'timeout' : row.preview.health.status) }}
            · {{ row.preview.health.duration_ms }} ms <span v-if="row.preview.health.http_status">· HTTP {{ row.preview.health.http_status }}</span>
            · {{ new Date(row.preview.health.checked_at).toLocaleTimeString() }}
            · {{ copyText('retry') }} {{ new Date(row.preview.health.retry_at).toLocaleTimeString() }}
          </span>
        </span>
      </label>
    </div>
    <label v-if="needsReview && !submitted" class="mt-4 flex items-center gap-2 text-sm">
      <input v-model="reviewed" type="checkbox" class="size-4" @change="confirmed = false" />{{ copyText('reviewed') }}
    </label>
    <label v-if="!submitted" class="mt-4 flex items-center gap-2 text-sm">
      <input v-model="confirmed" type="checkbox" class="size-4 accent-primary-600" :disabled="busy || !selected.length || (needsReview && !reviewed)" />{{ copyText('confirm') }}
    </label>
    <div class="mt-4 flex justify-end gap-2">
      <button class="btn btn-secondary" :disabled="busy && submitted" @click="close">{{ copyText('close') }}</button>
      <button v-if="!submitted" class="btn btn-primary" :disabled="busy || !confirmed || !selected.length || (needsReview && !reviewed)" @click="run">{{ copyText('run', { n: selected.length }) }}</button>
    </div>
  </BaseDialog>
</template>
