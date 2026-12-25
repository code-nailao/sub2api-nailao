<template>
  <BaseDialog
    :show="true" :title="title" :close-button-disabled="saving"
    :close-on-click-outside="!saving" :close-on-escape="!saving" @close="emit('close')"
  >
    <form class="space-y-4" @submit.prevent="save">
      <p v-if="error" role="alert" class="rounded-lg bg-red-50 p-3 text-sm text-red-700 dark:bg-red-950/40 dark:text-red-300">
        {{ label(error) }}
      </p>
      <fieldset :disabled="saving" class="space-y-4">
        <template v-if="mode === 'channels'">
          <label class="block space-y-1">
            <span class="input-label">{{ label('name') }}</span>
            <input v-model.trim="channel.name" class="input w-full" maxlength="80" required />
          </label>
          <label class="block space-y-1">
            <span class="input-label">{{ label('type') }}</span>
            <select v-model="channel.kind" class="input w-full" :disabled="Boolean(existingChannel)" @change="clearChannelFields">
              <option v-for="kind in channelKinds" :key="kind" :value="kind">{{ label('kinds.' + kind) }}</option>
            </select>
          </label>
          <p v-if="channel.kind === 'primary_email'" class="text-sm text-muted">{{ label('primaryHelp') }}</p>
          <label v-else class="block space-y-1">
            <span class="input-label">{{ label(channel.kind === 'email' ? 'emailDestination' : 'webhookDestination') }}</span>
            <input
              v-model.trim="destination" type="password" class="input w-full" autocomplete="new-password"
              :inputmode="channel.kind === 'email' ? 'email' : 'url'" :maxlength="channel.kind === 'email' ? 254 : 2048"
              :required="!existingChannel?.configured"
            />
            <span v-if="existingChannel?.configured" class="block text-xs text-muted">{{ label('preserveDestination') }}</span>
          </label>
          <template v-if="hasSignature">
            <label class="block space-y-1">
              <span class="input-label">{{ label('secret') }}</span>
              <input
                v-model="secret" type="password" class="input w-full" autocomplete="new-password"
                maxlength="512" :disabled="clearSecret"
              />
              <span v-if="existingChannel?.signed" class="block text-xs text-muted">{{ label('preserveSecret') }}</span>
            </label>
            <label v-if="existingChannel?.signed" class="flex items-center gap-2 text-sm">
              <input v-model="clearSecret" type="checkbox" class="accent-primary-600" />
              {{ label('clearSecret') }}
            </label>
          </template>
          <label class="flex items-center gap-2 text-sm">
            <input v-model="channel.enabled" type="checkbox" class="accent-primary-600" />
            {{ label('enabled') }}
          </label>
        </template>

        <template v-else>
          <div class="grid gap-3 sm:grid-cols-2">
            <label class="block space-y-1">
              <span class="input-label">{{ label('scope') }}</span>
              <select v-model="rule.scope" class="input w-full" @change="resetTarget">
                <option value="account">{{ label('scopes.account') }}</option>
                <option value="group">{{ label('scopes.group') }}</option>
              </select>
            </label>
            <label class="block space-y-1">
              <span class="input-label">{{ label('metric') }}</span>
              <select v-model="rule.metric" class="input w-full" @change="resetTarget">
                <option v-for="metric in metrics" :key="metric" :value="metric">{{ label('metrics.' + metric) }}</option>
              </select>
            </label>
          </div>
          <div class="space-y-2">
            <div class="input-label">{{ label('target') }}</div>
            <p v-if="selectedTarget" class="text-sm font-medium text-primary-700 dark:text-primary-300">
              {{ label('targetSelected', { name: selectedTarget.name }) }}
            </p>
            <div class="flex gap-2">
              <input
                v-model.trim="targetQuery" class="input min-w-0 flex-1" maxlength="200"
                :placeholder="label('targetSearch')" :aria-label="label('targetSearch')"
                @keydown.enter.prevent="loadTargets(1)"
              />
              <button type="button" class="btn btn-secondary" @click="loadTargets(1)">{{ label('search') }}</button>
            </div>
            <p v-if="targetLoading" role="status" class="text-sm text-muted">{{ label('loading') }}</p>
            <p v-else-if="targetError" role="alert" class="text-sm text-red-600 dark:text-red-400">
              {{ label('targetLoadFailed') }}
              <button type="button" class="font-medium underline" @click="loadTargets(targetPage)">{{ label('retry') }}</button>
            </p>
            <p v-else-if="!targets.length" class="text-sm text-muted">{{ label('targetEmpty') }}</p>
            <div v-else class="max-h-40 overflow-auto rounded-lg border border-default">
              <button
                v-for="item in targets" :key="item.id" type="button"
                class="block w-full px-3 py-1.5 text-left text-sm hover:bg-elevated"
                :class="{ 'font-semibold text-primary-700 dark:text-primary-300': rule.target_id === item.id }"
                :aria-pressed="rule.target_id === item.id" @click="chooseTarget(item)"
              >
                {{ item.name }} <span class="text-xs text-muted">#{{ item.id }}</span>
              </button>
            </div>
            <Pagination
              v-if="targetTotal > 10" :page="targetPage" :page-size="10" :total="targetTotal"
              :show-page-size-selector="false" @update:page="loadTargets"
            />
          </div>

          <div class="grid gap-3 sm:grid-cols-2">
            <label class="block space-y-1">
              <span class="input-label">{{ label('threshold') }}{{ rule.metric === 'balance' ? '' : ' (%)' }}</span>
              <input v-model.trim="rule.threshold" class="input w-full" inputmode="decimal" maxlength="31" required />
            </label>
            <label v-if="rule.metric === 'balance'" class="block space-y-1">
              <span class="input-label">{{ label('unit') }}</span>
              <input v-model.trim="rule.unit" class="input w-full" maxlength="16" required />
            </label>
          </div>
          <p class="text-xs text-muted">{{ label(rule.metric === 'balance' ? 'balanceHelp' : 'quotaHelp') }}</p>

          <fieldset class="space-y-2">
            <legend class="input-label">{{ label('sections.channels') }}</legend>
            <p v-if="channelLoading" role="status" class="text-sm text-muted">{{ label('loading') }}</p>
            <p v-else-if="channelError" role="alert" class="text-sm text-red-600 dark:text-red-400">
              {{ label('errors.load') }}
              <button type="button" class="font-medium underline" @click="loadChannels">{{ label('retry') }}</button>
            </p>
            <p v-else-if="!choices.length" class="text-sm text-muted">{{ label('noChannels') }}</p>
            <template v-else>
              <div class="grid max-h-40 gap-2 overflow-auto rounded-lg border border-default p-3 sm:grid-cols-2">
                <label v-for="item in choices" :key="item.id" class="flex min-w-0 items-center gap-2 text-sm">
                  <input v-model="rule.channel_ids" type="checkbox" class="accent-primary-600" :value="item.id" />
                  <span class="break-all">{{ item.name }}<span v-if="!item.enabled" class="ml-1 text-xs text-muted">({{ label('disabled') }})</span></span>
                </label>
              </div>
              <p class="text-xs text-muted">{{ label('channelsHelp') }}</p>
            </template>
          </fieldset>

          <div class="flex flex-wrap gap-x-5 gap-y-2">
            <label class="flex items-center gap-2 text-sm">
              <input v-model="rule.enabled" type="checkbox" class="accent-primary-600" />
              {{ label('enabled') }}
            </label>
            <label class="flex items-center gap-2 text-sm">
              <input v-model="rule.notify_recovery" type="checkbox" class="accent-primary-600" />
              {{ label('recovery') }}
            </label>
            <label v-if="rule.metric !== 'quota_5h'" class="flex items-center gap-2 text-sm">
              <input v-model="rule.notify_failure" type="checkbox" class="accent-primary-600" />
              {{ label('failSignals') }}
            </label>
          </div>
          <p v-if="rule.notify_recovery" class="text-xs text-muted">{{ label('recoveryHelp') }}</p>
          <label v-if="rule.notify_failure && rule.metric !== 'quota_5h'" class="block space-y-1">
            <span class="input-label">{{ label('cooldown') }}</span>
            <input v-model.number="rule.cooldown_minutes" type="number" class="input w-full" min="5" max="10080" step="1" required />
            <span class="block text-xs text-muted">{{ label('failureHelp') }}</span>
          </label>
        </template>
      </fieldset>

      <div class="flex flex-wrap justify-end gap-2 border-t border-default pt-4">
        <button type="button" class="btn btn-secondary" :disabled="saving" @click="emit('close')">{{ label('cancel') }}</button>
        <button type="submit" class="btn btn-primary" :disabled="saving || (mode === 'rules' && (channelLoading || channelError))">
          {{ label(saving ? 'saving' : 'save') }}
        </button>
      </div>
    </form>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Pagination from '@/components/common/Pagination.vue'
