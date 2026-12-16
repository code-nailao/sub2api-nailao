import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import UserBalanceModal from '../UserBalanceModal.vue'
import type { AdminUser } from '@/types'

const mocks = vi.hoisted(() => ({
  post: vi.fn(), showError: vi.fn(), showSuccess: vi.fn(), copyToClipboard: vi.fn(), adminId: 1
}))
vi.mock('@/api/client', () => ({ apiClient: { post: mocks.post } }))
vi.mock('@/api/admin', async () => ({ adminAPI: { users: await import('@/api/admin/users') } }))
vi.mock('@/stores/app', () => ({ useAppStore: () => mocks }))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => ({ user: { id: mocks.adminId } }) }))
vi.mock('@/composables/useClipboard', () => ({ useClipboard: () => mocks }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))

enableAutoUnmount(afterEach)
beforeEach(() => {
  vi.clearAllMocks()
  sessionStorage.clear()
  mocks.post.mockReset().mockResolvedValue({ data: user })
  mocks.adminId = 1
})

const user = { id: 2, email: 'test', balance: 5.00000001 } as AdminUser
function openModal(operation: 'add' | 'subtract' = 'add', target = user) {
  return mount(UserBalanceModal, {
    props: { show: true, operation, user: target },
    global: { stubs: { BaseDialog: { template: '<div><slot /><slot name="footer" /></div>' } } }
  })
}

async function submit(w: ReturnType<typeof openModal>) {
  await w.get('form').trigger('submit')
  await flushPromises()
}

