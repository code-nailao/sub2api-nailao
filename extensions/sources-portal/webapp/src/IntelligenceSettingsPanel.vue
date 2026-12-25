<script setup lang="ts">
import UButton from '@nuxt/ui/components/Button.vue'
import IntelligencePlanForm from './IntelligencePlanForm.vue'
import { manualBlocked, type PlanFields } from './intelligence-plan'
import type { AdminMonitorPlan, Benchmark, MonitorSettings } from './intelligence-types'

const form = defineModel<PlanFields>({ required: true })
defineProps<{
  settings: MonitorSettings
  editing?: string
  deleting: string
  busy: boolean
  guarded: boolean
  editedPlan?: AdminMonitorPlan
  pending: (id: string, benchmark: Benchmark) => boolean
  saving: boolean
}>()
defineEmits<{
  changeVisibility: [event: Event]
  editPlan: [plan: AdminMonitorPlan]
  runNow: [plan: AdminMonitorPlan, benchmark: Benchmark, lookup: boolean]
  clearHistory: [plan: AdminMonitorPlan]
  deletePlan: [plan: AdminMonitorPlan]
  newPlan: []
  chooseGroup: []
  save: []
  syncLimits: []
}>()

const benchmarks = [
  { id: 'candy', label: '测糖果', lookup: '找回糖果请求' },
  { id: 'pelican', label: '测鹈鹕', lookup: '找回鹈鹕请求' },
  { id: 'creative', label: '自由发挥', lookup: '找回自由发挥请求' },
] as const

function keyStatusLabel(status: string) {
  switch (status) {
    case 'active': return '密钥可用'
    case 'expired': return '密钥已过期'
    case 'inactive': return '密钥已停用'
    case 'quota_exhausted': return '请核对密钥总额度'
    case 'key_unavailable': return '主站密钥不可用'
    default: return '密钥需检查'
  }
}
</script>

<template>
  <p class="settings-note">
    当前{{ settings.viewer_access === 'admin' ? '仅管理员可见' : '登录用户只读可见' }}。
    使用本站专用限额 Key 进行检测，按主站正常价格扣费。不会使用业务 Key 或自动补充余额。
  </p>
  <label class="settings-note">
    访问范围
    <select :value="settings.viewer_access" aria-label="访问范围" :disabled="busy || guarded" @change="$emit('changeVisibility', $event)">
      <option value="admin">仅管理员</option>
      <option value="authenticated">登录用户只读</option>
    </select>
  </label>
  <div class="plan-list">
    <div v-for="plan in settings.plans" :key="plan.id" class="plan-row" :class="{ 'is-editing': editing === plan.id }">
      <button class="plan-select" :disabled="busy" @click="$emit('editPlan', plan)">
        <strong>{{ plan.name }}</strong>
        <span>{{ plan.model || '型号未记录' }}</span>
        <span>
          {{ plan.visibility === 'authenticated' ? '登录用户可见' : '仅管理员可见' }} ·
          {{ plan.enabled && !guarded && !manualBlocked(plan) ? '自动检测中' : '已暂停' }} · {{ keyStatusLabel(plan.key_status) }}
          <template v-if="plan.limits_need_review"> · 限额待核对</template>
          <template v-else-if="plan.limits_resume_required"> · 限额已核对，待手动启用</template>
        </span>
      </button>
      <div>
        <template v-for="benchmark in benchmarks" :key="benchmark.id">
          <UButton
            v-if="pending(plan.id, benchmark.id)" variant="link" size="sm" class="text-button"
            :disabled="busy" @click="$emit('runNow', plan, benchmark.id, true)"
          >
            {{ benchmark.lookup }}
          </UButton>
          <UButton
            v-else variant="link" size="sm" class="text-button"
            :disabled="busy || guarded || manualBlocked(plan) || !settings.models?.includes(plan.model) ||
              (editing === plan.id && form.model !== plan.model)"
            @click="$emit('runNow', plan, benchmark.id, false)"
          >
            {{ benchmark.label }}
          </UButton>
        </template>
        <UButton variant="link" size="sm" class="text-button" :disabled="busy || guarded" @click="$emit('clearHistory', plan)">
          重置记录
        </UButton>
        <UButton
          color="error"
          variant="link"
          size="sm"
          class="text-button delete-plan-button"
          :aria-label="'删除检测分组 ' + plan.name"
          :disabled="busy || guarded || plan.limits_need_review"
          @click="$emit('deletePlan', plan)"
        >
          {{ deleting === plan.id ? '正在删除…' : '删除分组' }}
        </UButton>
      </div>
    </div>
    <UButton color="neutral" variant="outline" class="secondary-button" :disabled="busy || guarded" @click="$emit('newPlan')">
      ＋ 添加分组
    </UButton>
  </div>
  <p class="settings-note">
    私有测试先在主站配置账号的 URL 和 Key，并使用仅授权测试身份的专属分组。
    这里只选择分组，检测服务收到的是主站地址及专用限额 Key。
  </p>
  <p class="settings-note">
    <a href="/admin/accounts" target="_top">账号管理</a> · <a href="/admin/groups" target="_top">分组管理</a>
  </p>
  <div v-if="editedPlan?.limits_need_review" class="settings-note" role="status">
    <p>限额待核对，检测暂停。请先核对主站 Key 的每日限额和总额度。同步只读取主站限额，将用最新配置替换当前草稿。核对后仍保持暂停。</p>
    <UButton color="neutral" variant="outline" :disabled="busy || guarded" @click="$emit('syncLimits')">
      已核对主站，同步限额
    </UButton>
  </div>
  <p v-else-if="editedPlan?.limits_resume_required" class="settings-note" role="status">
    限额已核对，计划仍暂停。仅在需要恢复检测时，由创建计划的管理员单独勾选「启用自动检测」并保存。主站核验通过后才会恢复。
  </p>
  <IntelligencePlanForm
    v-model="form"
    :groups="settings.groups"
    :models="settings.models || []"
    :editing="Boolean(editing)"
    :saving="saving"
    :busy="busy || guarded || Boolean(editedPlan?.limits_need_review)"
    :edited-plan="editedPlan"
    @choose-group="$emit('chooseGroup')"
    @save="$emit('save')"
  >
    <template #key><slot name="key" /></template>
  </IntelligencePlanForm>
</template>
