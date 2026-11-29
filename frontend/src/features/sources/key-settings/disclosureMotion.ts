// Browser-driven disclosure motion. Fields stay mounted; no timer or frame-rate cap.
const duration = 220
const easing = 'cubic-bezier(0.23, 1, 0.32, 1)'
type Frame = { height: number; opacity: number }
type Motion = { animation: Animation; overflow: string; from: Frame; to: Frame }
const running = new WeakMap<HTMLElement, Motion>()
const interrupted = new WeakMap<HTMLElement, Frame>()

function snapshot(node: HTMLElement): Frame {
  const motion = running.get(node)
  const progress = motion?.animation.effect?.getComputedTiming().progress
  // v-show can hide the element before leave-cancelled. Sample the animation,
  // whose eased progress remains valid when the hidden layout reads as zero.
  if (motion && progress != null) {
    return {
      height: motion.from.height + (motion.to.height - motion.from.height) * progress,
      opacity: motion.from.opacity + (motion.to.opacity - motion.from.opacity) * progress
    }
  }
  return {
    height: node.getBoundingClientRect().height,
    opacity: Number(getComputedStyle(node).opacity)
  }
}

export function disposeDisclosure(element: Element): void {
  const node = element as HTMLElement
  const motion = running.get(node)
  if (motion) {
    running.delete(node)
    motion.animation.onfinish = null
    motion.animation.cancel()
    node.style.overflow = motion.overflow
  }
  interrupted.delete(node)
}

export function cancelDisclosure(element: Element): void {
  const node = element as HTMLElement
  if (!running.has(node)) return
  const frame = snapshot(node)
  disposeDisclosure(node)
  interrupted.set(node, frame)
  // Vue starts a reversed transition in the same tick. Discard orphan snapshots.
  queueMicrotask(() => {
    if (interrupted.get(node) === frame) interrupted.delete(node)
  })
}

function play(element: Element, opening: boolean, done: () => void): void {
  const node = element as HTMLElement
  const start = running.has(node) ? snapshot(node) : interrupted.get(node)
  disposeDisclosure(node)
  if (typeof node.animate !== 'function' ||
      window.matchMedia?.('(prefers-reduced-motion: reduce)').matches) {
    done()
    return
  }
  const fullHeight = node.scrollHeight
  const overflow = node.style.overflow
  node.style.overflow = 'hidden'
  const from = start ?? { height: opening ? 0 : fullHeight, opacity: opening ? 0 : 1 }
  const to = { height: opening ? fullHeight : 0, opacity: opening ? 1 : 0 }
  const animation = node.animate([
    { height: `${from.height}px`, opacity: from.opacity },
    { height: `${to.height}px`, opacity: to.opacity }
  ], { duration, easing, fill: 'both' })
  running.set(node, { animation, overflow, from, to })
  animation.onfinish = () => {
    if (running.get(node)?.animation !== animation) return
    // Vue hides a leaving panel before releasing its final animation frame.
    done()
    disposeDisclosure(node)
  }
}

export const expandHeight = (element: Element, done: () => void): void => play(element, true, done)
export const collapseHeight = (element: Element, done: () => void): void => play(element, false, done)
