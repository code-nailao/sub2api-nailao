<script setup lang="ts">
import { computed, onScopeDispose, ref, watchEffect } from 'vue'
import { usePreferredDark } from '@vueuse/core'
import UApp from '@nuxt/ui/components/App.vue'
import UButton from '@nuxt/ui/components/Button.vue'
import UBadge from '@nuxt/ui/components/Badge.vue'
import UIcon from '@nuxt/ui/components/Icon.vue'
import USkeleton from '@nuxt/ui/components/Skeleton.vue'
import zh from '@nuxt/ui/runtime/locale/zh_cn.js'
import { presets } from '../../extensions/sources-brand/presets'
import { resolveNeutral } from '../../extensions/sources-brand/neutrals'
import { resolvePalette, variablesFor } from '../../extensions/sources-brand/tokens.mjs'
import { consoleCornerSizes, DEFAULT_CONSOLE_CORNER_RADIUS, MAX_CONSOLE_CORNER_RADIUS } from '@/features/sources/console/cornerRadius'
import MetricGrid from '@/features/sources/console/metrics/MetricGrid.vue'
import MetricCell from '@/features/sources/console/metrics/MetricCell.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import DataTable from '@/components/common/DataTable.vue'
import EmptyState from '@/components/common/EmptyState.vue'
import Input from '@/components/common/Input.vue'
import SearchInput from '@/components/common/SearchInput.vue'
import Select from '@/components/common/Select.vue'
import Toggle from '@/components/common/Toggle.vue'
import './gallery.css'

const names = { sources: 'Sources 默认', vercel: 'Vercel 极简黑白', openrouter: 'OpenRouter 蓝', graphite: '石墨灰', warm: '暖灰白' }
const modes = [
  { key: 'light', label: '浅色', icon: 'i-lucide-sun' },
  { key: 'dark', label: '深色', icon: 'i-lucide-moon' },
  { key: 'system', label: '系统', icon: 'i-lucide-monitor' },
] as const
const mode = ref<typeof modes[number]['key']>('system')
const systemDark = usePreferredDark()
const dark = computed(() => mode.value === 'system' ? systemDark.value : mode.value === 'dark')
const preset = ref<typeof presets[number]>(presets[0])
const radius = ref(DEFAULT_CONSOLE_CORNER_RADIUS)
const sizes = computed(() => consoleCornerSizes(radius.value))
const colors = computed(() => resolvePalette(preset.value.color).colors)
const query = ref('')
const category = ref('全部')
const newName = ref('')
const enabled = ref(true)
const placement = ref<'center' | 'right'>('center')
const open = ref(false)
const loading = ref(false)
const notice = ref('')
let delayed: ReturnType<typeof setTimeout>
onScopeDispose(() => clearTimeout(delayed))

// Lab controls deliberately write neither account nor browser preferences.
watchEffect(() => {
  const root = document.documentElement
  const { color, neutral } = preset.value
  root.classList.toggle('dark', dark.value)
  root.dataset.themeColor = color
  root.dataset.themeNeutral = resolveNeutral(neutral, color)
  for (const [name, value] of Object.entries(variablesFor(color))) root.style.setProperty(name, value)
  for (const [key, value] of Object.entries(sizes.value)) {
    document.body.style.setProperty(`--console-radius-${key}`, `${value}px`)
  }
})
const columns = [
  { key: 'name', label: '组件', sortable: true },
  { key: 'category', label: '分类', sortable: true },
  { key: 'state', label: '状态' },
  { key: 'actions', label: '操作' },
]
const rows = [
  { name: '弹窗', category: '反馈', state: '可交互', icon: 'i-lucide-panels-top-left', action: '打开弹窗', run: () => show('center') },
  { name: '侧边抽屉', category: '反馈', state: '可交互', icon: 'i-lucide-panel-right', action: '打开抽屉', run: () => show('right') },
  { name: '骨架屏', category: '数据', state: '加载中', icon: 'i-lucide-loader', action: '模拟加载', run: reload },
  { name: '空状态', category: '数据', state: '无数据', icon: 'i-lucide-inbox', action: '查看空状态', run: () => { query.value = '无匹配项' } },
]
const groups = ['全部', '反馈', '数据'].map(value => ({ label: value === '全部' ? '全部分类' : value, value }))
const visible = computed(() => rows.filter(r => r.name.includes(query.value.trim()) && (category.value === '全部' || r.category === category.value)))
function show(value: typeof placement.value) {
  placement.value = value
  newName.value = names[preset.value.key]
  open.value = true
}
function reload() {
  loading.value = true
  clearTimeout(delayed)
  delayed = setTimeout(() => { loading.value = false }, 1400)
}
function reset() {
  preset.value = presets[0]
  mode.value = 'system'
  radius.value = DEFAULT_CONSOLE_CORNER_RADIUS
  query.value = notice.value = ''
  category.value = '全部'
  enabled.value = true
}
function confirm() {
  notice.value = `已预览「${newName.value.trim()}」 · ${enabled.value ? '开启' : '关闭'}`
  open.value = false
}
</script>

