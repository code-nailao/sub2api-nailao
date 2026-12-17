import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'

import RedeemView from '../RedeemView.vue'

const { generateCodes, copyCodes, batchDelete } = vi.hoisted(() => ({
  generateCodes: vi.fn(), copyCodes: vi.fn(), batchDelete: vi.fn(),
}))
const { listRedeemCodes, batchUpdateRedeemCodes, getAllGroups, showSuccess, showError, showInfo } =
  vi.hoisted(() => ({
    listRedeemCodes: vi.fn(),
    batchUpdateRedeemCodes: vi.fn(),
    getAllGroups: vi.fn(),
    showSuccess: vi.fn(),
    showError: vi.fn(),
    showInfo: vi.fn()
  }))

vi.mock('@/api/admin', () => ({
  adminAPI: {
    redeem: {
      list: listRedeemCodes,
      generate: generateCodes,
      delete: vi.fn(),
      batchDelete,
      batchUpdate: batchUpdateRedeemCodes,
      exportCodes: vi.fn()
    },
    groups: {
      getAll: getAllGroups
    }
  }
}))

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({
    showSuccess,
    showError,
    showInfo
  })
}))

vi.mock('@/composables/useClipboard', () => ({
  useClipboard: () => ({
    copyToClipboard: copyCodes
  })
}))

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return {
    ...actual,
    useI18n: () => ({
      locale: 'en',
      t: (key: string) => key
    })
  }
})

const DataTableStub = {
  props: ['columns', 'data'],
  template: `
    <table>
      <thead>
        <tr>
          <th v-for="column in columns" :key="column.key">
            <slot :name="'header-' + column.key" :column="column">{{ column.label }}</slot>
          </th>
        </tr>
      </thead>
      <tbody>
        <tr v-for="row in data" :key="row.id">
          <td v-for="column in columns" :key="column.key">
            <slot :name="'cell-' + column.key" :row="row" :value="row[column.key]">
              {{ row[column.key] }}
            </slot>
          </td>
        </tr>
      </tbody>
    </table>
  `
}

const SelectStub = {
  props: ['modelValue', 'options'],
  emits: ['update:modelValue', 'change'],
  setup(props: { options: Array<{ value: unknown; label: string }> }, { emit }: { emit: (event: string, ...args: unknown[]) => void }) {
    const onChange = (event: Event) => {
      const raw = (event.target as HTMLSelectElement).value
      const option = props.options.find((item) => String(item.value ?? '') === raw)
      const value = option ? option.value : raw
      emit('update:modelValue', value)
      emit('change', value, option ?? null)
    }
    return { onChange }
  },
  template: `
    <select v-bind="$attrs" :value="modelValue ?? ''" @change="onChange">
      <option v-for="option in options" :key="String(option.value ?? '')" :value="option.value ?? ''">
        {{ option.label }}
      </option>
    </select>
  `
}

