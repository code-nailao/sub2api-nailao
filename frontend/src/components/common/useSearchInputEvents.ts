import { ref, shallowRef, watch } from 'vue'

// UInput writes its model back to the native field on every render. Echo the
// IME draft there without exposing it to filters, debounce timers or parents.
export function useSearchInputEvents(readValue: () => string, commit: (value: string) => void) {
  const searchInputRef = shallowRef<{ inputRef: HTMLInputElement | null } | null>(null)
  const displayValue = ref(readValue())
  let composing = false
  let committed: string | undefined

  watch(readValue, value => {
    if (!composing) displayValue.value = value
  })

  // Select can remove the field mid-composition. Its leaving DOM node may
  // still receive compositionend and input after the new field has mounted.
  watch(searchInputRef, (_field, previous) => {
    if (!previous) return
    composing = false
    committed = undefined
    displayValue.value = readValue()
  }, { flush: 'sync' })

  function currentInput(event: Event) {
    const input = searchInputRef.value?.inputRef
    return input && input === event.target ? input : null
  }

  function finishComposition(event: Event) {
    const input = currentInput(event)
    if (!composing || !input) return
    composing = false
    committed = input.value
    displayValue.value = committed
    commit(committed)
    // A later edit can legitimately repeat the same query after a parent reset.
    setTimeout(() => { committed = undefined }, 0)
  }

  const inputEvents = {
    onCompositionstart(event: Event) {
      if (currentInput(event)) composing = true
    },
    onCompositionend: finishComposition,
    // Some browsers finish composition with a change event.
    onChange: finishComposition,
    onInput(event: Event) {
      const input = currentInput(event)
      if (!input) return
      displayValue.value = input.value
      if (composing || (event as InputEvent).isComposing) return
      // Some browsers dispatch another input for the composition just committed.
      if (input.value !== committed) commit(input.value)
      committed = undefined
    }
  }

  return { searchInputRef, displayValue, inputEvents, isComposing: () => composing }
}
