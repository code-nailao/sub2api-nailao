import { fitGroupRows } from './groupRows'

export type GroupRowsLayout = ReturnType<typeof fitGroupRows>

/** Measure a complete, inert copy of the row, never its collapsed visible subset. */
export function observeGroupRows(
  container: HTMLElement,
  measure: HTMLElement,
  moreLabel: (hiddenCount: number) => string,
  onChange: (layout: GroupRowsLayout) => void,
): () => void {
  const view = container.ownerDocument.defaultView
  const leading = measure.querySelector<HTMLElement>('[data-row-leading]')
  const more = measure.querySelector<HTMLElement>('[data-row-more]')
  if (!view || !leading || !more) return () => {}

  let disposed = false
  let frame = 0
  let previous = ''

  function update() {
    frame = 0
    if (disposed || !view || !leading || !more) return
    const width = measure.getBoundingClientRect().width
    const gap = parseFloat(view.getComputedStyle(measure).columnGap) || 0
    const groups = Array.from(measure.querySelectorAll<HTMLElement>('[data-row-id]'))
      .map((element) => ({
        id: Number(element.dataset.rowId),
        width: element.getBoundingClientRect().width,
      }))
    const selected = measure.dataset.selectedId
    const result = fitGroupRows({
      width,
      gap,
      leadingWidth: leading.getBoundingClientRect().width,
      groups,
      selectedId: selected && selected !== 'all' ? Number(selected) : 'all',
      moreWidth(hiddenCount) {
        more.textContent = moreLabel(hiddenCount)
        return more.getBoundingClientRect().width
      },
    })
    const signature = JSON.stringify(result)
    if (signature !== previous) {
      previous = signature
      onChange(result)
    }
  }

  function schedule() {
    if (!disposed && !frame && view) frame = view.requestAnimationFrame(update)
  }

  const resize = typeof ResizeObserver === 'undefined' ? null : new ResizeObserver(schedule)
  resize?.observe(container)
  const mutations = new MutationObserver((records) => {
    // Setting the measurement label is our own write, not a catalog change.
    if (records.some((record) => !more.contains(record.target))) schedule()
  })
  mutations.observe(measure, { childList: true, characterData: true, attributes: true, subtree: true })
  const fonts = container.ownerDocument.fonts
  void fonts?.ready.then(schedule)
  fonts?.addEventListener('loadingdone', schedule)
  view.addEventListener('resize', schedule)
  schedule()

  return () => {
    disposed = true
    if (frame) view.cancelAnimationFrame(frame)
    resize?.disconnect()
    mutations.disconnect()
    fonts?.removeEventListener('loadingdone', schedule)
    view.removeEventListener('resize', schedule)
  }
}
