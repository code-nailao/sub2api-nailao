<script setup lang="ts">
import { computed } from 'vue'
import UButton from '@nuxt/ui/components/Button.vue'
import UInput from '@nuxt/ui/components/Input.vue'
import type { AdminMonitorPlan, MonitorSettings } from './intelligence-types'
import type { PlanFields } from './intelligence-plan'

const form = defineModel<PlanFields>({ required: true })
const props = defineProps<{
  groups: MonitorSettings['groups']
  models: string[]
  editing: boolean
  editedPlan?: AdminMonitorPlan
  saving: boolean
  busy: boolean
}>()
defineEmits<{ chooseGroup: []; save: [] }>()
const missingKey = computed(() => props.editedPlan?.key_status === 'key_unavailable')
const held = computed(() => Boolean(props.editedPlan?.limits_resume_required || missingKey.value))
const metadataChanged = computed(() => props.editedPlan && (props.editedPlan.model !== form.value.model ||
  props.editedPlan.visibility !== form.value.visibility))
const metadataLocked = computed(() => props.busy || (held.value && form.value.enabled))
const fieldsLocked = computed(() => props.busy || held.value)
</script>

<template>
  <form class="monitor-form" @submit.prevent="$emit('save')">
    <h4>{{ editing ? '编辑检测计划' : '新建检测计划' }}</h4>
    <label>
      主站分组
      <select v-model="form.group_id" aria-label="主站分组" :disabled="editing || busy" @change="$emit('chooseGroup')">
        <option v-for="group in groups" :key="group.id" :value="group.id">
          {{ group.name }}{{ group.is_exclusive ? ' · 专属' : '' }}
        </option>
      </select>
    </label>
    <label>
      展示名称
      <UInput v-model="form.name" aria-label="展示名称" maxlength="60" :disabled="fieldsLocked" required />
    </label>
    <label>
      本组可见范围
      <select v-model="form.visibility" aria-label="本组可见范围" :disabled="metadataLocked">
        <option value="admin">仅管理员（私有测试）</option>
        <option value="authenticated">登录用户只读</option>
      </select>
    </label>
    <div class="form-grid model-fields">
      <label>
        检测模型
        <select v-model="form.model" aria-label="模型" :disabled="metadataLocked || !models.length" required>
          <option v-if="!models.includes(form.model)" :value="form.model" disabled>
            {{ form.model || '请选择模型' }}{{ form.model ? '（不可用）' : '' }}
          </option>
          <option v-for="model in models" :key="model" :value="model">{{ model }}</option>
        </select>
      </label>
      <label>
        推理强度
        <select v-model="form.reasoning_effort" :disabled="fieldsLocked">
          <option value="low">low</option>
          <option value="medium">medium</option>
          <option value="high">high</option>
        </select>
      </label>
    </div>
    <p v-if="!models.length" class="form-error" role="alert">未获取到模型选项，请刷新页面后重试。</p>
    <p v-else class="field-help">保存后，手动和定时检测都使用所选模型。请先确认分组支持该模型，检测失败不会自动换用其他型号。</p>
    <div class="form-grid">
      <label>
        糖果间隔（{{ form.seconds ? '秒' : '分钟' }}）
        <UInput v-model="form.candy_interval" type="number" min="0" :max="form.seconds ? 86400 : 1440" step="1" :disabled="fieldsLocked" required />
      </label>
      <label>
        绘图间隔（{{ form.seconds ? '秒' : '分钟' }}）
        <UInput v-model="form.pelican_interval" type="number" min="0" :max="form.seconds ? 86400 : 1440" step="1" :disabled="fieldsLocked" required />
      </label>
    </div>
    <p class="field-help">{{ form.seconds ? '间隔至少 60 秒。' : '' }}填 0 可关闭该项。结果不明不会自动重发。</p>
    <div class="form-grid">
      <label>
        滚动 24 小时限额
        <UInput v-model="form.daily_limit" type="number" :min="form.preciseLimits ? 0 : 0.01"
          :step="form.preciseLimits ? 'any' : '0.01'" :disabled="fieldsLocked" required />
      </label>
      <label>
        累计总额度
        <UInput v-model="form.quota" type="number" min="0" :step="form.preciseLimits ? 'any' : '0.01'" :disabled="fieldsLocked" required />
      </label>
    </div>
    <p class="field-help">限额按主站余额计算，与采购成本无关。累计总额度填 0 表示不限，每日限额须大于 0。调整限额不会重置已用额度。</p>
    <slot name="key" />
    <label class="checkbox-label">
      <input v-model="form.creative_every_five" type="checkbox" :disabled="fieldsLocked">
      每 5 次绘图穿插 1 次自由发挥
    </label>
    <p class="field-help">按 4 次鹈鹕＋1 次自由发挥循环，手动测试不占轮次。</p>
    <label class="checkbox-label">
      <input v-model="form.enabled" type="checkbox" :disabled="busy || missingKey || (held && metadataChanged)">
      启用自动检测
    </label>
    <p class="field-help">检测由外部检测服务执行，仅向其提供本站专用限额 Key。后台保存结果。</p>
    <UButton type="submit" class="primary-button" :disabled="saving || busy || !form.group_id || !models.includes(form.model) ||
      (held && !metadataChanged && !form.enabled)">
      {{ saving ? '正在保存…' : editing ? '保存配置' : '创建专用 Key 并保存' }}
    </UButton>
  </form>
</template>
