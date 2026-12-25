<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, shallowRef } from 'vue'
import UBadge from '@nuxt/ui/components/Badge.vue'
import UButton from '@nuxt/ui/components/Button.vue'
import './intelligence-controls.css'
import { palettes, type ThemeColor } from '../../../sources-brand/tokens.mjs'
import type { ColorMode } from '../../../sources-brand/appearance'
import { embedded, intelligenceAppearance } from './intelligence-appearance'
import { guardMessage, MonitorError, monitorRead, monitorRequest } from './intelligence-api'
import { hasLimitState, manualBlocked, planFields, planPayload, reconciledLimits } from './intelligence-plan'
import type { AdminMonitorPlan, Benchmark, MonitorData, MonitorOrder, MonitorResult, MonitorRun, MonitorSettings } from './intelligence-types'
import IntelligenceArtwork from './IntelligenceArtwork.vue'
import { createResultCache } from './intelligence-results'

const look = intelligenceAppearance()
const appearanceState = look.state
const appearanceOpen = ref(false), data = ref<MonitorData>(), error = ref(''), refreshing = ref(false)
const drawingFilter = ref('all'), modelFilter = ref('*')
const group = ref('all'), filter = ref('all'), notice = ref(''), now = ref(Date.now())
const settings = ref<MonitorSettings>(), settingsOpen = ref(false), formError = ref('')
// A guard applies across both dialogs. Closing the drawer or receiving an
// earlier snapshot cannot undo it, even if that response arrives last.
const guarded = ref(false)
let guardGeneration = 0
const order = ref<MonitorOrder>(), orderOpen = ref(false), orderLoading = ref(false), orderSaving = ref(false), orderError = ref(''), orderNotice = ref('')
const orderDragging = ref(false)
const OrderList = shallowRef<typeof import('./IntelligenceOrderList.vue')['default']>()
const SettingsPanel = shallowRef<typeof import('./IntelligenceSettingsPanel.vue')['default']>()
let settingsLoadSequence = 0
const savedOrder = ref<string[]>([]), orderDialog = ref<HTMLDialogElement>()
type SettingsAction = 'load' | 'visibility' | 'clear' | 'delete' | 'save' | 'sync' | 'run' | 'lookup'
const action = ref<SettingsAction>()
const editing = ref<string>(), savedModel = ref(''), deleting = ref(''), settingsNotice = ref('')
const editedPlan = computed(() => settings.value?.plans.find(p => p.id === editing.value))
const selected = ref<MonitorRun>(), result = ref<MonitorResult>(), resultError = ref(''), resultLoading = ref(false)
const view = ref<'fit' | 'actual'>('fit'), artRatio = ref(4 / 3)
const detail = ref<HTMLDialogElement>(), method = ref<HTMLDialogElement>(), settingsDialog = ref<HTMLDialogElement>()
const tooltip = ref<{ run: MonitorRun; x: number; y: number }>()
const form = ref(planFields())
const resultCache = createResultCache(id => monitorRead<MonitorResult>('/runs/'+id))
const pageVisible = ref(!document.hidden), methodOpen = ref(false), lastChecked = ref('')
const previewsSuspended = computed(() => !pageVisible.value || Boolean(selected.value) || settingsOpen.value || orderOpen.value || methodOpen.value)
let displaySignature = ''
const pendingManual = reactive(new Map<string, string>())
const blankDrawings = new Set<string>()
let epoch = 0, readSequence = 0, orderLoadSequence = 0, orderGeneration = 0, pollTimer: ReturnType<typeof setTimeout>, clockTimer: ReturnType<typeof setInterval>, loadBusy = false
const plans = computed(() => data.value?.plans || [])
const recordModels = computed(() => Array.from(new Set([
  ...plans.value.map(p => p.model), ...(data.value?.runs || []).map(r => r.model)
])).sort())
const cards = computed(() => {
  const byPlan = new Map<string, MonitorRun[]>()
  for (const run of data.value?.runs || []) {
    if (!byPlan.has(run.plan_id)) byPlan.set(run.plan_id, [])
    byPlan.get(run.plan_id)!.push(run)
  }
  return plans.value.flatMap(plan => {
    const model = modelFilter.value === '*' ? plan.model : modelFilter.value
    const historical = model !== plan.model
    const rows = (byPlan.get(plan.id) || []).filter(run => run.model === model)
    if (historical && !rows.length) return []
    const candy = rows.filter(run => run.benchmark === 'candy').slice(-60)
    const drawings = rows.filter(run => run.benchmark !== 'candy').slice(-20).reverse()
    return [{
      ...plan, model, historical, drawings, stats: stats(candy),
      bars: [...Array(60 - candy.length).fill(undefined), ...candy] as Array<MonitorRun | undefined>,
    }]
  })
})
const galleries = computed(() => cards.value.filter(p => group.value === 'all' || p.id === group.value))
// Keep the revision the user actually edited, even if another settings read completes.
const originalPlan = ref<AdminMonitorPlan>()
const orderChanged = computed(() => Boolean(order.value && order.value.plans.some((p, i) => p.id !== savedOrder.value[i])))
const selectedSiblings = computed(() => {
  const current = selected.value
  if (!current) return []
  return (data.value?.runs || []).filter(run => {
    if (run.plan_id !== current.plan_id || run.model !== current.model) return false
    return current.benchmark === 'candy' ? run.benchmark === 'candy' : run.benchmark !== 'candy' && matchesDrawing(run)
  }).reverse()
})
const selectedIndex = computed(() => selectedSiblings.value.findIndex(r => r.id === selected.value?.id))
const selectedFailure = computed(() => data.value?.can_manage && selected.value ? failureMessage(selected.value) : '')

function failureMessage(run: MonitorRun) {
  if (run.error_code === 'model_mismatch') return '检测服务返回的型号与请求不一致，本轮结果待核验，系统不会重发。'
  if (run.status === 'unknown') return '本轮结果待核验，系统不会重发这条请求。'
  if (run.status !== 'failed') return ''
  switch (run.error_code) {
    case 'unsupported_model': return '本轮型号不在可选范围内，未提交检测。请重新选择型号。'
    case 'model_unavailable': return '检测服务报告该型号不可用。请核对分组支持的模型，系统不会自动切换型号。'
    case 'test_access_denied': return '检测请求被拒绝。请核对检测服务权限及分组对该型号的访问权限。'
    case 'key_expired': return '主站检测密钥已过期。请在主站检查有效期后重新启用计划。'
    case 'key_disabled': return '主站检测密钥已停用。请在主站核对密钥状态后重新启用计划。'
    case 'key_unavailable': return '请在主站核对检测密钥是否仍然可用。'
    case 'key_total_limit': return '主站检测密钥总额度已用完。请核对总额度后重新启用计划。'
    case 'key_period_limit': return '主站检测密钥已达到周期额度。自动检测会等到额度窗口重置。'
    case 'key_unreadable': return '无法读取保存的检测密钥。请重新核对并保存检测配置。'
    case 'test_service_busy': return '检测服务暂时繁忙。若已启用自动检测，后续会按计划继续。'
    default: return '本轮检测失败。若已启用自动检测，后续会按计划继续。'
  }
}

function displayedRun(run: MonitorRun): MonitorRun {
  if (run.benchmark === 'candy' || run.status !== 'succeeded') return run
  if (!run.has_html || !run.has_result || blankDrawings.has(run.id)) {
    return { ...run, has_html: false, verdict: 'unknown' }
  }
  // A historic HTML flag alone does not establish that a drawing was graded.
  if (run.model !== 'gpt-6-astra' && (run.verdict === 'normal' || run.verdict === 'degraded')) {
    return { ...run, verdict: 'reference' }
  }
  return run
}

