// Some browsers send the IME's final Enter after compositionend, with only keyCode 229 left.
export function isImeKey(event: KeyboardEvent): boolean {
  return event.isComposing || event.keyCode === 229
}
