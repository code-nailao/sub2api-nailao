<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { InvoiceCredit } from '@/api/invoiceCredits'
import Skeleton from '@/components/common/Skeleton.vue'
import Icon from '@/components/icons/Icon.vue'
import { formatDateTime } from '@/utils/format'
import { formatCents } from './creditAmounts'

const query = defineModel<string>('query', { required: true })
const selection = defineModel<number | null>({ required: true })
const props = defineProps<{
  items: InvoiceCredit[]
  state: 'idle' | 'loading' | 'ready' | 'error'
  invalid: boolean
  locked: boolean
}>()
defineEmits<{ search: [] }>()
const { t: copyText, locale } = useI18n({ useScope: 'parent' })
const hint = computed(() => {
  if (props.invalid) return copyText('invalidUser')
  if (props.state === 'error') return copyText('loadFailed')
  return props.state === 'ready' ? copyText('empty') : copyText('searchHint')
})
</script>

<template>
  <section class="min-w-0">
    <h2 class="font-semibold">{{ copyText('records') }}</h2>
    <form class="mt-3 flex items-center gap-2" autocomplete="off" @submit.prevent="$emit('search')">
      <input
        v-model="query" name="user_id" class="input min-w-0 flex-1 tabular-nums"
        inputmode="numeric" :placeholder="copyText('userHint')" :aria-label="copyText('userId')"
        :aria-invalid="invalid" :disabled="locked"
      />
      <button type="submit" class="btn btn-secondary shrink-0" :disabled="locked || invalid || !query || state === 'loading'">
        <Icon name="search" size="sm" aria-hidden="true" />{{ copyText('search') }}
      </button>
    </form>

    <div
      role="radiogroup" :aria-label="copyText('records')" :aria-busy="state === 'loading'"
      class="records mt-3 overflow-y-auto rounded-[var(--console-radius-control)] border border-gray-200"
    >
      <div v-if="state === 'loading'" class="console-skeleton" aria-hidden="true">
        <div v-for="i in 3" :key="i" class="record">
          <Skeleton variant="circle" :width="16" :height="16" />
          <div class="space-y-2">
            <Skeleton width="68%" :height="12" />
            <Skeleton width="35%" :height="10" />
          </div>
          <Skeleton :width="76" :height="14" />
        </div>
      </div>
      <div
        v-else-if="!items.length" role="status" class="grid h-full place-content-center gap-2 px-4 text-center text-[13px]"
        :class="{ 'text-red-600 dark:text-red-400': invalid || state === 'error' }"
      >
        <Icon v-if="!invalid && state !== 'error'" name="inbox" class="mx-auto" aria-hidden="true" />
        {{ hint }}
      </div>
      <template v-else>
        <label v-for="item in items" :key="item.adjustment_id" class="record text-[13px] leading-5 tabular-nums">
          <input
            v-model="selection" name="adjustment_id" type="radio" class="size-4"
            :value="item.adjustment_id" :disabled="locked || item.registered"
          />
          <span class="min-w-0">
            <time class="block truncate" :datetime="item.created_at">
              {{ formatDateTime(item.created_at, undefined, locale) }}
            </time>
            <span class="block truncate text-xs" :title="item.reference">
              #{{ item.adjustment_id }}<template v-if="item.reference"> · {{ item.reference }}</template>
            </span>
          </span>
          <span class="min-w-0 text-right">
            <strong class="block truncate font-medium">USD {{ formatCents(item.credited_cents) }}</strong>
            <span class="block text-xs">{{ item.registered ? copyText('registered') : selection === item.adjustment_id ? copyText('selected') : copyText('available') }}</span>
          </span>
        </label>
      </template>
    </div>
  </section>
</template>

<style scoped>
.records {
  height: calc(10.5rem + 2px);
  scrollbar-gutter: stable;
  color: var(--console-muted);
}
.record {
  display: grid;
  grid-template-columns: 1rem minmax(0, 1fr) minmax(0, max-content);
  gap: .625rem;
  align-items: center;
  height: 3.5rem;
  padding: 0 .75rem;
}
.record + .record { border-top: 1px solid var(--console-line); }
.record :is(strong, time) { color: var(--console-strong); }
.record:has(:enabled) { cursor: pointer; }
.record:has(:enabled):hover { background: var(--console-hover); }
.record:has(:checked) { background: var(--console-selected); color: var(--console-active-icon); }
.record:has(:disabled:not(:checked)) :is(strong, time) { color: inherit; }
@media (max-width: 420px) {
  .record { gap: .375rem; padding: 0 .5rem; font-size: .75rem; }
}
</style>
