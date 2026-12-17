import { computed, onScopeDispose, ref, shallowRef } from 'vue'
import { invoicesAPI, type InvoiceQuote, type Order } from '@/api/invoices'
import { useInvoiceTermsText } from './invoiceTermsText'
import { useSupportAccess } from '../console/useSupportAccess'

type Buyer = InvoiceQuote['headers'][number]
type Selection = string | number | boolean | null | undefined

/** All prices come from the same preview. Changing an option never generates a new charge. */
export function useInvoiceQuote(orders: () => Order[]) {
  const { termsText, sellerName } = useInvoiceTermsText()
  const { handleAccessError } = useSupportAccess()
  const quote = shallowRef<InvoiceQuote>()
  const loading = ref(false)
  const error = ref<'loadError' | 'noQuote' | 'quoteChanged' | 'balanceChanged' | 'unknownResult'>()
  const changed = ref(false)
  let preferredId: number | undefined
  const email = ref('')
  const buyer = shallowRef<Buyer>()
  const selected = shallowRef<InvoiceQuote['options'][number]>()
  let pending: AbortController | undefined

  const available = computed(() => (quote.value?.options ?? []).filter(option =>
    option.category === 'normal' || buyer.value?.kind === 'company'))
  const sellers = computed(() => [...new Set(available.value.map(row => row.seller))]
    .map(value => ({ value, label: sellerName(value) })))
  const categories = computed(() => [...new Set(available.value
    .filter(row => row.seller === selected.value?.seller).map(row => row.category))]
    .map(value => ({ value, label: termsText.value.category[value] })))
  const items = computed(() => available.value.filter(row =>
    row.seller === selected.value?.seller && row.category === selected.value.category
  ).map(row => ({ value: row.rule_id, label: row.item })))

  function chooseBuyer(id: Selection) {
    const profile = quote.value?.headers.find(row => row.id === id)
    buyer.value = profile
    email.value = profile?.email ?? ''
    if (!available.value.some(row => row.rule_id === selected.value?.rule_id)) {
      selected.value = available.value.find(row => row.seller === selected.value?.seller && row.category === 'normal')
        ?? available.value.find(row => row.category === 'normal')
    }
  }

  function select(field: 'seller' | 'category' | 'rule_id', value: Selection) {
    const current = selected.value
    if (!current) return
    const matches = available.value.filter(row => row[field] === value &&
      (field === 'seller' || row.seller === current.seller))
    // Never carry a rate over from a different item or seller.
    selected.value = matches.find(row => row.category === current.category && row.item === current.item)
      ?? matches.find(row => row.category === current.category)
      ?? matches.find(row => row.item === current.item)
      ?? matches[0] ?? current
  }

  function cancel() {
    pending?.abort()
    pending = undefined
    loading.value = false
  }
  onScopeDispose(cancel)

  async function load(preferred?: number) {
    if (preferred !== undefined) preferredId = preferred
    cancel()
    const request = new AbortController()
    pending = request
    loading.value = true
    error.value = undefined
    const rows = orders()
    try {
      const result = await invoicesAPI.preview(rows.map(row => row.id), request.signal)
      if (request.signal.aborted) return
      const byId = new Map(result.lines.map(row => [row.id, row]))
      if (!rows.length || byId.size !== rows.length || !rows.every(row => {
        const line = byId.get(row.id)
        return line?.paid_cents === row.paid_cents && line.order_no === row.order_no
      })) {
        error.value = 'noQuote'
        return
      }
      const previous = buyer.value
      const recipient = email.value
      const last = selected.value
      const target = result.headers.find(row => row.id === (preferredId ?? previous?.id))
        ?? result.headers.find(row => row.is_default) ?? result.headers[0]
      // Identifiers are scoped to a settings revision. Keep the actual choice
      // through unrelated rule edits, never carry forward the old fee.
      const match = result.options.find(row => row.seller === last?.seller &&
        row.category === last.category && row.item === last.item)
      changed.value = !!last && (!match || last.tax_bps !== match.tax_bps || last.fee_cents !== match.fee_cents)
      quote.value = result
      selected.value = match
      chooseBuyer(target?.id)
      if (target && previous?.id === target.id && (previous.email === target.email || previous.email !== recipient)) {
        email.value = recipient
      }
      preferredId = undefined
    } catch (failure) {
      if (request.signal.aborted || handleAccessError(failure)) return
      error.value = (failure as { status?: number })?.status === 409 ? 'noQuote' : 'loadError'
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
    quote.value = undefined
    buyer.value = undefined
    selected.value = undefined
    email.value = ''
    return load()
  }

  return { quote, loading, error, changed, email, buyer, selected, sellers, categories, items, chooseBuyer, select, start, load, cancel }
}
