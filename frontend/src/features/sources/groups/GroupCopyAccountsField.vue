<template>
  <div v-if="copyAccountsGroupOptions.length > 0">
    <div class="mb-1.5 flex items-center gap-1">
      <label class="text-sm font-medium text-gray-700 dark:text-gray-300">
        {{ t("admin.groups.copyAccounts.title") }}
      </label>
      <HelpTooltip :content="t(groupId ? 'admin.groups.copyAccounts.tooltipEdit' : 'admin.groups.copyAccounts.tooltip')" width-class="w-72">
        <template #trigger>
          <Icon
            name="questionCircle"
            size="sm"
            :stroke-width="2"
            class="cursor-help text-gray-400 transition-colors hover:text-primary-500 dark:text-gray-500 dark:hover:text-primary-400"
          />
        </template>
      </HelpTooltip>
    </div>
    <!-- 已选分组标签 -->
    <div
      v-if="selected.length > 0"
      class="flex flex-wrap gap-1.5 mb-2"
    >
      <span
        v-for="id in selected"
        :key="id"
        class="inline-flex max-w-full items-center gap-1 break-all rounded-full bg-primary-100 px-2.5 py-1 text-xs font-medium text-primary-700 dark:bg-primary-900/30 dark:text-primary-300"
      >
        {{
          copyAccountsGroupOptions.find((o) => o.value === id)
            ?.label || `#${id}`
        }}
        <button
          type="button"
          @click="selected = selected.filter(other => other !== id)"
          class="ml-0.5 text-primary-500 hover:text-primary-700 dark:hover:text-primary-200"
        >
          <Icon name="x" size="xs" />
        </button>
      </span>
    </div>
    <!-- 分组选择下拉 -->
    <select
      class="input"
      @change="selectGroup"
    >
      <option value="">
        {{ t("admin.groups.copyAccounts.selectPlaceholder") }}
      </option>
      <option
        v-for="opt in copyAccountsGroupOptions"
        :key="opt.value"
        :value="opt.value"
        :disabled="
          selected.includes(opt.value)
        "
      >
        {{ opt.label }}
      </option>
    </select>
    <p class="input-hint">{{ t(groupId ? 'admin.groups.copyAccounts.hintEdit' : 'admin.groups.copyAccounts.hint') }}</p>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import HelpTooltip from '@/components/common/HelpTooltip.vue'
import Icon from '@/components/icons/Icon.vue'
import { platformLabel } from '@/utils/platformColors'
import type { AdminGroup, GroupPlatform } from '@/types'

const props = defineProps<{ groups: AdminGroup[]; platform: GroupPlatform; groupId?: number }>()
const selected = defineModel<number[]>({ required: true })
const { t } = useI18n()

const copyAccountsGroupOptions = computed(() => props.groups
  .filter(group => group.id !== props.groupId && (group.account_count ?? 0) > 0 &&
    (props.platform === 'composite' || group.platform === props.platform))
  .map(group => {
    const platform = t('admin.groups.platforms.' + group.platform, platformLabel(group.platform))
    const count = t('admin.groups.accountsCount', { count: group.account_count })
    return { value: group.id, label: `${group.name} - ${platform} (${count})` }
  })
)

function selectGroup(event: Event) {
  const select = event.target as HTMLSelectElement
  const id = Number(select.value)
  if (id && !selected.value.includes(id)) selected.value = [...selected.value, id]
  select.value = ''
}
</script>
