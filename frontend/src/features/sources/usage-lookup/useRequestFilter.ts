import { computed, ref, type Ref } from 'vue'
import { parseUsageSearch, validPrefixRange } from './query'

// Keep drafts separate from committed list parameters. Changing a draft must
// never change the next page, an export, charts, error logs or a cleanup job.
export function useRequestFilter(start: Ref<string>, end: Ref<string>) {
  const draft = ref('')
  const mode = ref<'exact' | 'prefix'>('exact')
  const applied = ref('')
  const error = ref<'invalidRequestId' | 'shortPrefix' | ''>('')
  const prefix = computed(() => applied.value.startsWith('^'))
  const rangeInvalid = computed(() => prefix.value && !validPrefixRange(start.value, end.value))
  const params = computed(() => {
    if (!applied.value) return {}
    return prefix.value ? { request_prefix: applied.value.slice(1) } : { request_id: applied.value }
  })

  function edit(value: string) {
    if (/^[=^]/.test(value)) mode.value = value.startsWith('^') ? 'prefix' : 'exact'
    draft.value = value
    error.value = ''
  }

  function chooseMode(value: 'exact' | 'prefix') {
    mode.value = value
    draft.value = draft.value.replace(/^[=^]/, '')
    error.value = ''
  }

  function editing(committed = applied.value) {
    return Boolean(error.value) || (mode.value === 'prefix' ? '^' : '') + draft.value !== committed
  }

  function submit(value: string) {
    const result = parseUsageSearch(value, mode.value)
    if (result.error) {
      error.value = result.error
      return
    }
    chooseMode(result.prefix ? 'prefix' : 'exact')
    edit(result.id)
    return result
  }

  function commit() {
    applied.value = (mode.value === 'prefix' ? '^' : '') + draft.value
  }

  function reset() {
    chooseMode('exact')
    edit('')
    applied.value = ''
  }

  return { draft, mode, applied, error, params, rangeInvalid, edit, chooseMode, editing, submit, commit, reset }
}
