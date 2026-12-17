import { computed, onScopeDispose, ref, shallowRef } from 'vue'
import { invoicesAPI, type InvoiceQuote, type Order } from '@/api/invoices'
import { useSupportAccess } from '../console/useSupportAccess'
import { parseCents } from './estimate/estimate'
import { serviceItems, validMinimumCents } from './policy/rules'
import { useInvoiceTermsText } from './invoiceTermsText'

type Buyer = InvoiceQuote['headers'][number]
type Choice = InvoiceQuote['options'][number]
type Selection = string | number | boolean | null | undefined

function decimal(cents: number) {
  const digits = String(cents).padStart(3, '0')
  return digits.slice(0, -2) + '.' + digits.slice(-2)
}

// Allow a pasted, formatted CNY amount, but never truncate or round user input.
function normalize(input: string) {
  const raw = input.trim().replace(/^[¥￥]\s*/, '')
  return /^\d{1,3}(,\d{3})+(\.\d{0,2})?$/.test(raw) ? raw.replace(/,/g, '') : raw
}

function sameTerms(a: Choice, b: Choice) {
  return a.category === b.category && a.item === b.item && a.tax_bps === b.tax_bps &&
    (a.fee_bps ?? 0) === (b.fee_bps ?? 0)
}

export function useInvoiceQuote(orders: () => Order[], copyText: (key: string, args?: Record<string, string>) => string) {
  const { taxRate } = useInvoiceTermsText()
  const { handleAccessError } = useSupportAccess()
  const quote = shallowRef<InvoiceQuote>()
  const loading = ref(false)
  const error = ref<'loadError' | 'noQuote' | 'quoteChanged' | 'balanceChanged' | 'unknownResult'>()
  const changed = ref(false)
  const email = ref('')
  const buyer = shallowRef<Buyer>()
  const selected = shallowRef<Choice>()
  const amount = ref('')
  const customItem = ref(false)
  const maximum = computed(() => orders().reduce((n, o) => n + (o.remaining_cents ?? o.paid_cents), 0))
  const cents = computed(() => parseCents(amount.value))
  const validation = computed(() => {
    if (!amount.value || cents.value === 0) return 'amountRequired'
    if (cents.value === undefined) return 'amountFormat'
    return cents.value > maximum.value ? 'amountExceeded' : ''
  })
  const current = computed(() => !validation.value && !error.value && !loading.value &&
    quote.value !== undefined && quote.value.amount_cents === cents.value)
  // A small amount is still quotable. A prior quote's flag only describes its own amount.
  const belowMinimum = computed(() => cents.value !== undefined && !!quote.value &&
    (cents.value < (quote.value.minimum_amount_cents ?? 0) ||
      (quote.value.amount_cents === cents.value && quote.value.below_minimum === true)))
  let preferredId: number | undefined
  let pending: AbortController | undefined
  let timer: ReturnType<typeof setTimeout> | undefined

  // A customer chooses a category, service and, only if needed, a rate.
  // Equivalent user-facing options do not expose the private issuer routing.
  const available = computed(() => (quote.value?.options ?? []).filter((row, index, all) =>
    (row.category === 'normal' || buyer.value?.kind === 'company') &&
    all.findIndex(other => sameTerms(row, other)) === index))
  const categories = computed(() => (['normal', 'special'] as const)
    .filter(category => available.value.some(row => row.category === category))
    .map(value => ({ value, label: copyText(value === 'normal' ? 'vatNormal' : 'vatSpecial') })))
  const inCategory = computed(() => available.value.filter(row => row.category === selected.value?.category))
  const items = computed(() => {
    const list = [...new Set(inCategory.value.map(row => row.item))].map(value => ({ value, label: value }))
    // Numeric sentinel cannot collide with a configured project name.
    return [...list, { value: -1, label: copyText('otherItem') }]
  })
  const rates = computed(() => inCategory.value.filter(row => row.item === selected.value?.item)
    .map(row => ({
      value: row.rule_id,
      label: copyText('rateOption', { fee: (row.fee_bps ?? 0) / 100 + '%', rate: taxRate(row.tax_bps) })
    })))

  function preferred(rows: Choice[]) {
    return rows.find(row => row.item === serviceItems[0]) ?? rows[0]
  }

  function chooseBuyer(id: Selection) {
    const profile = quote.value?.headers.find(row => row.id === id)
    buyer.value = profile
    email.value = profile?.email ?? ''
    if (!available.value.some(row => row.rule_id === selected.value?.rule_id)) {
      const normal = available.value.filter(row => row.category === 'normal')
      selected.value = normal.find(row => row.item === selected.value?.item) ?? preferred(normal) ?? available.value[0]
    }
  }

  function select(field: 'category' | 'item' | 'rule_id', value: Selection) {
    if (field === 'item' && value === -1) {
      customItem.value = true
      return
    }
    customItem.value = false
    const rows = field === 'category' ? available.value : inCategory.value
    const matches = rows.filter(row => row[field] === value)
    const last = selected.value
    selected.value = matches.find(row => row.item === last?.item)
      ?? matches.find(row => row.tax_bps === last?.tax_bps && row.fee_bps === last.fee_bps)
      ?? preferred(matches) ?? last
  }

  function cancel() {
    clearTimeout(timer)
    pending?.abort()
    pending = undefined
    loading.value = false
  }
  onScopeDispose(cancel)

  function edit(value: string) {
    if (error.value) return
    const next = normalize(value)
    if (amount.value === next) return
    cancel()
    amount.value = next
    if (validation.value || cents.value === quote.value?.amount_cents) return
    loading.value = true
    timer = setTimeout(() => { void load() }, 240)
  }

  function useAll() {
    edit(decimal(maximum.value))
  }

  function formatAmount() {
    if (!validation.value && cents.value !== undefined) amount.value = decimal(cents.value)
  }

  async function load(preferred?: number) {
    if (preferred !== undefined) preferredId = preferred
    cancel()
    if (validation.value || cents.value === undefined || error.value === 'unknownResult') return
    const requested = cents.value
    const request = new AbortController()
    pending = request
    loading.value = true
    error.value = undefined
    const rows = orders()
    try {
      const result = await invoicesAPI.preview(rows.map(row => row.id), request.signal,
        requested === maximum.value ? undefined : requested)
      if (request.signal.aborted) return
      if ((result.minimum_amount_cents !== undefined && !validMinimumCents(result.minimum_amount_cents)) ||
          (result.below_minimum !== undefined && typeof result.below_minimum !== 'boolean')) {
        error.value = 'loadError'
        return
      }
      const byId = new Map(result.lines.map(row => [row.id, row]))
      if (!rows.length || byId.size !== rows.length || result.lines.length !== rows.length ||
          result.amount_cents !== requested || (result.max_amount_cents ?? result.amount_cents) !== maximum.value ||
          !rows.every(row => {
            const line = byId.get(row.id)
            return line?.paid_cents === row.paid_cents && line.order_no === row.order_no &&
              (line.remaining_cents ?? line.paid_cents) === (row.remaining_cents ?? row.paid_cents)
          })) {
        error.value = 'noQuote'
        return
      }
      const previous = buyer.value
      const recipient = email.value
      const last = selected.value
      const target = result.headers.find(row => row.id === (preferredId ?? previous?.id))
        ?? result.headers.find(row => row.is_default) ?? result.headers[0]
      const match = last && (result.options.find(row => sameTerms(row, last)) ??
        result.options.find(row => row.category === last.category && row.item === last.item))
      changed.value = !!last && (!match || !sameTerms(last, match))
      quote.value = result
      selected.value = match
      chooseBuyer(target?.id)
      if (target && previous?.id === target.id && (previous.email === target.email || previous.email !== recipient)) {
        email.value = recipient
      }
      preferredId = undefined
    } catch (failure) {
      if (request.signal.aborted || handleAccessError(failure)) return
      const { status, reason } = failure as { status?: number, reason?: string }
      error.value = status === 409 || reason === 'INVOICE_AMOUNT_INVALID' ? 'noQuote' : 'loadError'
    } finally {
      if (pending === request) {
        pending = undefined
        loading.value = false
      }
    }
  }

  function start() {
    preferredId = undefined
    changed.value = false
    customItem.value = false
    error.value = undefined
    quote.value = undefined
    buyer.value = undefined
    selected.value = undefined
    email.value = ''
    amount.value = decimal(maximum.value)
    if (!Number.isSafeInteger(maximum.value) || maximum.value <= 0) {
      error.value = 'noQuote'
      return
    }
    return load()
  }

  return {
    quote, loading, error, changed, email, buyer, selected, categories, items, rates, chooseBuyer, select,
    customItem, amount, cents, maximum, validation, current, belowMinimum, edit, useAll, formatAmount, start, load, cancel
  }
}