function active(run: MonitorRun) { return ['queued', 'submitting', 'running'].includes(run.status) }
function stats(rows: MonitorRun[]) {
  const correct = rows.filter(r => r.verdict === 'passed').length, wrong = rows.filter(r => r.verdict === 'incorrect').length
  return { pass: correct+wrong ? (correct/(correct+wrong)*100).toFixed(1) : '—', valid: correct+wrong, completed: rows.filter(r => !active(r)).length, pending: rows.filter(active).length, failed: rows.filter(r => !active(r) && !['passed','incorrect'].includes(r.verdict)).length, latest: rows.filter(r => !active(r)).at(-1), first: rows[0], last: rows.at(-1) }
}
function status(run?: MonitorRun) {
  if (!run) return 'empty'
  if (active(run)) return 'running'
  if (run.verdict === 'passed') return 'passed'
  if (run.verdict === 'incorrect') return 'incorrect'
  return 'error'
}
function verdict(run: MonitorRun) {
  if (run.status === 'queued') return '排队中'
  if (active(run)) return run.phase === 'classifying' ? '评估中' : '测试中'
  if (run.status === 'succeeded' && run.verdict === 'unknown' && run.benchmark !== 'candy') return '无法判定'
  return ({ passed:'答对', incorrect:'答错', normal:'本次正常', degraded:'本次需关注', reference:'仅供参考', unknown:'失败 / 未知' } as Record<string,string>)[run.verdict] || '失败 / 未知'
}
function duration(run?: MonitorRun) {
  const ms = run?.duration_ms
  return ms === undefined ? { value:'—', unit:'' } : ms >= 1000 ? { value:(ms/1000).toFixed(1), unit:'秒' } : { value:String(ms), unit:'ms' }
}
function stamp(value?: string, short = false) {
  if (!value || value.startsWith('0001')) return '—'
  const d = new Date(value)
  return d.toLocaleString('zh-CN', { month:'2-digit',day:'2-digit',hour:'2-digit',minute:'2-digit',hour12:false, ...(short?{}:{year:'numeric'}) })
}
function ago(value?: string) {
  if (!value) return '暂无记录'
  const minutes = Math.max(0,Math.floor((now.value-new Date(value).getTime())/60000))
  return minutes < 1 ? '刚刚更新' : minutes < 60 ? '最近更新 '+minutes+' 分钟前' : '最近更新 '+Math.floor(minutes/60)+' 小时前'
}
function interval(seconds: number) {
  if (!seconds) return '未启用'
  return seconds % 60 ? '每 '+seconds+' 秒一次' : '每 '+(seconds/60)+' 分钟一次'
}
function drawingLabel(kind?:string){return kind==='creative'?'自由发挥':'鹈鹕'}
function matchesDrawing(run: MonitorRun) {
  if (drawingFilter.value !== 'all' && run.benchmark !== drawingFilter.value) return false
  if (filter.value === 'all') return true
  if (filter.value === 'failed') return run.status === 'failed' || run.status === 'unknown'
  return run.status === 'succeeded' && run.verdict === filter.value
}
function works(plan: { drawings: MonitorRun[] }) {
  return plan.drawings.filter(matchesDrawing)
}
function resetRecordGroup() {
  group.value = 'all'
  tooltip.value = undefined
}
function showTooltip(event: MouseEvent | FocusEvent, run?: MonitorRun) {
  if (!run || !data.value) return
  const rect = (event.currentTarget as HTMLElement).getBoundingClientRect()
  tooltip.value = { run, x:Math.max(12,Math.min(innerWidth-240,rect.left-90)), y:Math.max(8,rect.top-115) }
}
async function refresh(manual = false, afterSave = false) {
  if (loadBusy && !afterSave) return
  loadBusy=true; refreshing.value=true
  const sequence = ++readSequence
  const current=epoch, currentOrder=orderGeneration, guardAtStart=guardGeneration
  try {
    const snapshot=await monitorRead<MonitorData>()
    if (current!==epoch||currentOrder!==orderGeneration||sequence!==readSequence) return
    const demoted = data.value?.can_manage && !snapshot.can_manage
    if (!acceptGuardState(snapshot.model_guard, guardAtStart) && !demoted) return
    if (demoted) clearPrivateData()
    const value = { ...snapshot, runs: snapshot.runs.map(displayedRun) }
    lastChecked.value=value.server_time
    const signature=JSON.stringify([value.plans,value.runs,value.viewer_access,value.can_manage,value.model_guard])
    if(signature!==displaySignature){
      data.value=value;displaySignature=signature
      if (modelFilter.value !== '*' && !recordModels.value.includes(modelFilter.value)) modelFilter.value = '*'
      if (group.value !== 'all' && !cards.value.some(p => p.id === group.value)) resetRecordGroup()
      tooltip.value = undefined
    }
    error.value=''
    if(selected.value){
      const fresh=data.value?.runs.find(r=>r.id===selected.value?.id)
      if(fresh){selected.value=fresh;if(fresh.has_result&&!result.value&&!resultLoading.value)void loadSelectedResult(fresh)}
      else closeRun()
    }
    const retained=new Set(value.runs.map(r=>r.id))
    for (const id of blankDrawings) if (!retained.has(id)) blankDrawings.delete(id)
    resultCache.retain(retained)
    if(manual) notice.value='检测记录已更新，不会额外发起测试。'
  } catch(e) {
    if(current!==epoch || sequence!==readSequence) return
    if (e instanceof MonitorError && e.code === 'model_guard_active') enterGuard()
    error.value=e instanceof Error?e.message:'检测记录暂不可用'
    if(e instanceof MonitorError && (e.status===401||e.status===403||e.code==='model_refresh_required')) clearPrivateData()
  } finally {
    if (sequence === readSequence) { refreshing.value=false;loadBusy=false;armPolling() }
  }
}
function resetSettings() {
  settingsLoadSequence++
  settingsOpen.value = false
  action.value = settings.value = originalPlan.value = editing.value = undefined
  deleting.value = settingsNotice.value = savedModel.value = formError.value = ''
  form.value = planFields()
}
function onSettingsClose() {
  // The drawer shows the configured switch. Recheck the effective state
  // before displaying an apparently enabled plan after a limit conflict.
  const checkHold = settings.value?.plans.some(p => (p.limits_need_review || p.limits_resume_required || p.key_status === 'key_unavailable') &&
    data.value?.plans.some(summary => summary.id === p.id && summary.enabled))
  resetSettings()
  if (checkHold) void refresh(false, true)
}
function clearPrivateData() {
  epoch++
  clearTimeout(pollTimer)
  loadBusy = refreshing.value = false
  displaySignature = lastChecked.value = notice.value = ''
  data.value = tooltip.value = undefined
  modelFilter.value = '*'
  group.value = drawingFilter.value = filter.value = 'all'
  resultCache.clear()
  blankDrawings.clear()
  closeRun()
  if (settingsDialog.value?.open) settingsDialog.value.close()
  resetSettings()
  orderLoadSequence++
  if (orderDialog.value?.open) orderDialog.value.close()
  orderOpen.value = orderDragging.value = orderLoading.value = orderSaving.value = false
  order.value = undefined
  savedOrder.value = []
  orderError.value = orderNotice.value = ''
}
function handleManagementError(e: unknown) {
  if (!(e instanceof MonitorError)) return false
  if (e.status === 401) { locked(); return true }
  if (e.code === 'admin_required') {
    clearPrivateData()
    notice.value = e.message
    void refresh(false, true)
    return true
  }
  if (e.code === 'model_guard_active') enterGuard()
  return false
}
function enterGuard() {
  guardGeneration++
  guarded.value = true
  orderDragging.value = false
  // A hanging pre-guard read must not block the next visibility check or poll.
  if (loadBusy) {
    loadBusy = refreshing.value = false
    armPolling()
  }
}
function acceptGuardState(active: boolean, atStart: number) {
  if (atStart !== guardGeneration) return false
  if (active === true) enterGuard()
  else if (active === false && guarded.value) {
    guarded.value = false
    if (orderError.value === guardMessage) orderError.value = ''
    if (formError.value === guardMessage) formError.value = ''
  }
  return true
}
// Show the native dialog immediately. Load only its controls in parallel with the read.
async function loadOrder() {
  if (!orderOpen.value || !data.value?.can_manage) return
  orderLoading.value = true
  orderError.value = orderNotice.value = ''
  const current = epoch, sequence = ++orderLoadSequence
  const isCurrent = () => current === epoch && sequence === orderLoadSequence &&
    orderOpen.value && orderDialog.value?.open && data.value?.can_manage
  try {
    const [value, list] = await Promise.all([
      monitorRequest<MonitorOrder>('/order'),
      import('./IntelligenceOrderList.vue').catch(() => { throw Error('排序组件加载失败，请重新载入。') }),
    ])
    if (!isCurrent()) return
    OrderList.value = list.default
    order.value = value
    savedOrder.value = value.plans.map(p => p.id)
  } catch (e) {
    if (isCurrent() && !handleManagementError(e)) orderError.value = e instanceof Error ? e.message : '顺序暂不可用'
  } finally {
    if (sequence === orderLoadSequence) orderLoading.value = false
  }
}
async function openOrder() {
  if (!data.value?.can_manage || guarded.value || orderOpen.value) return
  order.value = undefined
  orderOpen.value = true
  await nextTick()
  if (!orderOpen.value || !data.value?.can_manage) return
  if (!orderDialog.value?.open) orderDialog.value?.showModal()
  await loadOrder()
}
function cancelOrder(event?:Event) {
  if(orderSaving.value||orderDragging.value){event?.preventDefault();return}
  orderDialog.value?.close()
}
async function saveOrder() {
  if(!data.value?.can_manage||guarded.value||!order.value||!orderChanged.value||orderSaving.value||orderLoading.value||orderDragging.value)return
  orderSaving.value=true;orderError.value=''
  const current=epoch
  try {
    const out=await monitorRequest<{revision:number}>('/order','PUT',{revision:order.value.revision,plan_ids:order.value.plans.map(p=>p.id)})
    if(current!==epoch||!data.value?.can_manage)return
    orderGeneration++
    order.value.revision=out.revision;savedOrder.value=order.value.plans.map(p=>p.id)
    const positions=new Map(savedOrder.value.map((id,index)=>[id,index]))
    const arrange=<T extends {id:string}>(rows:T[])=>[...rows].sort((a,b)=>(positions.get(a.id)??positions.size)-(positions.get(b.id)??positions.size))
    data.value.plans=arrange(data.value.plans)
    orderDialog.value?.close();notice.value='显示顺序已保存。糖果测试和绘图测试已同步。'
    await refresh()
  } catch(e) {
    if (current === epoch && !handleManagementError(e)) {
      orderError.value = e instanceof MonitorError && e.code === 'settings_changed'
        ? '分组或顺序已更新，请点击「重新载入」后再调整。' : e instanceof Error ? e.message : '保存未完成，请重新载入核对。'
    }
  } finally { if (current === epoch) orderSaving.value=false }
}
function locked() { clearPrivateData();error.value='登录状态已变化，请从主站重新打开此页面。' }
async function readResult(run: MonitorRun) {
  const current = epoch
  try {
    const value = await resultCache.get(run.id)
    if (current === epoch && run.benchmark !== 'candy' && !value.html?.trim()) {
      blankDrawings.add(run.id)
      const index = data.value?.runs.findIndex(r => r.id === run.id) ?? -1
      if (data.value && index >= 0) {
        const row = displayedRun(data.value.runs[index])
        data.value.runs[index] = row
        if (selected.value?.id === run.id) selected.value = row
      }
    }
    return value
  } catch (e) {
    if (current === epoch && e instanceof MonitorError && (e.status === 401 || e.status === 403)) {
      clearPrivateData()
      error.value = e.message
    }
    throw e
  }
}
function armPolling(){
  clearTimeout(pollTimer)
  if(!pageVisible.value||!data.value)return
  const busy=data.value.runs.some(active)
  pollTimer=setTimeout(()=>void refresh(),busy?15000:60000)
}
function visibility(){
  pageVisible.value=!document.hidden
  if(pageVisible.value)void refresh();else clearTimeout(pollTimer)
}
// Only one management operation owns the drawer. Closing or losing permission
// invalidates its entire chain, including follow-up settings reads and notices.
type Current = () => boolean
async function withSettings(kind: SettingsAction, work: (current: Current) => Promise<void>, planID?: string) {
  if (action.value || !settingsOpen.value || !settingsDialog.value?.open || !data.value?.can_manage) return
  if (guarded.value && kind !== 'load' && kind !== 'lookup') return
  const session = epoch, sequence = ++settingsLoadSequence
  const current = () => session === epoch && sequence === settingsLoadSequence &&
    settingsOpen.value && Boolean(settingsDialog.value?.open && data.value?.can_manage)
  action.value = kind
  formError.value = settingsNotice.value = ''
  try {
    await work(current)
  } catch (e) {
    if (!current()) {
      if (session === epoch && e instanceof MonitorError && e.code === 'model_guard_active') enterGuard()
      return
    }
    if (handleManagementError(e)) return
    if (settings.value && e instanceof MonitorError && e.code === 'key_limits_need_review') {
      const plans = settings.value.plans.map(p => p.id === planID ? { ...p, limits_need_review: true } : p)
      settings.value = { ...settings.value, plans }
    }
    formError.value = e instanceof Error ? e.message : '操作结果待核对，请重新读取配置。'
    await nextTick()
    if (current()) settingsDialog.value?.querySelector('.form-error')?.scrollIntoView?.({ block: 'nearest' })
  } finally {
    if (current()) {
      action.value = undefined
      deleting.value = ''
    }
  }
}
async function rereadSettings(current: Current, verify?: (value: MonitorSettings) => void) {
  const guardAtStart = guardGeneration
  const value = await monitorRequest<MonitorSettings>('/settings')
  if (!current()) return
  applySettings(value, guardAtStart, verify)
  return value
}
function applySettings(value: MonitorSettings, guardAtStart: number, verify?: (value: MonitorSettings) => void) {
  if (!acceptGuardState(value.model_guard, guardAtStart)) throw new MonitorError(409, 'settings_changed')
  verify?.(value)
  settings.value = value
  for (const plan of value.plans) {
    for (const benchmark of ['candy', 'pelican', 'creative'] as const) {
      const key = intentKey(plan.id, benchmark)
      if (pendingManual.has(key)) continue
      try {
        const prior = sessionStorage.getItem(key)
        if (prior) pendingManual.set(key, prior)
      } catch { /* Storage can be disabled. Retain in-memory intents. */ }
    }
  }
}
function changeVisibility(event: Event) {
  const input = event.target as HTMLSelectElement
  const revision = settings.value?.revision
  if (revision === undefined) return
  return withSettings('visibility', async current => {
    try {
      await monitorRequest('/settings', 'PUT', { revision, viewer_access: input.value })
      if (!current()) return
      await rereadSettings(current)
      if (!current()) return
      await refresh(false, true)
      if (current()) notice.value = '访问范围已更新。'
    } finally {
      if (current()) input.value = settings.value?.viewer_access || 'admin'
    }
  })
}
function clearHistory(plan: AdminMonitorPlan) {
  if (guarded.value || action.value || !data.value?.can_manage) return
  const ids = data.value.runs.filter(r => r.plan_id === plan.id).map(r => r.id)
  if (!ids.length || !confirm('重置「'+plan.name+'」的历史记录？系统会先备份；当前任务继续执行，配置、密钥、额度、计费和绘图轮次均保留。')) return
  return withSettings('clear', async current => {
    const out = await monitorRequest<{removed_ids: string[]}>('/plans/'+plan.id+'/clear-history', 'POST', {
      revision: plan.revision, run_ids: ids,
    })
    if (!current()) return
    await rereadSettings(current)
    if (!current()) return
    await refresh(false, true)
    if (current()) notice.value = '已清理 '+out.removed_ids.length+' 条历史记录。'
  }, plan.id)
}
function deletePlan(plan: AdminMonitorPlan) {
  if (guarded.value || action.value || plan.limits_need_review || !data.value?.can_manage) return
  const message='删除检测分组「'+plan.name+'」？\n\n删除后将停止自动检测，并从糖果和绘图列表移除。主站业务分组、Key #'+(plan.key_id||'待核对')+' 和已用额度保留；历史按原保留规则处理，配置留存备份。\n\n如需停用专用 Key，请另到主站 API 密钥页操作。'
  if (!confirm(message)) return
  return withSettings('delete', async current => {
    deleting.value = plan.id
    try {
      await monitorRequest('/plans/'+plan.id, 'DELETE', {revision: plan.revision})
    } catch (e) {
      if (e instanceof MonitorError && e.code === 'test_in_progress') throw Error('该分组仍有未结束的检测，请先暂停自动检测，待现有任务结束后再删除。')
      throw e
    }
    if (!current()) return
    orderGeneration++;displaySignature=''
    if(settings.value)settings.value.plans=settings.value.plans.filter(p=>p.id!==plan.id)
    if(data.value){
      data.value.plans=data.value.plans.filter(p=>p.id!==plan.id)
      data.value.runs=data.value.runs.filter(r=>r.plan_id!==plan.id)
      resultCache.retain(new Set(data.value.runs.map(r=>r.id)))
    }
    order.value=undefined
    if(group.value===plan.id)group.value='all'
    if(selected.value?.plan_id===plan.id)closeRun()
    if(tooltip.value?.run.plan_id===plan.id)tooltip.value=undefined
    if(editing.value===plan.id)newPlan()
    settingsNotice.value = notice.value = '已删除检测分组「'+plan.name+'」。主站业务分组和专用 Key 保留。'
    await refresh(false, true)
  }, plan.id)
}

