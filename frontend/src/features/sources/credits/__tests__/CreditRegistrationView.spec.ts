import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount, RouterLinkStub } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import CreditRegistrationView from '../CreditRegistrationView.vue'
import { creditAmounts, formatCents, parseCents } from '../creditAmounts'

const { get, post, copy } = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn(), copy: vi.fn() }))
vi.mock('@/api/client', () => ({ apiClient: { get, post } }))
vi.mock('@/composables/useClipboard', () => ({ useClipboard: () => ({ copyToClipboard: copy }) }))
vi.mock('@/components/layout/AppLayout.vue', () => ({ default: { template: '<main><slot /></main>' } }))

const endpoint = '/admin/invoices/credits'
const record = { adjustment_id: 7, credited_cents: 152, created_at: '2025-01-01T00:00:00Z', registered: false }
const records = () => ({ data: { items: [
  { ...record },
  { ...record, adjustment_id: 8, registered: true, reference: 'TEST-OLD' },
  { ...record, adjustment_id: 9, credited_cents: 151 },
] } })
const user = '[name=user_id]'
const selected = '[name=adjustment_id][value="7"]'
const confirm = 'button.btn-primary'
const reference = '#credit-reference'

function deferred<T>() {
  let resolve!: (value: T) => void
  let reject!: (error: unknown) => void
  const promise = new Promise<T>((ok, fail) => {
    resolve = ok
    reject = fail
  })
  return { promise, resolve, reject }
}

function render(locale = 'zh') {
  return mount(CreditRegistrationView, {
    global: {
      plugins: [createI18n({ legacy: false, locale })],
      stubs: { RouterLink: RouterLinkStub },
    },
  })
}
type View = ReturnType<typeof render>

async function search(view: View) {
  await view.get(user).setValue('12')
  await view.get('form').trigger('submit')
  await flushPromises()
}

async function enterDetails(view: View) {
  await view.get('[name=paid]').setValue('4.05')
  await view.get('[name=principal]').setValue('1.5')
  await view.get(reference).setValue('TEST-NEW')
}

beforeEach(() => {
  vi.resetAllMocks()
  get.mockImplementation(records)
})

describe('credit cents', () => {
  it('handles exact decimals, half cents and unsafe integers', () => {
    expect(parseCents('1.15')).toBe(115)
    expect(parseCents('0.01')).toBe(1)
    expect(formatCents(1)).toBe('0.01')
    expect(formatCents(0)).toBe('0.00')
    expect(formatCents(null)).toBe('—')
    expect(creditAmounts('transfer', '4.05', '1.49')).toEqual({ paid: 405, principal: 149, bonus: 1, total: 150 })
    expect(creditAmounts('u', '4.05', '1.50')).toEqual({ paid: 405, principal: 150, bonus: 2, total: 152 })
    expect(creditAmounts('gift', '4.05', '1.50', 152)).toEqual({ paid: 0, principal: 0, bonus: 152, total: 152 })
    for (const text of ['', '-1', '0.00', '1e2', '0.001', '1,50', '90071992547409.92']) {
      expect(parseCents(text)).toBeNull()
    }
    expect(creditAmounts('u', '1', '90071992547409.91').total).toBeNull()
  })
})

