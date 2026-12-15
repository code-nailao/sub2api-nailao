/** Keep native Tab and activation behavior. Arrow keys only move focus within one set. */
export function focusFilterOption(event: KeyboardEvent) {
  if (event.isComposing || event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) return
  if (!['ArrowLeft', 'ArrowRight', 'Home', 'End'].includes(event.key)) return
  const target = event.target
  if (!(target instanceof HTMLButtonElement)) return
  const group = target.closest('fieldset, [role="group"]')
  if (!group || !(event.currentTarget as HTMLElement).contains(group)) return
  const buttons = Array.from(group.querySelectorAll<HTMLButtonElement>('button:enabled'))
  const index = buttons.indexOf(target)
  if (index < 0) return
  const next = event.key === 'Home' ? 0 : event.key === 'End' ? buttons.length - 1
    : (index + (event.key === 'ArrowLeft' ? -1 : 1) + buttons.length) % buttons.length
  event.preventDefault()
  buttons[next].focus()
}
