import { afterEach, describe, expect, it, vi } from 'vitest'
import { cancelDisclosure, collapseHeight, disposeDisclosure, expandHeight } from '../disclosureMotion'

function fixture() {
  const node = document.createElement('div')
  node.style.overflow = 'visible'
  Object.defineProperty(node, 'scrollHeight', { value: 300 })
  let height = 300
  let opacity = '1'
  vi.spyOn(node, 'getBoundingClientRect').mockImplementation(() => ({ height }) as DOMRect)
  vi.stubGlobal('getComputedStyle', () => ({ opacity }))
  vi.stubGlobal('matchMedia', () => ({ matches: false }))
  const animations: Array<{ onfinish: (() => void) | null; cancel: ReturnType<typeof vi.fn>; effect?: { getComputedTiming: () => { progress: number } } }> = []
  const animate = vi.fn(() => {
    const animation = { onfinish: null as (() => void) | null, cancel: vi.fn() }
    animations.push(animation)
    return animation as unknown as Animation
  })
  Object.defineProperty(node, 'animate', { value: animate })
  return { node, animate, animations, halfway() { height = 120; opacity = '0.4' } }
}

afterEach(() => { vi.restoreAllMocks(); vi.unstubAllGlobals() })

describe('Key settings disclosure motion', () => {
  it('keeps layout animated until completion, then restores natural height and overflow', () => {
    const { node, animate, animations } = fixture()
    const done = vi.fn()
    expandHeight(node, done)
    expect(animate.mock.calls[0]).toEqual([
      [{ height: '0px', opacity: 0 }, { height: '300px', opacity: 1 }],
      { duration: 220, easing: 'cubic-bezier(0.23, 1, 0.32, 1)', fill: 'both' }
    ])
    expect(done).not.toHaveBeenCalled()
    expect(node.style.overflow).toBe('hidden')
    animations[0].onfinish?.()
    expect(done).toHaveBeenCalledOnce()
    expect(animations[0].cancel).toHaveBeenCalledOnce()
    expect(node.style.overflow).toBe('visible')
    expect(node.style.height).toBe('')
  })

  it('reverses from the current height and opacity without completing the cancelled direction', () => {
    const f = fixture()
    const openingDone = vi.fn()
    const closingDone = vi.fn()
    expandHeight(f.node, openingDone)
    const staleFinish = f.animations[0].onfinish
    f.halfway()
    cancelDisclosure(f.node)
    collapseHeight(f.node, closingDone)
    expect(f.animate.mock.calls[1][0]).toEqual([
      { height: '120px', opacity: 0.4 }, { height: '0px', opacity: 0 }
    ])
    staleFinish?.()
    expect(openingDone).not.toHaveBeenCalled()
    expect(closingDone).not.toHaveBeenCalled()
    f.animations[1].onfinish?.()
    expect(closingDone).toHaveBeenCalledOnce()
    expect(f.node.style.overflow).toBe('visible')
  })

  it('discards a cancelled frame when no reversal follows and cleans up on unmount', async () => {
    const f = fixture()
    expandHeight(f.node, vi.fn())
    f.halfway()
    cancelDisclosure(f.node)
    await Promise.resolve()
    collapseHeight(f.node, vi.fn())
    expect(f.animate.mock.calls[1][0]).toEqual([
      { height: '300px', opacity: 1 }, { height: '0px', opacity: 0 }
    ])
    const finish = f.animations[1].onfinish
    disposeDisclosure(f.node)
    finish?.()
    expect(f.animations[1].cancel).toHaveBeenCalledOnce()
    expect(f.node.style.overflow).toBe('visible')
  })

  it('reopens smoothly when v-show hides the layout before cancelling a leave', () => {
    const f = fixture()
    const closingDone = vi.fn()
    collapseHeight(f.node, closingDone)
    f.animations[0].effect = { getComputedTiming: () => ({ progress: 0.6 }) }
    f.node.style.display = 'none'
    vi.spyOn(f.node, 'getBoundingClientRect').mockReturnValue({ height: 0 } as DOMRect)
    cancelDisclosure(f.node)
    f.node.style.display = ''
    expandHeight(f.node, vi.fn())
    expect(f.animate.mock.calls[1][0]).toEqual([
      { height: '120px', opacity: 0.4 }, { height: '300px', opacity: 1 }
    ])
    expect(closingDone).not.toHaveBeenCalled()
  })

  it('finishes without motion when the user requests reduced motion', () => {
    const f = fixture()
    vi.stubGlobal('matchMedia', () => ({ matches: true }))
    const done = vi.fn()
    expandHeight(f.node, done)
    expect(f.animate).not.toHaveBeenCalled()
    expect(done).toHaveBeenCalledOnce()
  })

  it('supports environments without Web Animations', () => {
    const node = document.createElement('div')
    const done = vi.fn()
    collapseHeight(node, done)
    expect(done).toHaveBeenCalledOnce()
  })
})
