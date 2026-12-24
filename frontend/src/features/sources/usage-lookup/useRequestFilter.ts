import { computed, ref, type Ref } from 'vue'
import { parseUsageSearch, validPrefixRange } from './query'

// Keep drafts separate from committed list parameters. Changing a draft must
// never change the next page, an export, charts, error logs or a cleanup job.
export function useRequestFilter(start: Ref<string>, end: Ref<string>) {
  const draft = ref('')
  const applied = ref('')
  const error = ref<'invalidRequestId' | 'shortPrefix' | ''>('')
  const prefix = computed(() => applied.value.startsWith('^'))
  const rangeInvalid = computed(() => prefix.value && !validPrefixRange(start.value, end.value))
  const params = computed(() => {
    if (!applied.value) return {}
    return prefix.value ? { request_prefix: applied.value.slice(1) } : { request_id: applied.value }
  })

  function edit(value: string) {
    draft.value = value
    error.value = ''
  }

  function submit(value: string) {
    const result = parseUsageSearch(value)
    if (result.error) {
      error.value = result.error
      return
    }
    edit((result.prefix ? '^' : '') + result.id)
    return result
  }

  function reset() {
    edit('')
    applied.value = ''
  }

  return { draft, applied, error, params, rangeInvalid, edit, submit, reset }
}
