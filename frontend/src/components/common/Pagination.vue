<template>
  <div class="flex items-center justify-between border-t border-default bg-default px-4 py-3 text-sm text-toned sm:px-6">
    <div class="flex flex-1 items-center justify-between gap-2 sm:hidden">
      <UButton type="button" color="neutral" variant="outline" :disabled="page <= 1" @click="goToPage(page - 1)">
        {{ t('pagination.previous') }}
      </UButton>
      <span class="tabular-nums">
        {{ totalIsLowerBound
          ? t('pagination.pageOfAtLeast', { page, total: totalPages })
          : t('pagination.pageOf', { page, total: totalPages }) }}
      </span>
      <UButton type="button" color="neutral" variant="outline" :aria-label="t('pagination.next')" :disabled="page >= totalPages" @click="goToPage(page + 1)">
        {{ t('pagination.next') }}
      </UButton>
    </div>

    <div class="hidden min-w-0 flex-1 flex-wrap items-center justify-between gap-3 sm:flex">
      <div class="flex flex-wrap items-center gap-x-4 gap-y-2">
        <p class="tabular-nums">
          {{ t('pagination.showing') }}
          <span class="font-medium">{{ fromItem }}</span>
          {{ t('pagination.to') }}
          <span class="font-medium">{{ toItem }}</span>
          {{ totalIsLowerBound ? t('pagination.ofAtLeast') : t('pagination.of') }}
          <span class="font-medium">{{ total }}</span>
          {{ t('pagination.results') }}
        </p>

        <div v-if="showPageSizeSelector" class="flex items-center gap-2">
          <span>{{ t('pagination.perPage') }}:</span>
          <div class="page-size-select w-20">
            <Select
              :model-value="pageSize"
              :options="pageSizeSelectOptions"
              :aria-label="t('pagination.perPage')"
              @update:model-value="handlePageSizeChange"
            />
          </div>
        </div>

        <div v-if="showJump" class="flex items-center gap-2">
          <span>{{ t('pagination.jumpTo') }}</span>
          <UInput
            v-model="jumpPage"
            type="number"
            min="1"
            :max="totalPages"
            class="w-20"
            :ui="{ base: 'h-8 px-2 text-sm' }"
            :aria-label="t('pagination.jumpTo')"
            :placeholder="t('pagination.jumpPlaceholder')"
            @keyup.enter="submitJump"
          />
          <UButton type="button" color="neutral" variant="ghost" size="sm" class="btn btn-ghost btn-sm" @click="submitJump">
            {{ t('pagination.jumpAction') }}
          </UButton>
        </div>
      </div>

      <UPagination
        as="nav"
        aria-label="Pagination"
        :page="page"
        :items-per-page="pageSize"
        :total="total"
        :disabled="totalPages === 0"
        :show-controls="false"
        show-edges
        :ui="{ list: 'flex-wrap' }"
        @update:page="goToPage"
      >
        <template #prev>
          <UButton type="button" color="neutral" variant="outline" size="sm" square :aria-label="t('pagination.previous')">
            <Icon name="chevronLeft" size="sm" aria-hidden="true" />
          </UButton>
        </template>
        <template #item="{ item }">
          <UButton
            v-if="item.type === 'page' && totalPages"
            type="button"
            size="sm"
            class="min-w-8 tabular-nums"
            :color="item.value === page ? 'primary' : 'neutral'"
            :variant="item.value === page ? 'solid' : 'outline'"
            :aria-label="t('pagination.goToPage', { page: item.value })"
          >
            {{ item.value }}
          </UButton>
        </template>
        <template #ellipsis><span class="px-1 text-muted" aria-hidden="true">…</span></template>
        <template #next>
          <UButton type="button" color="neutral" variant="outline" size="sm" square :aria-label="t('pagination.next')">
            <Icon name="chevronRight" size="sm" aria-hidden="true" />
          </UButton>
        </template>
      </UPagination>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import UButton from '@nuxt/ui/components/Button.vue'
import UInput from '@nuxt/ui/components/Input.vue'
import UPagination from '@nuxt/ui/components/Pagination.vue'
import Icon from '@/components/icons/Icon.vue'
import Select from './Select.vue'
import { getConfiguredTablePageSizeOptions, normalizeTablePageSize } from '@/utils/tablePreferences'
import { setPersistedPageSize } from '@/composables/usePersistedPageSize'

const { t } = useI18n()

interface Props {
  total: number
  totalIsLowerBound?: boolean
  page: number
  pageSize: number
  pageSizeOptions?: number[]
  showPageSizeSelector?: boolean
  showJump?: boolean
}

interface Emits {
  (e: 'update:page', page: number): void
  (e: 'update:pageSize', pageSize: number): void
}

const props = withDefaults(defineProps<Props>(), {
  totalIsLowerBound: false,
  pageSizeOptions: () => getConfiguredTablePageSizeOptions(),
  showPageSizeSelector: true,
  showJump: false
})

const emit = defineEmits<Emits>()

const totalPages = computed(() => Math.ceil(props.total / props.pageSize))

const fromItem = computed(() => {
  if (props.total === 0) return 0
  return (props.page - 1) * props.pageSize + 1
})

const toItem = computed(() => {
  const to = props.page * props.pageSize
  return to > props.total ? props.total : to
})

const pageSizeSelectOptions = computed(() => {
  const options = Array.from(
    new Set([
      ...getConfiguredTablePageSizeOptions(),
      normalizeTablePageSize(props.pageSize)
    ])
  ).sort((a, b) => a - b)

  return options.map((size) => ({
    value: size,
    label: String(size)
  }))
})

const jumpPage = ref('')

const goToPage = (newPage: number) => {
  if (newPage >= 1 && newPage <= totalPages.value && newPage !== props.page) {
    emit('update:page', newPage)
  }
}

const handlePageSizeChange = (value: string | number | boolean | null) => {
  if (value === null || typeof value === 'boolean') return
  const newPageSize = normalizeTablePageSize(typeof value === 'string' ? parseInt(value, 10) : value)
  setPersistedPageSize(newPageSize)
  emit('update:pageSize', newPageSize)
}

const submitJump = () => {
  const value = String(jumpPage.value).trim()
  if (!value) return
  const pageNum = Number.parseInt(value, 10)
  if (Number.isNaN(pageNum)) return
  const nextPage = Math.min(Math.max(pageNum, 1), totalPages.value)
  jumpPage.value = ''
  goToPage(nextPage)
}
</script>

<style scoped>
.page-size-select :deep(.select-trigger) {
  min-height: 2rem;
  height: 2rem;
  padding-inline: .625rem;
}
</style>
