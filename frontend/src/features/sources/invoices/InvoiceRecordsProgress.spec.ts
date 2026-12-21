import { afterEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { ref } from 'vue'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import type { Invoice, InvoiceAttachment } from '@/api/invoices'
import Pagination from '@/components/common/Pagination.vue'
import SearchInput from '@/components/common/SearchInput.vue'
import Select from '@/components/common/Select.vue'
import AdminRequesterCell from '@/features/sources/console/AdminRequesterCell.vue'
import InvoiceDetail from './InvoiceDetail.vue'
import InvoiceRecords from './InvoiceRecords.vue'
import { getInvoiceStage, useInvoiceProgress } from './invoiceProgress'

const client = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn(), patch: vi.fn() }))
const auth = vi.hoisted(() => ({ isAdmin: true }))
const copy = vi.hoisted(() => vi.fn())
vi.mock('@/api/client', () => ({ default: client }))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => auth }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showError: vi.fn() }) }))
vi.mock('@/composables/useClipboard', () => ({
  useClipboard: () => ({ copied: ref(false), copyToClipboard: copy })
}))

const created = new Date(0).toISOString()
const original: InvoiceAttachment = { id: 1, format: 'pdf', size: 1, created_at: created }
const submitted: Invoice = {
  id: 1, status: 'pending', created_at: created, order_ids: [], amount_cents: 0,
  header: { id: 1, kind: 'person', name: '示例抬头', tax: '', address: '', phone: '', email: '',
    bank: '', account: '', is_default: false },
  email: '', note: '', reason: '', number: ''
}
const processing: Invoice = { ...submitted, id: 2, finance_sent_at: created }
const registered: Invoice = { ...submitted, id: 3, status: 'issued', number: 'SAMPLE' }
const delivered: Invoice = { ...registered, id: 4, attachments: [original] }
const rejected: Invoice = { ...processing, id: 5, status: 'rejected' }
const requester = { username: '示例账号'.repeat(12), email: 'sample'.repeat(10) + '@example.invalid' }
const identified: Invoice = {
  ...submitted, user_id: 7, requester, email: 'delivery@example.invalid',
  header: { ...submitted.header, name: '示例抬头'.repeat(12), email: 'profile@example.invalid' }
}
const reopened: Invoice = { ...delivered, reworking: true, stage: 'unprocessed' }
const inProgress: Invoice = { ...reopened, id: 6, stage: 'processing', finance_sent_at: created }
const records = [submitted, processing, registered, delivered, rejected]
const stages = ['unprocessed', 'processing', 'awaiting_delivery', 'delivered', 'rejected']
const adminLabels = ['待处理', '财务处理中', '待交付', '已交付', '已驳回']
const userLabels = ['已提交', '开票中', '待上传', '可下载', '已驳回']
const query = { page: 1, page_size: 20, q: '' }
const page = (items: Invoice[], total = items.length) => ({ data: { items, total } })
let wrapper: VueWrapper

async function render(admin: boolean, path = '/') {
  const router = createRouter({
    history: createMemoryHistory(), routes: [
      { path: '/', component: InvoiceRecords },
      { path: '/admin/users', component: {} }
    ]
  })
  await router.push(path)
  const i18n = createI18n({ legacy: false, locale: 'zh', missingWarn: false, fallbackWarn: false })
  wrapper = mount(InvoiceRecords, {
    props: { admin },
    global: { plugins: [router, i18n], stubs: { teleport: true, Pagination: true, InvoiceDetail: true } }
  })
  await flushPromises()
  return i18n.global.locale
}

afterEach(() => {
  wrapper?.unmount()
  auth.isAdmin = true
  vi.resetAllMocks()
})