import { isStepUpCancelled, type StepUpController } from '@/composables/useStepUp'
import {
  channelKinds, metrics, noticeAPI, noticeErrorMarker,
  type NoticeChannel, type NoticeChannelInput, type NoticeRule, type NoticeRuleInput, type NoticeTarget
} from './api'
import { useNoticeMessages } from './messages'

const props = defineProps<{
  mode: 'channels' | 'rules'
  existingChannel?: NoticeChannel
  existingRule?: NoticeRule
  stepUp: StepUpController
}>()
const emit = defineEmits<{ close: []; saved: [] }>()
const { t: label } = useNoticeMessages()
const title = computed(() => label(props.mode === 'channels'
  ? props.existingChannel ? 'editChannel' : 'createdChannel'
  : props.existingRule ? 'editRule' : 'createdRule'))
const channel = reactive<NoticeChannelInput>({
  revision: props.existingChannel?.revision ?? 0,
  name: props.existingChannel?.name ?? '',
  kind: props.existingChannel?.kind ?? 'email',
  enabled: props.existingChannel?.enabled ?? false
})
const previous = props.existingRule
const rule = reactive<NoticeRuleInput>({
  revision: previous?.revision ?? 0, scope: previous?.scope ?? 'account', target_id: previous?.target_id ?? 0,
  metric: previous?.metric ?? 'balance', threshold: previous?.threshold ?? '', unit: previous?.unit ?? '',
  enabled: previous?.enabled ?? false, notify_recovery: previous?.notify_recovery ?? false,
  notify_failure: previous?.notify_failure ?? false, cooldown_minutes: previous?.cooldown_minutes ?? 60,
  channel_ids: [...(previous?.channel_ids ?? [])]
})
const destination = ref('')
const secret = ref('')
const clearSecret = ref(false)
const hasSignature = computed(() => ['webhook', 'dingtalk', 'feishu'].includes(channel.kind))
const error = ref('')
const saving = ref(false)
const selectedTarget = ref<NoticeTarget | null>(previous ? {
  id: previous.target_id, name: previous.target_name || label('missingTarget', { id: previous.target_id })
} : null)
const targetQuery = ref('')
const targets = ref<NoticeTarget[]>([])
const targetPage = ref(1)
const targetTotal = ref(0)
const targetError = ref(false)
const targetLoading = ref(false)
const choices = ref<NoticeChannel[]>([])
const channelError = ref(false)
const channelLoading = ref(false)
let targetRequest: AbortController | undefined
let channelRequest: AbortController | undefined