describe('registering existing administrator credits', () => {
  it('queries by exact user ID and ignores obsolete responses after the ID changes', async () => {
    const view = render()
    expect(view.getComponent(RouterLinkStub).props('to')).toBe('/admin/orders/invoices')
    expect(get).not.toHaveBeenCalled()
    for (const value of ['0', '-1', '1e2', '9007199254740992']) {
      await view.get(user).setValue(value)
      await view.get('form').trigger('submit')
    }
    expect(get).not.toHaveBeenCalled()
    const delayed = deferred<ReturnType<typeof records>>()
    get.mockReturnValueOnce(delayed.promise).mockResolvedValueOnce({ data: { items: [] } })
    await search(view)
    expect(view.find('.console-skeleton').exists()).toBe(true)
    expect(get).toHaveBeenCalledWith(endpoint, { params: { user_id: 12 }, signal: expect.any(AbortSignal) })
    await view.get(user).setValue('13')
    expect(get.mock.calls[0][1].signal.aborted).toBe(true)
    await view.get('form').trigger('submit')
    delayed.resolve(records())
    await flushPromises()
    expect(view.text()).toContain('暂无管理员加款记录')
    expect(view.find(selected).exists()).toBe(false)
  })

  it('prepares a note, distinguishes payment from credited principal and requires a matching, unregistered adjustment', async () => {
    const view = render()
    await enterDetails(view)
    await view.get('[name=principal]').trigger('blur')
    expect(view.get<HTMLInputElement>('[name=principal]').element.value).toBe('1.50')
    await view.get('button.btn-sm').trigger('click')
    const memo = copy.mock.calls[0][0]
    for (const text of ['TEST-NEW', 'CNY 4.05', 'CNY 1.50', 'CNY 0.02', 'CNY 1.52', '仅入账一次']) {
      expect(memo).toContain(text)
    }
    expect(view.get(confirm).attributes('disabled')).toBeDefined()
    await search(view)
    expect(view.get('[name=adjustment_id][value="8"]').attributes('disabled')).toBeDefined()
    await view.get('[name=adjustment_id][value="9"]').setValue()
    expect(view.text()).toContain('合计与原入账不符')
    expect(view.get(confirm).attributes('disabled')).toBeDefined()
    await view.get(selected).setValue()
    expect(view.get(confirm).attributes('disabled')).toBeUndefined()
    await view.get(confirm).trigger('click')
    await flushPromises()
    expect(post).toHaveBeenCalledWith(endpoint, {
      user_id: 12, adjustment_id: 7, source: 'transfer', paid_cents: 405, principal_cents: 150, reference: 'TEST-NEW',
    })
    expect(view.text()).toContain('已登记，余额未变动')
    await view.get(confirm).trigger('click')
    expect(view.get(selected).attributes('disabled')).toBeDefined()
    expect(view.get<HTMLInputElement>(reference).element.value).toBe('')
    expect(post).toHaveBeenCalledTimes(1)
  })

  it('resets fields when changing currency or user and blocks invalid amounts and references', async () => {
    const view = render('en')
    await search(view)
    await view.get(selected).setValue()
    await enterDetails(view)
    await view.get('[value="u"]').setValue()
    expect(view.text()).not.toContain('USD')
    expect(view.get('dl div:last-child dd').text()).toBe('—')
    expect(view.get<HTMLInputElement>('[name=paid]').element.value).toBe('')
    await enterDetails(view)
    expect(view.get('dl div:last-child dd').text()).toBe('CNY 1.50')
    await view.get('[name=paid]').setValue('1.111')
    expect(view.get(confirm).attributes('disabled')).toBeDefined()
    await view.get('[name=paid]').setValue('4.05')
    for (const value of [' ', 'test-old', 'not@allowed', 'two words']) {
      await view.get(reference).setValue(value)
      expect(view.get(confirm).attributes('disabled')).toBeDefined()
    }
    await view.get(reference).setValue('TEST-U')
    await view.get(user).setValue('13')
    expect(view.find(selected).exists()).toBe(false)
    expect(view.get<HTMLInputElement>(reference).element.value).toBe('')
    expect(view.get(confirm).attributes('disabled')).toBeDefined()
    expect(post).not.toHaveBeenCalled()
  })

  it('registers U in hundredths, suppresses double clicks and waits for lookup on uncertain outcomes', async () => {
    const view = render()
    const pending = deferred<void>()
    post.mockReturnValueOnce(pending.promise)
    await search(view)
    await view.get(selected).setValue()
    await view.get('[value="u"]').setValue()
    await enterDetails(view)
    await Promise.all([view.get(confirm).trigger('click'), view.get(confirm).trigger('click')])
    expect(post).toHaveBeenCalledTimes(1)
    expect(post).toHaveBeenCalledWith(endpoint, {
      user_id: 12, adjustment_id: 7, source: 'u', paid_cents: 405, principal_cents: 150, reference: 'TEST-NEW',
    })
    expect(view.get(user).attributes('disabled')).toBeDefined()
    pending.reject({ status: 0 })
    await flushPromises()
    expect(view.text()).toContain('登记结果待核对')
    await view.get(reference).setValue('TEST-DIFFERENT')
    expect(view.get(confirm).attributes('disabled')).toBeDefined()
    await search(view)
    expect(view.get(confirm).attributes('disabled')).toBeDefined()
    expect(post).toHaveBeenCalledTimes(1)
  })

  it('derives a gift from the full original credit and handles a server duplicate without replay', async () => {
    post.mockRejectedValueOnce({ status: 409 })
    const view = render()
    await search(view)
    await view.get(selected).setValue()
    await enterDetails(view)
    await view.get('[value="gift"]').setValue()
    expect(view.get('[name=principal]').attributes('disabled')).toBeDefined()
    expect(view.text()).toContain('赠送不可开票')
    expect(view.text()).toContain('赠送金额 CNY 1.52')
    await view.get(confirm).trigger('click')
    await flushPromises()
    expect(post).toHaveBeenCalledWith(endpoint, {
      user_id: 12, adjustment_id: 7, source: 'gift', paid_cents: 0, principal_cents: 0, reference: 'TEST-NEW',
    })
    expect(view.text()).toContain('原入账或凭证号已登记')
    expect(view.get(confirm).attributes('disabled')).toBeDefined()
    expect(post).toHaveBeenCalledTimes(1)
  })

  it('allows a failed search to be retried and only shows positive credits', async () => {
    get.mockRejectedValueOnce(new Error('untrusted')).mockResolvedValueOnce({
      data: { items: [record, { ...record, adjustment_id: 10, credited_cents: -1 }] },
    })
    const view = render()
    await search(view)
    expect(view.text()).toContain('查询失败')
    expect(view.text()).not.toContain('untrusted')
    await search(view)
    expect(view.findAll('[name=adjustment_id]')).toHaveLength(1)
  })
})