describe('Invoice record progress', () => {
  it('follows the invoice locale when used without a caller-provided locale', async () => {
    const i18n = createI18n({ legacy: false, locale: 'zh' })
    wrapper = mount({
      setup() {
        const { stageLabel } = useInvoiceProgress()
        return () => stageLabel('processing', false)
      }
    }, { global: { plugins: [i18n] } })
    expect(wrapper.text()).toBe('开票中')
    i18n.global.locale.value = 'en'
    await flushPromises()
    expect(wrapper.text()).toBe('Being issued')
  })

  it('derives all stages from earlier responses without treating a number or finance handoff as delivery', () => {
    expect(records.map(getInvoiceStage)).toEqual(stages)
    expect(getInvoiceStage({ ...submitted, finance_sent_at: null })).toBe('unprocessed')
    expect(getInvoiceStage({ ...registered, finance_sent_at: created, attachments: [] })).toBe('awaiting_delivery')
    expect(getInvoiceStage({ ...submitted, stage: 'processing' })).toBe('processing')
  })

  it('starts with the open queue and sends only stage alongside search and pagination', async () => {
    client.get.mockResolvedValue(page([processing], 30))
    await render(true)
    expect(client.get).toHaveBeenCalledWith('/admin/invoices', { params: { ...query, stage: 'open' } })
    const select = wrapper.getComponent(Select)
    expect(select.props('modelValue')).toBe('open')
    expect(select.props('options').map(option => option.value)).toEqual(['open', '', ...stages])
    wrapper.getComponent(SearchInput).vm.$emit('search', ' SAMPLE ')
    await flushPromises()
    wrapper.getComponent(Pagination).vm.$emit('update:page', 2)
    await flushPromises()
    expect(client.get).toHaveBeenLastCalledWith('/admin/invoices', {
      params: { ...query, stage: 'open', page: 2, q: 'SAMPLE' }
    })
    await select.get('.select-trigger').trigger('click')
    const options = select.findAll('[role=option]')
    expect(options.map(option => option.text())).toEqual(['进行中', '全部记录', ...adminLabels])
    await options[3].trigger('click')
    await flushPromises()
    expect(client.get).toHaveBeenLastCalledWith('/admin/invoices', {
      params: { ...query, stage: 'processing', q: 'SAMPLE' }
    })
  })

  it('shows the account separately from the billing profile and copies only the registration email', async () => {
    client.get.mockResolvedValue(page([identified]))
    const locale = await render(true)
    const columns = wrapper.findAll('thead th').map(th => th.text())
    expect(columns.slice(0, 3)).toEqual(['申请单号 / 时间', '申请人', '发票抬头'])
    const cells = wrapper.findAll('tbody td')
    expect(cells).toHaveLength(columns.length)
    expect(wrapper.getComponent(AdminRequesterCell).props()).toMatchObject({ userId: identified.user_id, requester })
    const link = cells[1].get('a')
    expect(link.attributes('href')).toBe('/admin/users?user_id=' + identified.user_id)
    expect(link.attributes('target')).toBe('_blank')
    expect(link.text()).toContain(requester.username)
    expect(link.text()).toContain('#' + identified.user_id)
    expect(cells[1].text()).toContain(requester.email)
    expect(cells[2].get('strong').text()).toBe(identified.header.name)
    expect(cells[2].text()).not.toContain(requester.email)
    expect(wrapper.text()).not.toContain(identified.email)
    expect(wrapper.text()).not.toContain(identified.header.email)
    await cells[1].get('button').trigger('click')
    expect(copy).toHaveBeenCalledWith(requester.email, expect.any(String))
    expect(wrapper.findComponent(InvoiceDetail).exists()).toBe(false)
    expect(client.get).toHaveBeenCalledOnce()
    const search = wrapper.getComponent(SearchInput)
    expect(search.props('placeholder')).toContain('用户名')
    expect(search.props('placeholder')).toContain('邮箱')
    search.vm.$emit('search', requester.email)
    await flushPromises()
    expect(client.get).toHaveBeenLastCalledWith('/admin/invoices', {
      params: { ...query, stage: 'open', q: requester.email }
    })
    locale.value = 'en'
    await flushPromises()
    expect(wrapper.findAll('thead th')[1].text()).toBe('Applicant')
    expect(search.props('placeholder')).toContain('email')
  })

  it('supports old records, unavailable accounts and blank usernames without inventing contact details', async () => {
    client.get.mockResolvedValue(page([
      { ...submitted, requester },
      { ...processing, user_id: 8 },
      { ...registered, user_id: 9, requester: { username: ' ', email: '' } }
    ]))
    await render(true)
    const cells = wrapper.findAll('.iv-record-requester')
    expect(wrapper.findAllComponents(AdminRequesterCell)).toHaveLength(2)
    expect(cells[0].text()).toContain('—')
    expect(cells[0].text()).not.toContain(requester.email)
    expect(cells[1].text()).toContain('#8')
    expect(cells[1].find('a').exists()).toBe(false)
    expect(cells[2].text()).toContain('未设置用户名')
    expect(wrapper.find('.iv-record-requester button').exists()).toBe(false)
  })

  it('hides account details if the session no longer has administrator access', async () => {
    auth.isAdmin = false
    client.get.mockResolvedValue(page([identified]))
    await render(true)
    expect(wrapper.text()).not.toContain(requester.username)
    expect(wrapper.text()).not.toContain(requester.email)
    expect(wrapper.find('.iv-record-requester a, .iv-record-requester button').exists()).toBe(false)
  })

  it('uses stage for admin actions and refreshes the selected queue after review', async () => {
    client.get.mockResolvedValueOnce(page(records.slice(0, 3))).mockResolvedValue(page(records))
    const locale = await render(true)
    wrapper.getComponent(Select).vm.$emit('update:modelValue', '')
    await flushPromises()
    expect(client.get).toHaveBeenLastCalledWith('/admin/invoices', { params: { ...query, stage: '' } })
    const states = wrapper.findAll('tbody .iv-state')
    expect(states.map(state => state.text())).toEqual(adminLabels)
    states.forEach((state, index) => expect(state.classes()).toContain('iv-' + stages[index]))
    const actions = wrapper.findAll('tbody .iv-link')
    expect(actions.map(action => action.text())).toEqual(['处理', '登记发票', '上传原件', '管理附件', '详情'])
    await actions[1].trigger('click')
    const detail = wrapper.getComponent(InvoiceDetail)
    expect(detail.props()).toMatchObject({ admin: true, record: processing })
    detail.vm.$emit('close', true)
    await flushPromises()
    expect(client.get).toHaveBeenCalledTimes(3)
    expect(client.get).toHaveBeenLastCalledWith('/admin/invoices', { params: { ...query, stage: '' } })
    expect(client.post).not.toHaveBeenCalled()
    expect(client.patch).not.toHaveBeenCalled()
    locale.value = 'en'
    await flushPromises()
    expect(wrapper.findAll('tbody .iv-state').map(state => state.text())).toEqual([
      'Pending', 'With finance', 'Awaiting delivery', 'Delivered', 'Rejected'
    ])
  })

  it('keeps the updated request open even when it leaves the delivered filter', async () => {
    client.get.mockResolvedValueOnce(page([])).mockResolvedValueOnce(page([delivered])).mockResolvedValueOnce(page([]))
    await render(true)
    wrapper.getComponent(Select).vm.$emit('update:modelValue', 'delivered')
    await flushPromises()
    await wrapper.get('tbody .iv-link').trigger('click')
    const next = { ...reopened, rework_id: 1, attachments: [], number: '' }
    wrapper.getComponent(InvoiceDetail).vm.$emit('reopened', next)
    await flushPromises()
    expect(wrapper.find('tbody tr').exists()).toBe(false)
    expect(wrapper.getComponent(InvoiceDetail).props('record')).toEqual(next)
    expect(wrapper.getComponent(Select).props('modelValue')).toBe('delivered')
  })

  it('offers processing actions for reopened issued records, even with previous attachments', async () => {
    expect(getInvoiceStage({ ...reopened, stage: undefined })).toBe('unprocessed')
    expect(getInvoiceStage({ ...inProgress, stage: undefined })).toBe('processing')
    client.get.mockResolvedValue(page([reopened, inProgress]))
    const locale = await render(true)
    const rows = wrapper.findAll('tbody tr')
    expect(rows.map(row => row.get('.iv-state').text())).toEqual(['待处理', '财务处理中'])
    expect(rows.map(row => row.get('.iv-link').text())).toEqual(['处理', '登记发票'])
    expect(rows.every(row => row.get('.iv-record-stage small').text() === '重新处理')).toBe(true)
    locale.value = 'en'
    await flushPromises()
    expect(rows[0].text()).toContain('Reopened')
    await rows[0].get('.iv-link').trigger('click')
    expect(wrapper.getComponent(InvoiceDetail).props('record')).toEqual(reopened)
  })

  it('keeps requester and finance data out of personal history and hides obsolete downloads', async () => {
    client.get.mockResolvedValue(page([
      { ...reopened, user_id: identified.user_id, requester },
      { ...inProgress, finance_sent_by: 42 }
    ]))
    await render(false)
    expect(wrapper.findAll('thead th')).toHaveLength(5)
    expect(wrapper.findComponent(AdminRequesterCell).exists()).toBe(false)
    expect(wrapper.getComponent(SearchInput).props('placeholder')).toBe('搜索申请单号、抬头或订单号')
    expect(wrapper.text()).not.toContain(requester.username)
    expect(wrapper.text()).not.toContain(requester.email)
    expect(wrapper.text()).not.toMatch(/申请人|财务|经手人|#42|可下载|暂无附件/)
    expect(wrapper.find('tbody .iv-download').exists()).toBe(false)
    expect(wrapper.findAll('tbody .iv-state').map(state => state.text())).toEqual(['已提交', '开票中'])
    expect(wrapper.findAll('tbody .iv-link').map(action => action.text())).toEqual(['详情', '详情'])
  })

  it('opens an exact notification target outside the open queue without applying its filter', async () => {
    const target: Invoice = { ...delivered, stage: 'delivered', reviewed_at: created }
    client.get.mockImplementation(async (_, { params }) =>
      params.invoice_id === target.id ? page([target]) : page([processing]))
    await render(true, '/?invoice=' + target.id)
    expect(client.get).toHaveBeenCalledWith('/admin/invoices', {
      params: { invoice_id: target.id, page_size: 1 }, signal: expect.any(AbortSignal)
    })
    expect(wrapper.getComponent(InvoiceDetail).props('record')).toEqual(target)
    expect(wrapper.getComponent(Select).props('modelValue')).toBe('open')
    expect(wrapper.get('tbody .iv-state').text()).toBe('财务处理中')
  })

  it('defaults to all user records, translates the same stages and offers only the delivered original', async () => {
    client.get.mockResolvedValue(page(records))
    const locale = await render(false)
    expect(client.get).toHaveBeenCalledWith('/invoices', { params: { ...query, stage: '' } })
    const select = wrapper.getComponent(Select)
    expect(select.props('options').map(option => option.value)).toEqual(['', ...stages])
    expect(select.props('options').map(option => option.label)).toEqual(['全部记录', ...userLabels])
    const rows = wrapper.findAll('tbody tr')
    expect(rows.map(row => row.get('.iv-state').text())).toEqual(userLabels)
    expect(rows.every(row => row.get('.iv-link').text() === '详情')).toBe(true)
    expect(wrapper.findAll('tbody .iv-download')).toHaveLength(1)
    expect(rows[3].get('.iv-download').text()).toBe('PDF')
    locale.value = 'en'
    await flushPromises()
    const labels = ['Submitted', 'Being issued', 'Awaiting upload', 'Ready to download', 'Rejected']
    expect(select.props('options').map(option => option.label)).toEqual(['All records', ...labels])
    expect(rows.map(row => row.get('.iv-state').text())).toEqual(labels)
    expect(client.get).toHaveBeenCalledOnce()
    select.vm.$emit('update:modelValue', 'awaiting_delivery')
    await flushPromises()
    expect(client.get).toHaveBeenLastCalledWith('/invoices', { params: { ...query, stage: 'awaiting_delivery' } })
  })

  it('never offers a missing or unpublished file even if the payload is inconsistent', async () => {
    client.get.mockResolvedValue(page([
      { ...registered, stage: 'delivered', attachments: [] },
      { ...delivered, stage: 'awaiting_delivery' }
    ]))
    await render(false)
    expect(wrapper.findAll('tbody .iv-state').map(state => state.text())).toEqual(['待上传', '待上传'])
    expect(wrapper.get('tbody').text()).not.toContain('可下载')
    expect(wrapper.find('tbody .iv-download').exists()).toBe(false)
  })
})