describe('balance credit', () => {
  it('keeps both summary rows in place, copies the breakdown and credits the total once', async () => {
    const w = openModal()
    expect(w.findAll('input').map(input => input.element.value)).toEqual(['0', '0'])
    await w.get('textarea').setValue('test')
    const rows = w.findAll('dd')
    expect(rows.map(row => row.text())).toEqual(['¥0.00', '¥5.00000001'])
    expect(w.get('button[type="submit"]').attributes('disabled')).toBeDefined()
    await w.get('#total').setValue('1.15')
    await w.get('#bonus').setValue('0.29')
    expect(rows.map(row => row.text())).toEqual(['¥0.86', '¥6.15000001'])
    await w.get('[aria-label="admin.users.copyDeposit"]').trigger('click')
    expect(mocks.copyToClipboard).toHaveBeenCalledWith(
      'admin.users.depositAmount ¥1.15\nadmin.users.depositBonus ¥0.29\nadmin.users.depositPrincipal ¥0.86\nadmin.users.depositBalance ¥6.15000001'
    )
    expect(mocks.post).not.toHaveBeenCalled()
    await submit(w)
    expect(mocks.post).toHaveBeenCalledTimes(1)
    const [path, body, config] = mocks.post.mock.calls[0]
    expect(path).toBe(`/admin/users/${user.id}/balance`)
    expect(body).toEqual({
      operation: 'add', balance: 1.15, notes: 'test', bonus_cents: 29,
      credit_ref: expect.stringMatching(/^[\da-f]{8}-[\da-f]{4}-4[\da-f]{3}-[89ab][\da-f]{3}-[\da-f]{12}$/i)
    })
    expect(config.headers['Idempotency-Key']).toBe(body.credit_ref)
    expect(w.emitted('success')).toHaveLength(1)
    expect(w.emitted('close')).toHaveLength(1)
  })

  it.each([['0', 0, '¥1.15'], ['1.15', 115, '¥0.00']] as const)(
    'includes zero or full bonus (%s) explicitly', async (input, cents, principal) => {
      const w = openModal()
      await w.get('#total').setValue('1.15')
      await w.get('#bonus').setValue(input)
      expect(w.get('dd').text()).toBe(principal)
      await submit(w)
      expect(mocks.post).toHaveBeenCalledTimes(1)
      expect(mocks.post.mock.calls[0][1]).toMatchObject({ balance: 1.15, bonus_cents: cents })
    }
  )

  it.each([
    ['0', '0'], ['-1', '0'], ['1.001', '0'], ['1e2', '0'], ['', '0'],
    ['1', '-1'], ['1', '1.01'], ['1', '0.001'], ['1', ''], ['1', '1e-2'],
    ['1000000000000', '0'], ['9007199254740992', '0']
  ])('blocks an invalid split (%s, %s) even on form submission', async (total, bonus) => {
    const w = openModal()
    await w.get('#total').setValue(total)
    await w.get('#bonus').setValue(bonus)
    expect(w.get('button[type="submit"]').attributes('disabled')).toBeDefined()
    expect(w.findAll('dd')).toHaveLength(2)
    await submit(w)
    expect(mocks.post).not.toHaveBeenCalled()
  })

  it('blocks repeated submission and cancel while waiting, then generates a fresh reference on success', async () => {
    let finish!: () => void
    mocks.post.mockImplementationOnce(() => new Promise(resolve => { finish = () => resolve({ data: user }) }))
    const w = openModal()
    await w.get('#total').setValue('1')
    await Promise.all([submit(w), submit(w)])
    await w.get('.btn-secondary').trigger('click')
    expect(w.emitted('close')).toBeUndefined()
    expect(mocks.post).toHaveBeenCalledTimes(1)
    finish()
    await flushPromises()
    await w.setProps({ show: false })
    await w.setProps({ show: true })
    await w.get('#total').setValue('1')
    await submit(w)
    expect(mocks.post.mock.calls[0][1].credit_ref).not.toBe(mocks.post.mock.calls[1][1].credit_ref)
  })

  it.each([0, 408, 409, 503])('keeps the same request after status %i, reopening and remounting', async status => {
    mocks.post.mockRejectedValueOnce({ status })
    const w = openModal()
    await w.get('#total').setValue('1.2')
    await w.get('#bonus').setValue('0.14')
    await w.get('textarea').setValue('same note')
    await submit(w)
    expect(mocks.post).toHaveBeenCalledTimes(1)
    expect(w.get('#total').attributes('readonly')).toBeDefined()
    expect(w.get('#bonus').attributes('readonly')).toBeDefined()
    expect(w.get('button[type="submit"]').text()).toContain('admin.users.retryDeposit')
    await w.setProps({ show: false })
    await w.setProps({ show: true, user: { ...user, id: user.id + 1 } })
    expect(w.get<HTMLInputElement>('#total').element.value).toBe('0')
    w.unmount()
    mocks.adminId++
    const other = openModal()
    expect(other.get<HTMLInputElement>('#total').element.value).toBe('0')
    other.unmount()
    mocks.adminId--
    const retry = openModal('add', { ...user, balance: user.balance + 1.2 })
    expect(retry.get('textarea').element.value).toBe('same note')
    expect(retry.findAll('input').map(input => input.element.value)).toEqual(['1.2', '0.14'])
    expect(retry.findAll('dd').map(row => row.text())).toEqual(['¥1.06', '—'])
    expect(mocks.post).toHaveBeenCalledTimes(1)
    mocks.post.mockRejectedValueOnce({ status: 403 })
    await submit(retry)
    await submit(retry)
    expect(mocks.post.mock.calls[1]).toEqual(mocks.post.mock.calls[0])
    expect(mocks.post.mock.calls[2]).toEqual(mocks.post.mock.calls[0])
    expect(retry.emitted('success')).toHaveLength(1)
  })

  it('keeps the original reference when an HTTP success lacks an updated user', async () => {
    mocks.post.mockResolvedValueOnce({ data: null })
    const w = openModal()
    await w.get('#total').setValue('1')
    await submit(w)
    expect(w.emitted('success')).toBeUndefined()
    await submit(w)
    expect(mocks.post.mock.calls[1]).toEqual(mocks.post.mock.calls[0])
  })

  it('allows correction after a definitive initial rejection', async () => {
    mocks.post.mockRejectedValueOnce({ status: 400 })
    const w = openModal()
    await w.get('#total').setValue('1')
    await submit(w)
    expect(w.get('#total').attributes('readonly')).toBeUndefined()
    await w.get('#total').setValue('2')
    await submit(w)
    expect(mocks.post.mock.calls[1][1].balance).toBe(2)
    expect(mocks.post.mock.calls[1][1].credit_ref).not.toBe(mocks.post.mock.calls[0][1].credit_ref)
  })

  it.each([
    [{ message: 'User balance changed; retry' }, 'User balance changed; retry'],
    [{ response: { data: { detail: 'Legacy detail' } } }, 'Legacy detail'],
    [{}, 'common.error'],
  ])('shows the available API error and keeps the dialog open', async (error, message) => {
    mocks.post.mockRejectedValueOnce(error)
    const w = openModal()
    await w.get('#total').setValue('1')
    await submit(w)
    expect(mocks.showError).toHaveBeenCalledWith(message)
    expect(w.emitted('success')).toBeUndefined()
    expect(w.emitted('close')).toBeUndefined()
    expect(w.get('button[type="submit"]').attributes('disabled')).toBeUndefined()
  })
})

describe('withdrawal', () => {
  it('retains the balance check, notes, full precision and legacy payload', async () => {
    const w = openModal('subtract')
    expect(w.find('#bonus').exists()).toBe(false)
    await w.get('input').setValue('6')
    await submit(w)
    expect(mocks.showError).toHaveBeenCalledWith('admin.users.insufficientBalance')
    expect(mocks.post).not.toHaveBeenCalled()
    await w.get('form button').trigger('click')
    await w.get('textarea').setValue('test')
    expect(w.get('dd').text()).toBe('$0.00')
    await submit(w)
    expect(mocks.post).toHaveBeenCalledWith(`/admin/users/${user.id}/balance`, {
      balance: user.balance, operation: 'subtract', notes: 'test'
    })
  })
})