async function showRun(run: MonitorRun) {
  selected.value=run;result.value=undefined;resultError.value='';view.value='fit';artRatio.value=4/3;resultLoading.value=true
  await nextTick()
  if (selected.value?.id !== run.id) return
  if(!detail.value?.open) detail.value?.showModal()
  await loadSelectedResult(run)
}
async function loadSelectedResult(run:MonitorRun){
  if(!run.has_result || (run.benchmark !== 'candy' && !run.has_html)){resultLoading.value=false;return}
  resultLoading.value=true;resultError.value=''
  try { const value=await readResult(run);if(selected.value?.id===run.id) result.value=value }
  catch(e){if(selected.value?.id===run.id) resultError.value=e instanceof Error?e.message:'结果暂不可用'}
  finally{if(selected.value?.id===run.id) resultLoading.value=false}
}
function closeRun(){
  if (detail.value?.open) detail.value.close()
  selected.value = result.value = undefined
  resultLoading.value = false
  resultError.value = ''
}
function adjacent(step:number){const run=selectedSiblings.value[selectedIndex.value+step];if(run)void showRun(run)}
function scrollRail(event:MouseEvent,direction:number){
  const rail=(event.currentTarget as HTMLElement).closest('.gallery-group')?.querySelector('.art-rail')
  rail?.scrollBy({left:direction*rail.clientWidth*.8,behavior:'smooth'})
}
async function openSettings() {
  if (!data.value?.can_manage || settingsOpen.value) return
  settings.value = undefined
  savedModel.value = ''
  settingsOpen.value = true
  settingsNotice.value = ''
  await nextTick()
  if (!settingsOpen.value || !data.value?.can_manage) return
  if (!settingsDialog.value?.open) settingsDialog.value?.showModal()
  await loadSettings()
}
function loadSettings() {
  return withSettings('load', async current => {
    const guardAtStart = guardGeneration
    const [value, panel] = await Promise.all([
      monitorRequest<MonitorSettings>('/settings'),
      import('./IntelligenceSettingsPanel.vue').catch(() => { throw Error('检测设置组件加载失败，请重新载入。') }),
    ])
    if (!current()) return
    SettingsPanel.value = panel.default
    applySettings(value, guardAtStart)
    newPlan()
  })
}
function newPlan() {
  editing.value = originalPlan.value = undefined
  savedModel.value = formError.value = settingsNotice.value = ''
  const next = settings.value?.groups.find(g => !settings.value?.plans.some(p => p.group_id === g.id))
  form.value = { ...planFields(), group_id: next?.id || 0, model: settings.value?.default_model || '', name: next?.name || '' }
}
function chooseGroup(){
  form.value.name=settings.value?.groups.find(g=>g.id===Number(form.value.group_id))?.name||''
}
function editPlan(plan: AdminMonitorPlan) {
  editing.value = plan.id
  savedModel.value = formError.value = settingsNotice.value = ''
  originalPlan.value = plan
  form.value = planFields(plan)
}
async function saveAndConfirm(current: Current, body: ReturnType<typeof planPayload>, original?: AdminMonitorPlan) {
  const id = original?.id
  const saved = await monitorRequest<AdminMonitorPlan>('/plans'+(id ? '/'+id : ''), id ? 'PUT' : 'POST', body).catch(async e => {
    if (!original?.limits_resume_required || !body.enabled || !(e instanceof MonitorError) ||
        e.status !== 403 || e.code !== 'monitor_key_unavailable' || !current()) throw e
    // A refused resume can still persist a disabled plan. Only the next
    // revision of the same plan and key can confirm that the key is gone.
    form.value.enabled = false
    const refused = Error('自动检测未恢复。' + e.message)
    let disabled: AdminMonitorPlan | undefined
    try {
      await rereadSettings(current, value => {
        disabled = value.plans.find(p => p.id === id)
        if (disabled?.key_status !== 'key_unavailable' || !reconciledLimits(disabled, original)) throw refused
      })
    } catch (readError) {
      if (readError instanceof MonitorError && (readError.status === 401 || readError.code === 'admin_required' ||
          readError.code === 'model_guard_active')) throw readError
      throw refused
    }
    if (!current() || !disabled) throw refused
    editPlan(disabled)
    throw Error('自动检测未恢复。主站密钥已不存在，计划已停用，保留原限额记录。')
  })
  if (!current()) return
  if (original?.limits_need_review && !reconciledLimits(saved, original)) throw new MonitorError(409, 'key_limits_need_review')
  if (saved.model !== body.model) throw Error('保存返回的型号与选择不一致，请刷新页面核对，暂勿发起检测。')
  if (id && (saved.id !== id || !Number.isSafeInteger(saved.revision) || saved.revision <= body.revision ||
      ('model_only' in body && body.model_only && saved.revision !== body.revision + 1))) {
    throw new MonitorError(409, 'settings_changed')
  }
  const updated = await rereadSettings(current, value => {
    if (!original?.limits_need_review && !original?.limits_resume_required) return
    const checked = value.plans.find(p => p.id === id)
    if (original.limits_need_review && (!checked || !reconciledLimits(checked, original) || checked.key_status !== saved.key_status ||
        checked.daily_limit !== saved.daily_limit || checked.quota !== saved.quota)) {
      throw new MonitorError(409, 'key_limits_need_review')
    }
    if (original.limits_resume_required && body.enabled && [saved, checked].some(p =>
      !p || !hasLimitState(p) || !p.enabled || manualBlocked(p) || p.daily_limit !== original.daily_limit || p.quota !== original.quota)) {
      throw new MonitorError(409, 'settings_changed')
    }
  }).catch(e => {
    if (e instanceof MonitorError && e.status < 500) throw e
    throw Error('已收到保存回执，但暂时无法重新读取配置。请刷新页面核对。')
  })
  if (!updated || !current()) return
  const confirmed = updated.plans.find(p => p.id === saved.id)
  if (!confirmed || confirmed.revision !== saved.revision || confirmed.model !== saved.model) throw new MonitorError(409, 'settings_changed')
  if (confirmed.limits_need_review) throw new MonitorError(409, 'key_limits_need_review')
  editPlan(confirmed)
  return confirmed
}
function savePlan() {
  if (editedPlan.value?.limits_need_review) return
  const id = editing.value
  return withSettings('save', async current => {
    savedModel.value = ''
    if (!settings.value?.models?.includes(form.value.model)) throw new MonitorError(400, 'unsupported_model')
    const original = originalPlan.value
    if (id && (!original || !editedPlan.value || original.limits_need_review ||
        Boolean(editedPlan.value.limits_resume_required) !== Boolean(original.limits_resume_required))) {
      throw new MonitorError(409, 'settings_changed')
    }
    const confirmed = await saveAndConfirm(current, planPayload(form.value, original), original)
    if (!confirmed || !current()) return
    savedModel.value = confirmed.model
    modelFilter.value = '*'
    resetRecordGroup()
    await refresh(false, true)
    if (current()) notice.value = '检测配置已保存。'
  }, id)
}
function syncLimits() {
  const id = editing.value
  if (!id || !editedPlan.value?.limits_need_review) return
  return withSettings('sync', async current => {
    const latest = await rereadSettings(current, value => {
      const plan = value.plans.find(p => p.id === id)
      if (plan && !hasLimitState(plan)) throw new MonitorError(409, 'key_limits_need_review')
    })
    if (!latest || !current()) return
    if (guarded.value) throw new MonitorError(409, 'model_guard_active')
    const plan = latest.plans.find(p => p.id === id)
    if (!plan) throw new MonitorError(409, 'settings_changed')
    // Only the unchanged writable fields can request reconciliation.
    // Never merge draft edits into that operation or automatically reapply them.
    if (plan.limits_need_review) {
      const confirmed = await saveAndConfirm(current, planPayload(planFields(plan), plan), plan)
      if (!confirmed || !current()) return
      if (confirmed.key_status === 'key_unavailable') {
        settingsNotice.value = '主站密钥已不存在，计划已停用，保留原限额记录。不会自动删除计划或重建密钥。'
      }
    } else {
      editPlan(plan)
      settingsNotice.value = '计划状态已变化，已载入当前配置。请重新核对。'
    }
    await refresh(false, true)
  }, id)
}
function intentKey(id: string, benchmark: Benchmark) {
  return 'sources:intelligence-manual:'+id+':'+benchmark
}
function hasPending(id: string, benchmark: Benchmark) {
  return pendingManual.has(intentKey(id, benchmark))
}
function runNow(plan: AdminMonitorPlan, benchmark: Benchmark, lookup: boolean) {
  const key = intentKey(plan.id, benchmark)
  const prior = pendingManual.get(key)
  if (lookup !== Boolean(prior)) return
  if (!prior && (manualBlocked(plan) || !settings.value?.models?.includes(plan.model) ||
      (editing.value === plan.id && form.value.model !== plan.model))) return
  return withSettings(prior ? 'lookup' : 'run', async current => {
    const request_id = prior || crypto.randomUUID()
    pendingManual.set(key, request_id)
    try { sessionStorage.setItem(key, request_id) } catch { /* Retain the intent in memory. */ }
    const clearIntent = () => {
      if (pendingManual.get(key) !== request_id) return
      pendingManual.delete(key)
      try {
        if (sessionStorage.getItem(key) === request_id) sessionStorage.removeItem(key)
      } catch { /* The receipt remains valid without storage. */ }
    }
    let run: MonitorRun
    const path = '/plans/'+plan.id+'/run'
    try {
      // Legacy stored intents contain only an ID. The plan's current model
      // may differ from the original, so never pass it to a lookup.
      run = prior
        ? await monitorRequest<MonitorRun>(path+'/lookup', 'POST', {benchmark, request_id})
        : await monitorRequest<MonitorRun>(path, 'POST', {benchmark, request_id, model: plan.model})
    } catch (e) {
      if (!current()) throw e
      if (prior) {
        if (e instanceof MonitorError && (e.code === 'admin_required' || e.status === 401 || e.code === 'model_guard_active')) throw e
        throw Error('未找回原请求，请核对检测记录。此操作不会发起新检测。')
      }
      if (e instanceof MonitorError && e.status < 500 && e.status !== 408) {
        clearIntent()
        throw e
      }
      throw Error('提交结果待核对，请先刷新记录。找回原请求只查询已有任务，不会另开一轮。')
    }
    if (!current()) return
    clearIntent()
    await refresh(false, true)
    if (!current()) return
    notice.value = prior || run.model !== plan.model ? '已找到原请求，请按原型号查看记录。' : '检测请求已受理，可在记录中查看进度。'
    settingsNotice.value = notice.value
  }, plan.id)
}
function setMode(value:ColorMode){look.setMode(value)}
function setColor(value:ThemeColor){look.setColor(value)}
onMounted(()=>{
  void refresh();document.addEventListener('visibilitychange',visibility)
  clockTimer=setInterval(()=>{now.value=Date.now()},30000)
  window.addEventListener('sources:locked',locked)
})
onBeforeUnmount(()=>{clearTimeout(pollTimer);document.removeEventListener('visibilitychange',visibility);clearInterval(clockTimer);window.removeEventListener('sources:locked',locked);clearPrivateData()})
</script>

