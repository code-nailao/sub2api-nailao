<script setup lang="ts">
import UButton from '@nuxt/ui/components/Button.vue'
import IntelligencePlanForm, { type PlanFields } from './IntelligencePlanForm.vue'
import type { AdminMonitorPlan, Benchmark, MonitorSettings } from './intelligence-types'

const form = defineModel<PlanFields>({ required: true })
defineProps<{
  settings: MonitorSettings
  editing?: string
  deleting: string
  busy: boolean
  loading: boolean
  saving: boolean
}>()
defineEmits<{
  changeVisibility: [event: Event]
  editPlan: [plan: AdminMonitorPlan]
  runNow: [plan: AdminMonitorPlan, benchmark: Benchmark]
  clearHistory: [plan: AdminMonitorPlan]
  deletePlan: [plan: AdminMonitorPlan]
  newPlan: []
  chooseGroup: []
  save: []
}>()

const benchmarks = [
  { id: 'candy', label: '测糖果' },
  { id: 'pelican', label: '测鹈鹕' },
  { id: 'creative', label: '自由发挥' },
] as const

function keyStatusLabel(status: string) {
  switch (status) {
    case 'active': return '密钥可用'
    case 'expired': return '密钥已过期'
    case 'inactive': return '密钥已停用'
    case 'quota_exhausted': return '请核对密钥总额度'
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
    <select :value="settings.viewer_access" aria-label="访问范围" :disabled="busy" @change="$emit('changeVisibility', $event)">
      <option value="admin">仅管理员</option>
      <option value="authenticated">登录用户只读</option>
    </select>
  </label>
  <div class="plan-list">
    <div v-for="plan in settings.plans" :key="plan.id" class="plan-row" :class="{ 'is-editing': editing === plan.id }">
      <button class="plan-select" :disabled="loading || saving" @click="$emit('editPlan', plan)">
        <strong>{{ plan.name }}</strong>
        <span>
          {{ plan.visibility === 'authenticated' ? '登录用户可见' : '仅管理员可见' }} ·
          {{ plan.enabled ? '自动检测中' : '已暂停' }} · {{ keyStatusLabel(plan.key_status) }}
        </span>
      </button>
      <div>
        <UButton
          v-for="benchmark in benchmarks"
          :key="benchmark.id"
          variant="link"
          size="sm"
          class="text-button"
          :disabled="busy"
          @click="$emit('runNow', plan, benchmark.id)"
        >
          {{ benchmark.label }}
        </UButton>
        <UButton variant="link" size="sm" class="text-button" :disabled="busy" @click="$emit('clearHistory', plan)">
          重置记录
        </UButton>
        <UButton
          color="error"
          variant="link"
          size="sm"
          class="text-button delete-plan-button"
          :aria-label="'删除检测分组 ' + plan.name"
          :disabled="busy"
          @click="$emit('deletePlan', plan)"
        >
          {{ deleting === plan.id ? '正在删除…' : '删除分组' }}
        </UButton>
      </div>
    </div>
    <UButton color="neutral" variant="outline" class="secondary-button" :disabled="loading || saving" @click="$emit('newPlan')">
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
  <IntelligencePlanForm
    v-model="form"
    :groups="settings.groups"
    :editing="Boolean(editing)"
    :saving="saving"
    :busy="busy"
    @choose-group="$emit('chooseGroup')"
    @save="$emit('save')"
  >
    <template #key><slot name="key" /></template>
  </IntelligencePlanForm>
</template>
