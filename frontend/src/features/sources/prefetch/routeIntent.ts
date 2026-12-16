import type { Router } from 'vue-router'

const HOVER_DELAY_MS = 65
type Connection = EventTarget & { saveData?: boolean, effectiveType?: string }

function connection() {
  return (navigator as Navigator & { connection?: Connection }).connection
}

export function canPrefetch() {
  if (typeof document === 'undefined' || document.hidden || document.visibilityState !== 'visible' ||
      navigator.onLine === false) return false
  const network = connection()
  return !network?.saveData && network?.effectiveType !== 'slow-2g' && network?.effectiveType !== '2g'
}

function linkPath(anchor: HTMLAnchorElement, router: Router) {
  const href = anchor.getAttribute('href')?.trim()
  if (!href || href.startsWith('#') || href.startsWith('?') ||
      (anchor.target && anchor.target !== '_self') || anchor.relList.contains('external') ||
      anchor.matches('[download], [data-native-navigation], [data-no-prefetch], [aria-disabled="true"]') ||
      !/^https?:$/.test(anchor.protocol) || anchor.origin !== window.location.origin) return

  // RouterLink includes the history base in href. Never forward query parameters or fragments.
  const base = router.options.history.base
  const pathname = anchor.pathname
  if (base && !pathname.startsWith(base + '/')) return
  const path = pathname.slice(base.length).replace(/\/+$/, '') || '/'
  if (path !== router.currentRoute.value.path && !path.startsWith('//')) return path
}

interface IntentHandlers {
  warmRoute: (path: string) => boolean
  warmPlaza: () => void
  invalidate: (reason: 'pause' | 'reset') => void
  dispose: () => void
}

/** Delegation covers links created after the first navigation, including the mobile drawer. */
export function bindRouteIntent(router: Router, handlers: IntentHandlers) {
  const listeners = new AbortController()
  const options = { signal: listeners.signal, passive: true }
  let hovered: HTMLAnchorElement | undefined
  let timer: ReturnType<typeof setTimeout> | undefined

  function cancelHover() {
    clearTimeout(timer)
    timer = undefined
    hovered = undefined
  }

  function onIntent(event: PointerEvent | FocusEvent | TouchEvent) {
    const hover = event.type === 'pointerover'
    if (!canPrefetch() || event.defaultPrevented ||
        ('pointerType' in event && hover && event.pointerType === 'touch') ||
        (event.type === 'pointerdown' && 'button' in event && event.button !== 0) ||
        ('touches' in event && event.touches.length > 1) ||
        ('ctrlKey' in event && (event.ctrlKey || event.metaKey || event.altKey || event.shiftKey))) return
    const anchor = event.target instanceof Element ? event.target.closest('a[href]') : null
    if (hover && hovered && anchor === hovered) return
    cancelHover()
    if (!(anchor instanceof HTMLAnchorElement)) return
    const path = linkPath(anchor, router)
    if (!path || !handlers.warmRoute(path) || path !== '/model-plaza') return

    if (!hover) {
      handlers.warmPlaza()
      return
    }
    hovered = anchor
    timer = setTimeout(() => {
      if (canPrefetch() && anchor.isConnected && linkPath(anchor, router) === path) handlers.warmPlaza()
    }, HOVER_DELAY_MS)
  }

  function pauseIfNeeded() {
    if (!canPrefetch()) handlers.invalidate('pause')
  }

  document.addEventListener('pointerover', onIntent, options)
  document.addEventListener('pointerout', event => {
    if (hovered && !(event.relatedTarget instanceof Node && hovered.contains(event.relatedTarget))) cancelHover()
  }, options)
  document.addEventListener('pointercancel', cancelHover, options)
  document.addEventListener('pointerdown', onIntent, options)
  document.addEventListener('focusin', onIntent, options)
  document.addEventListener('touchstart', onIntent, options)
  document.addEventListener('visibilitychange', pauseIfNeeded, options)
  connection()?.addEventListener?.('change', pauseIfNeeded, options)
  window.addEventListener('offline', () => handlers.invalidate('pause'), options)
  window.addEventListener('storage', () => handlers.invalidate('reset'), options)
  window.addEventListener('pagehide', event => {
    if (event.persisted) handlers.invalidate('pause')
    else handlers.dispose()
  }, options)

  return { cancelHover, dispose: () => listeners.abort() }
}