describe('admin RedeemView batch operations', () => {
  beforeEach(() => {
    localStorage.clear()
    document.body.innerHTML = ''

    listRedeemCodes.mockReset()
    generateCodes.mockReset()
    copyCodes.mockReset()
    batchDelete.mockReset()
    batchUpdateRedeemCodes.mockReset()
    getAllGroups.mockReset()
    showSuccess.mockReset()
    showError.mockReset()
    showInfo.mockReset()

    listRedeemCodes.mockResolvedValue({
      items: [
        {
          id: 1,
          code: 'CODE-1',
          type: 'balance',
          value: 10,
          status: 'unused',
          used_by: null,
          used_at: null,
          created_at: '2026-01-01T00:00:00Z',
          expires_at: null
        },
        {
          id: 2,
          code: 'CODE-2',
          type: 'balance',
          value: 20,
          status: 'unused',
          used_by: null,
          used_at: null,
          created_at: '2026-01-01T00:00:00Z',
          expires_at: null
        }
      ],
      total: 2,
      page: 1,
      page_size: 20,
      pages: 1
    })
    batchUpdateRedeemCodes.mockResolvedValue({ updated: 1, message: 'ok' })
    getAllGroups.mockResolvedValue([])
  })

  async function mountView() {
    const wrapper = mount(RedeemView, {
      attachTo: document.body,
      global: {
        stubs: {
          AppLayout: { template: '<div><slot /></div>' },
          TablePageLayout: {
            template: '<div><slot name="filters" /><slot name="table" /><slot name="pagination" /></div>'
          },
          DataTable: DataTableStub,
          Pagination: true,
          ConfirmDialog: true,
          Select: SelectStub,
          GroupBadge: true,
          GroupOptionItem: true,
          Icon: true,
          Teleport: true
        }
      }
    })

    await flushPromises()
    return wrapper
  }

  it('keeps invoice entries read-only even when a mixed page is selected in full', async () => {
    listRedeemCodes.mockResolvedValueOnce({ total: 3, items: [
      { id: 1, type: 'invoice_fee', status: 'used', code: 'INTERNAL-A', notes: '#42', value: -1.25 },
      { id: 2, type: 'invoice_refund', status: 'unused', code: 'INTERNAL-B', notes: 'private', value: 1.25 },
      { id: 3, type: 'balance', status: 'unused', code: 'TEST-CODE', value: 1 },
    ] })
    const wrapper = await mountView()
    const [fee, refund, code] = wrapper.findAll('tbody tr')
    expect(fee.text()).toContain('common.invoiceFee #42')
    expect(fee.get('.tabular-nums').text()).toBe('-¥1.25')
    expect(fee.get('.tabular-nums').classes()).toContain('text-red-600')
    expect(refund.text()).toContain('common.invoiceRefund')
    expect(refund.get('.tabular-nums').text()).toBe('+¥1.25')
    expect(refund.get('.tabular-nums').classes()).toContain('text-emerald-600')
    for (const row of [fee, refund]) {
      expect(row.html()).not.toMatch(/INTERNAL|private|redeem.status|redeem.types|neverExpires/)
      expect(row.find('button, input, code').exists()).toBe(false)
    }
    expect(code.text()).toContain('TEST-CODE')
    await wrapper.get('[data-test="select-all-codes"]').setValue(true)
    await wrapper.get('[data-test="batch-update-open"]').trigger('click')
    await wrapper.get('[data-test="batch-field-notes"]').setValue(true)
    await wrapper.get('[data-test="batch-notes-input"]').setValue('test')
    await wrapper.get('[data-test="batch-update-form"]').trigger('submit')
    await flushPromises()
    expect(batchUpdateRedeemCodes).toHaveBeenCalledWith([3], { notes: 'test' })
    wrapper.unmount()
  })

  it('excludes invoice entries from generation and deletion of unused codes', async () => {
    const items = [
      { id: 1, type: 'invoice_fee', status: 'unused', value: -1 },
      { id: 2, type: 'invoice_refund', status: 'unused', value: 1 },
    ]
    listRedeemCodes.mockResolvedValue({ items, total: items.length })
    const wrapper = await mountView()
    expect(wrapper.get('[data-test="select-all-codes"]').attributes('disabled')).toBeDefined()
    await wrapper.get('select[aria-label="common.status"]').setValue('unused')
    await flushPromises()
    await wrapper.findAll('button').find(b => b.text() === 'admin.redeem.deleteAllUnused')!.trigger('click')
    listRedeemCodes.mockResolvedValueOnce({ items: [
      ...items, { id: 3, type: 'balance', status: 'unused', value: 1 },
    ] })
    batchDelete.mockResolvedValueOnce({ deleted: 1 })
    wrapper.findAllComponents({ name: 'ConfirmDialog' }).find(dialog => dialog.props('show'))!.vm.$emit('confirm')
    await flushPromises()
    expect(batchDelete).toHaveBeenCalledWith([3])
    await wrapper.findAll('button').find(b => b.text() === 'admin.redeem.generateCodes')!.trigger('click')
    expect(wrapper.findAll('form select option').map(option => option.attributes('value')))
      .toEqual(['balance', 'concurrency', 'subscription', 'invitation'])
    generateCodes.mockResolvedValueOnce(items)
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(showError).toHaveBeenCalledWith('admin.redeem.failedToGenerate')
    expect(wrapper.find('textarea').exists()).toBe(false)
    wrapper.unmount()
  })

  it('validates the batch size and copies all 1000 generated codes', async () => {
    const wrapper = await mountView()
    const open = () => wrapper.findAll('button').find(b => b.text() === 'admin.redeem.generateCodes')!.trigger('click')
    await open()
    const count = () => wrapper.get<HTMLInputElement>('#redeem-count')
    const submit = () => wrapper.get<HTMLButtonElement>('form button[type="submit"]').element
    expect(count().element.value).toBe('1')
    for (const value of ['', '-1', '0', '2.5', '1001']) {
      await count().setValue(value)
      expect(count().element.checkValidity()).toBe(false)
      expect(submit().disabled).toBe(true)
      await wrapper.get('form').trigger('submit')
    }
    expect(generateCodes).not.toHaveBeenCalled()
    for (const value of ['1', '100', '101', '500', '1000']) {
      await count().setValue(value)
      expect(count().element.checkValidity()).toBe(true)
      expect(submit().disabled).toBe(false)
    }
    expect(wrapper.get('form').text()).toContain('admin.redeem.batchTotal')
    const codes = Array.from({ length: 1000 }, (_, i) => ({ code: `TEST-${i}` }))
    generateCodes.mockResolvedValueOnce(codes)
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(generateCodes).toHaveBeenCalledWith(1000, 'balance', 10, undefined, undefined, undefined)
    const all = codes.map(c => c.code).join('\n')
    expect(wrapper.get<HTMLTextAreaElement>('textarea').element.value).toBe(all)
    await wrapper.findAll('button').find(b => b.text() === 'admin.redeem.copyAll')!.trigger('click')
    expect(copyCodes).toHaveBeenCalledWith(all, 'admin.redeem.copied')
    await wrapper.get('button[aria-label="common.close"]').trigger('click')
    await open()
    expect(count().element.value).toBe('1')
    wrapper.unmount()
  })

  it('submits only checked fields for selected redeem codes', async () => {
    const wrapper = await mountView()
    await wrapper.findAll('[data-test="select-code"]')[0].setValue(true)
    await wrapper.get('[data-test="batch-update-open"]').trigger('click')
    await flushPromises()

    await wrapper.get('[data-test="batch-field-status"]').setValue(true)
    await wrapper.get('[data-test="batch-status-select"]').setValue('disabled')
    await wrapper.get('[data-test="batch-field-notes"]').setValue(true)
    await wrapper.get('[data-test="batch-notes-input"]').setValue('maintenance')
    await wrapper.get('[data-test="batch-update-form"]').trigger('submit')
    await flushPromises()

    expect(batchUpdateRedeemCodes).toHaveBeenCalledWith([1], {
      status: 'disabled',
      notes: 'maintenance'
    })
    expect(showSuccess).toHaveBeenCalledWith('admin.redeem.batchUpdateSuccess')
  })
})