<template>
  <UApp :locale="zh" :toaster="null">
    <div class="sources-console lab">
      <div class="lab-top">
        <div class="lab-inner">
          <div class="lab-brand"><UIcon name="i-lucide-layers" class="size-5" /> Sources UI <UBadge color="neutral" variant="subtle">2.0</UBadge></div>
          <div class="mode-picker" role="group" aria-label="明暗模式">
            <button v-for="item in modes" :key="item.key" :aria-label="item.label" :aria-pressed="item.key === mode" @click="mode = item.key">
              <UIcon :name="item.icon" class="size-4" /><span>{{ item.label }}</span>
            </button>
          </div>
        </div>
      </div>

      <div class="lab-inner lab-body">
        <aside>
          <div class="lab-heading">
            <h1>主题与组件</h1>
            <UButton color="neutral" variant="ghost" size="sm" icon="i-lucide-rotate-ccw" @click="reset">重置</UButton>
          </div>
          <p>仅在此页面预览，不修改站点设置。</p>
          <fieldset>
            <legend>主题预设</legend>
            <label v-for="item in presets" :key="item.key" class="preset console-sample" :data-mode="dark ? 'dark' : 'light'"
              :data-neutral="resolveNeutral(item.neutral, item.color)" :style="{ '--swatch': resolvePalette(item.color).colors[500] }">
              <input v-model="preset" type="radio" :value="item" name="preset" class="sr-only" />
              <span class="swatch" aria-hidden="true"><i /></span>
              {{ names[item.key] }}
              <UIcon v-if="item.key === preset.key" name="i-lucide-check" class="ml-auto size-4" />
            </label>
          </fieldset>
          <div class="radius-field">
            <label for="radius">卡片圆角 <output for="radius">{{ radius }} px</output></label>
            <input id="radius" v-model.number="radius" type="range" min="0" :max="MAX_CONSOLE_CORNER_RADIUS" />
          </div>
        </aside>
        <main>
          <section class="lab-panel">
            <div class="lab-heading"><h2>{{ names[preset.key] }}</h2><code>{{ colors[500] }}</code></div>
            <div class="lab-scale">
              <div v-for="(hex, key) in colors" :key="key" :title="hex"><div :style="{ backgroundColor: hex }" />{{ key }}</div>
            </div>
          </section>
          <MetricGrid :columns="3" :loading="loading">
            <MetricCell label="正文" value="14 px" icon="document"><template #detail>默认字号</template></MetricCell>
            <MetricCell label="控件高度" value="36 px" icon="grid"><template #detail>标准按钮</template></MetricCell>
            <MetricCell label="控件圆角" :value="sizes.control + ' px'" icon="cog"><template #detail>随站点设置调整</template></MetricCell>
          </MetricGrid>
          <section class="lab-panel catalog">
            <div class="lab-heading">
              <h2>交互预览</h2>
              <UButton icon="i-lucide-plus" @click="show('center')">新建示例</UButton>
            </div>
            <div class="lab-filters">
              <SearchInput v-model="query" placeholder="搜索组件" />
              <Select v-model="category" :options="groups" aria-label="筛选分类" />
              <UButton variant="outline" color="neutral" icon="i-lucide-refresh-cw" :loading="loading" aria-label="刷新" @click="reload" />
            </div>
            <div v-if="loading" class="lab-loading" aria-label="加载中" role="status">
              <USkeleton v-for="i in 4" :key="i" class="h-9 w-full" />
            </div>
            <DataTable v-else :columns="columns" :data="visible" row-key="name" :sticky-first-column="false" :sticky-actions-column="false">
              <template #cell-name="{ row }">
                <span class="inline-flex items-center gap-2.5 font-medium"><UIcon :name="row.icon" class="size-4 text-muted" />{{ row.name }}</span>
              </template>
              <template #cell-state="{ row }">
                <UBadge :color="row.category === '反馈' ? 'success' : row.state === '加载中' ? 'warning' : 'neutral'" variant="soft">{{ row.state }}</UBadge>
              </template>
              <template #cell-actions="{ row }">
                <UButton size="sm" variant="ghost" color="primary" trailing-icon="i-lucide-arrow-up-right" @click="row.run()">{{ row.action }}</UButton>
              </template>
              <template #empty>
                <EmptyState title="未找到匹配的组件" action-text="清除筛选" @action="query = ''; category = '全部'" />
              </template>
            </DataTable>
            <p v-if="notice" role="status" class="lab-note">{{ notice }}</p>
          </section>
        </main>
      </div>
      <BaseDialog :show="open" :placement="placement" width="narrow" title="预览表单" @close="open = false">
        <form id="sample" class="grid gap-5" @submit.prevent="confirm">
          <Input v-model="newName" label="示例名称" required maxlength="48" />
          <label class="lab-heading !text-sm text-default">允许个性化 <Toggle v-model="enabled" aria-label="允许个性化" /></label>
        </form>
        <template #footer>
          <UButton color="neutral" variant="outline" @click="open = false">取消</UButton>
          <UButton form="sample" type="submit" :disabled="!newName.trim()">确认</UButton>
        </template>
      </BaseDialog>
    </div>
  </UApp>
</template>