onMounted(() => {
  if (props.mode === 'rules') {
    void loadTargets(1)
    void loadChannels()
  }
})
onBeforeUnmount(() => {
  targetRequest?.abort()
  channelRequest?.abort()
  clearChannelFields()
})

function clearChannelFields() {
  destination.value = ''
  secret.value = ''
  clearSecret.value = false
}

function resetTarget() {
  rule.target_id = 0
  selectedTarget.value = null
  targetQuery.value = ''
  if (rule.metric !== 'balance') rule.unit = ''
  if (rule.metric === 'quota_5h') rule.notify_failure = false
  void loadTargets(1)
}

function chooseTarget(item: NoticeTarget) {
  selectedTarget.value = item
  rule.target_id = item.id
}

async function loadTargets(page: number) {
  targetRequest?.abort()
  const request = targetRequest = new AbortController()
  targetLoading.value = true
  targetError.value = false
  try {
    const result = await noticeAPI.targets({
      scope: rule.scope, metric: rule.metric, q: targetQuery.value, page, page_size: 10
    }, request.signal)
    if (!request.signal.aborted) {
      targets.value = result.items
      targetPage.value = result.page
      targetTotal.value = result.total
    }
  } catch {
    if (!request.signal.aborted) targetError.value = true
  } finally {
    if (!request.signal.aborted) targetLoading.value = false
  }
}

async function loadChannels() {
  channelRequest?.abort()
  const request = channelRequest = new AbortController()
  channelLoading.value = true
  channelError.value = false
  try {
    const result = await noticeAPI.channels({ page: 1, page_size: 100 }, request.signal)
    if (!request.signal.aborted) {
      choices.value = result.items
      rule.channel_ids = rule.channel_ids.filter((id) => result.items.some((c) => c.id === id))
    }
  } catch {
    if (!request.signal.aborted) channelError.value = true
  } finally {
    if (!request.signal.aborted) channelLoading.value = false
  }
}

function ruleError() {
  if (!rule.target_id) return 'targetPick'
  if (rule.channel_ids.length < 1 || rule.channel_ids.length > 12) return 'chooseChannel'
  if (!/^[0-9]{1,18}(?:\.[0-9]{1,12})?$/.test(rule.threshold) ||
    (rule.metric === 'balance' && !rule.unit) ||
    (rule.metric !== 'balance' && !(Number(rule.threshold) > 0 && Number(rule.threshold) <= 100)) ||
    !Number.isInteger(rule.cooldown_minutes) || rule.cooldown_minutes < 5 || rule.cooldown_minutes > 10080) {
    return 'thresholdInvalid'
  }
  return ''
}

async function save() {
  if (saving.value) return
  error.value = props.mode === 'rules' ? ruleError() : ''
  if (error.value) return
  saving.value = true
  try {
    if (props.mode === 'rules') {
      const input = { ...rule, channel_ids: [...rule.channel_ids] }
      await props.stepUp.run(() => noticeAPI.saveRule(props.existingRule?.id ?? 0, input))
    } else {
      const input: NoticeChannelInput = { ...channel }
      if (channel.kind !== 'primary_email' && destination.value) input.destination_secret = destination.value
      if (hasSignature.value && (clearSecret.value || secret.value)) input.secret = clearSecret.value ? '' : secret.value
      await props.stepUp.run(() => noticeAPI.saveChannel(props.existingChannel?.id ?? 0, input))
      clearChannelFields()
    }
    emit('saved')
  } catch (cause) {
    if (!isStepUpCancelled(cause)) error.value = 'errors.' + noticeErrorMarker(cause, 'write')
  } finally {
    saving.value = false
  }
}
</script>