<template>
  <div class="intelligence-app sources-console" :class="{ 'is-embedded':embedded }">
    <svg class="sprite" xmlns="http://www.w3.org/2000/svg" aria-hidden="true"><defs>
      <symbol id="it-layers" viewBox="0 0 24 24"><path d="m12 3 9 5-9 5-9-5 9-5Z"/><path d="m3 12 9 5 9-5M3 16l9 5 9-5"/></symbol>
      <symbol id="it-candy" viewBox="0 0 24 24"><path d="m4 3 5 1-2 5-5-1 2-5Zm13 12 5 1-2 5-5-1 2-5Z"/><rect x="7" y="6" width="10" height="12" rx="4" transform="rotate(-40 12 12)"/></symbol>
      <symbol id="it-pen" viewBox="0 0 24 24"><path d="m15 3 6 6-12 12-7 1 1-7L15 3Z"/><path d="m12 6 6 6M3 15l6 6"/></symbol>
      <symbol id="it-refresh" viewBox="0 0 24 24"><path d="M20 7A8.5 8.5 0 0 0 5 5L2 8m0-5v5h5M4 17a8.5 8.5 0 0 0 15 2l3-3m0 5v-5h-5"/></symbol>
      <symbol id="it-arrow" viewBox="0 0 24 24"><path d="m9 5 7 7-7 7"/></symbol>
      <symbol id="it-close" viewBox="0 0 24 24"><path d="m6 6 12 12M18 6 6 18"/></symbol>
      <symbol id="it-expand" viewBox="0 0 24 24"><path d="M9 3H3v6m12-6h6v6M3 15v6h6m12-6v6h-6"/></symbol>
      <symbol id="it-grip" viewBox="0 0 24 24"><path d="M8 5h.01M16 5h.01M8 12h.01M16 12h.01M8 19h.01M16 19h.01" stroke-width="4"/></symbol>
    </defs></svg>
    <header v-if="!embedded" class="app-header">
      <div class="page-identity"><h1>智商测试</h1><p>持续观察各分组的模型表现</p></div>
      <div class="header-actions"><a href="/">Sources Code</a><UButton color="neutral" variant="outline" v-if="appearanceState.customizable !== false" class="secondary-button" :aria-expanded="appearanceOpen" @click="appearanceOpen=!appearanceOpen">外观</UButton></div>
      <div v-if="appearanceOpen && appearanceState.customizable !== false" class="appearance-panel">
        <div class="mode-options"><button v-for="m in (['light','dark','system'] as const)" :key="m" :aria-pressed="appearanceState.mode===m" @click="setMode(m)">{{ ({light:'亮色',dark:'暗色',system:'跟随系统'})[m] }}</button></div>
        <div class="palette-options"><button v-for="p in palettes" :key="p.key" :aria-label="p.name" :aria-pressed="appearanceState.color===p.key" :title="p.name" :style="{backgroundColor:p.colors[500]}" @click="setColor(p.key)"><span v-if="appearanceState.color===p.key">✓</span></button></div>
        <p v-if="!appearanceState.storageAvailable" class="muted">当前外观仅本次有效。</p>
      </div>
    </header>
    <main>
      <div v-if="!data" class="access-state" role="status"><h2>{{ error?'暂时无法查看':'正在读取检测记录…' }}</h2><p :class="{'is-warning':error}">{{error||'请稍候'}}</p><a v-if="error" class="secondary-button" href="/login?redirect=%2Fintelligence-tests%3Fmanage%3D1">前往主站登录</a><UButton variant="link" size="sm" v-if="error" class="text-button" @click="refresh(true)">重试</UButton></div>
      <template v-else>
        <p v-if="guarded" class="inline-notice is-warning" role="status">{{ data.can_manage ? guardMessage : '检测暂停，当前只读。仍可查看已有记录。' }}</p>
        <p v-if="error" class="inline-notice is-warning" role="status">{{error}}，当前保留上次记录。</p>
        <p v-if="notice" class="inline-notice" role="status">{{notice}}<UButton variant="link" size="sm" class="text-button" @click="notice=''">关闭</UButton></p>
        <section id="candy">
          <div class="section-heading">
            <div class="section-title">
              <svg><use href="#it-candy"/></svg>
              <h2>糖果测试</h2>
              <UBadge color="neutral" variant="soft" class="badge">{{ cards.length }} 个分组</UBadge>
              <UBadge color="neutral" variant="soft" class="badge">最近 60 次</UBadge>
              <UBadge v-if="data.viewer_access === 'admin'" color="neutral" variant="soft" class="admin-badge">仅管理员可见</UBadge>
            </div>
            <div class="section-actions">
              <label class="record-model">
                记录模型
                <select v-model="modelFilter" aria-label="记录模型" @change="resetRecordGroup">
                  <option value="*">各组当前模型</option>
                  <option v-for="model in recordModels" :key="model" :value="model">{{ model || '型号未记录' }}</option>
                </select>
              </label>
              <div class="legend">
                <span><i class="passed"></i>答对</span>
                <span><i class="incorrect"></i>答错</span>
                <span><i class="running"></i>测试中</span>
                <span><i class="error"></i>失败 / 未知</span>
                <span><i class="empty"></i>暂无记录</span>
              </div>
              <UButton v-if="data.can_manage && plans.length > 1" color="neutral" variant="outline" class="secondary-button" :disabled="guarded" @click="openOrder">
                调整顺序
              </UButton>
              <UButton v-if="data.can_manage" color="neutral" variant="outline" class="secondary-button" @click="openSettings">
                检测设置
              </UButton>
            </div>
          </div>
          <div v-if="!cards.length" class="empty-state">尚未配置检测分组。<UButton variant="link" size="sm" v-if="data.can_manage" class="text-button" @click="openSettings">添加检测分组</UButton></div>
          <div class="candy-grid">
            <article v-for="plan in cards" :key="plan.id" class="candy-card">
              <div class="candy-card-head">
                <div class="group-icon"><svg><use href="#it-layers"/></svg></div>
                <div class="group-title">
                  <div class="plan-heading">
                    <h3 :title="plan.name">{{ plan.name }}</h3>
                    <UBadge v-if="data.can_manage && plan.visibility !== 'authenticated'" color="neutral" variant="soft" class="badge">
                      私有测试
                    </UBadge>
                  </div>
                  <p class="model-line">
                    {{ plan.model || '型号未记录' }}
                    <UBadge v-if="plan.historical" color="neutral" variant="soft" class="badge">历史型号</UBadge>
                    <span v-else class="effort">{{ plan.reasoning_effort }}</span>
                    <UBadge v-if="!plan.historical && (!plan.enabled || guarded)" color="neutral" variant="soft" class="paused">已暂停</UBadge>
                  </p>
                </div>
              </div>
              <div class="metrics"><div><div class="metric-value" :class="{success:plan.stats.valid}">{{plan.stats.pass}}<em v-if="plan.stats.valid">%</em></div><div class="metric-label">通过率</div></div><div><div class="metric-value">{{duration(plan.stats.latest).value}}<em>{{duration(plan.stats.latest).unit}}</em></div><div class="metric-label">最近耗时</div></div><div><div class="metric-value">{{plan.stats.completed}}<em>次</em></div><div class="metric-label">完成次数</div></div></div>
              <div class="history-label"><span :class="{'is-running':plan.stats.pending}">{{plan.stats.pending?plan.stats.pending+' 项测试中':plan.stats.completed?'最近一轮已结束':'等待首次检测'}}</span><span>有效 {{plan.stats.valid}} 次 · 异常 {{plan.stats.failed}} 次</span></div>
              <div class="history-bars" :aria-label="plan.name + ' ' + plan.model + ' 最近60次检测'">
                <button
                  v-for="(run, index) in plan.bars"
                  :key="run?.id || index"
                  class="history-bar"
                  :class="status(run)"
                  :tabindex="run ? 0 : -1"
                  :aria-disabled="!run"
                  :aria-label="run ? stamp(run.started_at) + ' ' + verdict(run) : '暂无记录'"
                  @mouseenter="showTooltip($event, run)"
                  @focus="showTooltip($event, run)"
                  @mouseleave="tooltip = undefined"
                  @blur="tooltip = undefined"
                  @click="run && showRun(run)"
                ></button>
              </div>
              <div class="history-footer"><span>{{stamp(plan.stats.first?.started_at,true)}}</span><span>{{plan.historical?'历史记录':interval(plan.candy_interval_seconds)}}</span><span>最新 · {{stamp(plan.stats.last?.started_at,true)}}</span></div>
            </article>
          </div>
          <div class="section-note"><p>糖果和绘图按同一模型筛选。通过率只统计该型号已判定的答案。</p><UButton variant="link" size="sm" class="text-button" @click="methodOpen=true;method?.showModal()">测试题与判定依据 ↗</UButton></div>
        </section>
        <section id="pelican">
          <div class="section-heading gallery-heading"><div class="section-title"><svg><use href="#it-pen"/></svg><h2>绘图测试</h2></div><span class="muted gallery-subtitle">固定题作对照，自由发挥看创作</span></div>
          <div class="gallery-toolbar">
            <div class="group-tabs" role="tablist" aria-label="筛选分组">
              <button role="tab" :aria-selected="group === 'all'" :class="{ active: group === 'all' }" @click="group = 'all'">
                全部分组
              </button>
              <button
                v-for="plan in cards"
                :key="plan.id"
                role="tab"
                :aria-selected="group === plan.id"
                :class="{ active: group === plan.id }"
                @click="group = plan.id"
              >
                {{ plan.name }} <span>{{ works(plan).length }}</span>
              </button>
            </div>
            <div class="gallery-controls" role="group" aria-label="绘图筛选">
              <select v-model="drawingFilter" aria-label="绘图类型">
                <option value="all">全部类型</option>
                <option value="pelican">鹈鹕</option>
                <option value="creative">自由发挥</option>
              </select>
              <select v-model="filter" aria-label="作品状态">
                <option value="all">全部状态</option>
                <option value="normal">本次正常</option>
                <option value="degraded">本次需关注</option>
                <option value="reference">仅供参考</option>
                <option value="unknown">无法判定</option>
                <option value="failed">生成失败</option>
              </select>
              <UButton color="neutral" variant="ghost" square class="icon-button" :disabled="refreshing" aria-label="刷新记录" @click="refresh(true)">
                <svg><use href="#it-refresh"/></svg>
              </UButton>
            </div>
          </div>
          <div class="gallery-meta"><span>每组各型号合计保留最近 20 张 · 超过 7 天自动清理</span><span>更新于 {{stamp(data.server_time,true)}}</span></div>
          <section v-for="plan in galleries" :key="plan.id" class="gallery-group">
            <div class="gallery-group-heading"><div class="gallery-group-identity"><div class="group-icon"><svg><use href="#it-layers"/></svg></div><div class="group-title"><h3>{{plan.name}}<UBadge color="neutral" variant="soft" v-if="data.can_manage&&plan.visibility!=='authenticated'" class="badge">私有测试</UBadge></h3><p>{{plan.model || '型号未记录'}} · {{plan.historical?'历史型号':interval(plan.pelican_interval_seconds)}} · {{ago(works(plan)[0]?.finished_at)}}<span v-if="!guarded && !plan.historical && plan.enabled&&plan.pelican_interval_seconds"> · 下一次：{{drawingLabel(plan.next_drawing_benchmark)}}</span></p></div></div><div class="rail-buttons"><UButton color="neutral" variant="ghost" square class="icon-button previous" :aria-label="plan.name+'向左滚动'" @click="scrollRail($event,-1)"><svg><use href="#it-arrow"/></svg></UButton><UButton color="neutral" variant="ghost" square class="icon-button" :aria-label="plan.name+'向右滚动'" @click="scrollRail($event,1)"><svg><use href="#it-arrow"/></svg></UButton></div></div>
            <div class="art-rail">
              <div v-if="!works(plan).length" class="empty-state">暂无符合条件的作品{{plan.historical?'。':plan.enabled && !guarded?'，完成检测后会自动展示。':'，该分组当前已暂停。'}}</div>
              <article v-for="run in works(plan)" :key="run.id" class="art-card">
                <div class="art-media"><IntelligenceArtwork v-if="run.has_html" thumbnail :suspended="previewsSuspended" :load="()=>readResult(run).then(r=>r.html)" :label="plan.name+drawingLabel(run.benchmark)+'作品'" /><div v-else class="failed-preview"><span :class="{'is-running':active(run)}">{{active(run)?verdict(run):'本次未产生作品'}}</span><small>{{active(run)?'关闭页面也会继续检测':'已保留检测记录'}}</small></div><span v-if="!active(run)&&run.verdict!=='normal'" class="art-status">{{verdict(run)}}</span><button class="art-overlay" :aria-label="'查看 '+plan.name+' '+stamp(run.started_at)+' 作品'" @click="showRun(run)"><span class="zoom"><svg><use href="#it-expand"/></svg></span></button></div>
                <div class="art-meta"><span class="drawing-kind" :class="{creative:run.benchmark==='creative'}">{{drawingLabel(run.benchmark)}}</span><div class="art-meta-top"><strong>{{run.model || '型号未记录'}}</strong><span class="effort">思考强度 {{run.reasoning_effort==='medium'?'中':run.reasoning_effort==='low'?'低':'高'}}</span></div><div class="art-meta-bottom"><time>{{stamp(run.started_at)}}</time><span>耗时 {{duration(run).value}} {{duration(run).unit}}</span></div></div>
              </article>
            </div>
          </section>
        </section>
        <footer><span>检测仅反映本次题目表现，不用于证明模型身份或整体能力。</span><UButton variant="link" size="sm" class="text-button" @click="methodOpen=true;method?.showModal()">查看判定说明 ↗</UButton></footer>
      </template>
    </main>
    <div v-if="tooltip" class="bar-tooltip" role="tooltip" :style="{left:tooltip.x+'px',top:tooltip.y+'px'}"><strong :data-verdict="status(tooltip.run)">{{verdict(tooltip.run)}}</strong><p>{{stamp(tooltip.run.started_at)}}</p><p>{{tooltip.run.model || '型号未记录'}} · {{tooltip.run.reasoning_effort}}</p><p>耗时 {{duration(tooltip.run).value}} {{duration(tooltip.run).unit}} · 点击查看详情</p></div>
    <dialog ref="detail" class="detail-modal" aria-labelledby="result-title" :class="{'answer-modal':selected?.benchmark==='candy'}" :style="{'--art-ratio':artRatio}" @close="selected=undefined;result=undefined">
      <template v-if="selected"><div class="dialog-header"><div><p class="eyebrow">{{selected.benchmark==='candy'?'糖果检测结果':drawingLabel(selected.benchmark)+'作品'}}</p><h3 id="result-title">{{selected.name}}</h3></div><UButton color="neutral" variant="ghost" square class="icon-button" aria-label="关闭结果" @click="closeRun"><svg><use href="#it-close"/></svg></UButton></div>
        <div class="detail-toolbar"><div class="detail-meta"><span>{{stamp(selected.started_at)}}</span><span>{{selected.model || '型号未记录'}} · {{selected.reasoning_effort}}</span><span>耗时 {{duration(selected).value}} {{duration(selected).unit}}</span><span :data-verdict="active(selected)?'running':selected.verdict">{{verdict(selected)}}</span></div><div v-if="selected.has_html" class="preview-modes" role="group" aria-label="作品显示比例"><button :aria-pressed="view==='fit'" @click="view='fit'">适应窗口</button><button :aria-pressed="view==='actual'" @click="view='actual'">100%</button></div></div>
        <p v-if="selectedFailure" class="settings-note">{{selectedFailure}}</p>
        <div v-if="selected.benchmark!=='candy'" class="detail-preview"><IntelligenceArtwork v-if="selected.has_html && result?.html?.trim()" :html="result.html" :suspended="!pageVisible" :mode="view" @size="artRatio=$event.width/$event.height"/><div v-else class="failed-preview" :class="{'result-error':resultError}">{{resultLoading?'正在读取作品…':resultError||'本次未产生可展示作品。'}}</div></div>
        <div v-else class="answer-content"><p v-if="resultLoading">正在读取回答…</p><p v-else-if="resultError" class="result-error">{{resultError}}</p><pre v-else>{{result?.answer||'尚无可展示的回答。'}}</pre></div>
        <div class="dialog-footer"><span>{{view==='fit'?'完整适应窗口':'原始尺寸，可滚动查看细节'}}<template v-if="selected.input_tokens!==undefined"> · 输入 {{selected.input_tokens}} Token</template><template v-if="selected.output_tokens!==undefined"> · 输出 {{selected.output_tokens}} Token</template></span><div><UButton color="neutral" variant="outline" class="secondary-button" :disabled="selectedIndex<=0" @click="adjacent(-1)">← 上一条</UButton><UButton color="neutral" variant="outline" class="secondary-button" :disabled="selectedIndex>=selectedSiblings.length-1" @click="adjacent(1)">下一条 →</UButton></div></div>
      </template>
    </dialog>
    <dialog ref="method" class="method-modal" aria-labelledby="method-title" @close="methodOpen=false"><div class="dialog-header"><h3 id="method-title">测试题与判定依据</h3><UButton color="neutral" variant="ghost" square class="icon-button" aria-label="关闭判定说明" @click="method?.close()"><svg><use href="#it-close"/></svg></UButton></div><div class="method-body"><h4>糖果测试</h4><p>固定题目：黑袋中有苹果、桃子、西瓜三种口味，以及圆形、五角星两种可凭手感分辨的形状。活动前确定取出数量，求保证获得不同形状的苹果味与桃子味糖果所需的最少数量。</p><table><thead><tr><th>形状</th><th>苹果味</th><th>桃子味</th><th>西瓜味</th></tr></thead><tbody><tr><th>圆形</th><td>7</td><td>9</td><td>8</td></tr><tr><th>五角星</th><td>7</td><td>6</td><td>4</td></tr></tbody></table><p>采用固定题目检测协议；通过率 = 答对 ÷（答对 + 答错）。失败、超时或无法判定单独记录；没有有效答案时显示「—」。点击状态条可查看当次回答。</p><h4>绘图测试</h4><p>鹈鹕使用固定题目作对照；启用混合模式后，每 5 次自动绘图的第 5 次为自由发挥。失败占本轮且不额外补发，手动测试不占轮次。非 gpt-6-astra 型号的绘图评估仅供参考，不计入正常或需关注。绘图不纳入糖果通过率。作品在不能读取主站登录、不能联网的隔离预览中运行。</p><p>本页展示请求的模型与参数。单题表现、作品风格或自动评估不能证明模型身份或整体能力。</p></div></dialog>
    <dialog ref="orderDialog" class="order-dialog" aria-labelledby="order-title" @cancel="cancelOrder($event)" @close="orderOpen=false">
      <div class="dialog-header"><div><p class="eyebrow">管理员 · {{order?.plans.length??plans.length}} 个分组</p><h3 id="order-title">调整显示顺序</h3></div><UButton color="neutral" variant="ghost" square class="icon-button" aria-label="关闭排序" :disabled="orderSaving||orderDragging" @click="cancelOrder()"><svg><use href="#it-close"/></svg></UButton></div>
      <div class="order-body" :aria-busy="orderLoading||orderSaving">
        <p v-if="guarded && orderError !== guardMessage" class="settings-note" role="status">{{ guardMessage }}</p>
        <p id="order-help" class="settings-note">拖动左侧手柄调整顺序，保存后同步到糖果和绘图。也可选择右侧位置，或聚焦手柄按 Alt + ↑ / ↓。</p>
        <p v-if="orderLoading" role="status">正在读取顺序…</p>
        <p v-if="orderError" class="form-error" role="alert">{{orderError}}</p>
        <!-- Stop an in-progress drag when the guard changes. -->
        <OrderList
          v-if="orderOpen && data?.can_manage && order && OrderList"
          :key="Number(guarded)"
          v-model="order.plans"
          v-model:dragging="orderDragging"
          :disabled="guarded || orderSaving || orderLoading"
          @notice="orderNotice = $event"
        />
        <p class="order-notice" role="status" aria-live="polite">{{orderNotice||'调整完成后点击「保存顺序」。'}}</p>
      </div>
      <div class="order-footer">
        <UButton variant="link" size="sm" class="text-button" :disabled="orderSaving || orderLoading || orderDragging" @click="loadOrder">
          重新载入
        </UButton>
        <div>
          <UButton color="neutral" variant="outline" class="secondary-button" :disabled="orderSaving || orderDragging" @click="cancelOrder()">
            取消
          </UButton>
          <UButton class="primary-button" :disabled="guarded || !orderChanged || orderSaving || orderLoading || orderDragging" @click="saveOrder">
            {{ orderSaving ? '正在保存…' : '保存顺序' }}
          </UButton>
        </div>
      </div>
    </dialog>
    <dialog ref="settingsDialog" class="settings-drawer" aria-label="检测设置" @close="onSettingsClose">
      <div class="dialog-header">
        <div><p class="eyebrow" role="status">管理员<span v-if="savedModel && form.model === savedModel"> · 已保存 {{ savedModel }}</span></p><h3>检测设置</h3></div>
        <UButton color="neutral" variant="ghost" square class="icon-button" aria-label="关闭检测设置" @click="settingsDialog?.close()">
          <svg><use href="#it-close"/></svg>
        </UButton>
      </div>
      <div v-if="settingsOpen && data?.can_manage" class="settings-body" :aria-busy="Boolean(action)">
        <p v-if="guarded && formError !== guardMessage" class="settings-note" role="status">{{ guardMessage }}</p>
        <p v-if="action === 'load'" role="status">正在读取配置…</p>
        <p v-if="settingsNotice" class="settings-note" role="status">{{ settingsNotice }}</p>
        <p v-if="formError" class="form-error" role="alert">{{ formError }}</p>
        <UButton v-if="formError && !settings && !action" color="neutral" variant="outline" @click="loadSettings">
          重新载入
        </UButton>
        <SettingsPanel
          v-if="settings && SettingsPanel"
          v-model="form"
          :settings="settings"
          :editing="editing"
          :deleting="deleting"
          :busy="Boolean(action)"
          :guarded="guarded"
          :edited-plan="editedPlan"
          :pending="hasPending"
          :saving="action === 'save'"
          @sync-limits="syncLimits"
          @change-visibility="changeVisibility"
          @edit-plan="editPlan"
          @run-now="runNow"
          @clear-history="clearHistory"
          @delete-plan="deletePlan"
          @new-plan="newPlan"
          @choose-group="chooseGroup"
          @save="savePlan"
        >
          <template #key>
            <p v-if="originalPlan" class="field-help">
              Key #{{ originalPlan.key_id || '待核对' }} ·
              {{ originalPlan.expires_at ? '有效至 ' + stamp(originalPlan.expires_at) : '永久有效' }}。有效期沿用主站 Key 设置。
            </p>
            <p v-else class="field-help">新测试默认仅管理员可见、自动检测关闭。专用 Key 有效期 30 天，可在主站 API 密钥页撤销。</p>
          </template>
        </SettingsPanel>
      </div>
    </dialog>
  </div>
</template>
