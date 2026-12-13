import { describe, expect, it, vi } from 'vitest'
import { isWelfareEntry, sendWelfareAppearance } from '../welfare-embed'

describe('welfare appearance', () => {
  it('sends only visual state to the exact welfare frame', () => {
    const postMessage = vi.fn()
    const frame = {contentWindow:{postMessage}} as unknown as HTMLIFrameElement
    const state = {color:'teal',mode:'system',isDark:true,storageAvailable:true} as const
    for (const raw of ['https://bot.example/me', 'https://user@bot.example/me/main-entry', 'http://bot.example/me/main-entry', 'bad']) {
      expect(isWelfareEntry(raw)).toBe(false)
      sendWelfareAppearance(frame,raw,state)
    }
    sendWelfareAppearance(frame, 'https://bot.example/me/main-entry?test=1', state)
    expect(postMessage).toHaveBeenCalledTimes(1)
    expect(postMessage).toHaveBeenCalledWith({type:'sources:welfare-appearance',color:'teal',mode:'system',cornerRadius:8}, 'https://bot.example')
  })

  it.each([[0, 0], [12, 12], [17, 8], [-1, 8], [0.25, 8]])('sends a bounded site radius for %s', (radius, expected) => {
    const postMessage = vi.fn()
    const frame = { contentWindow: { postMessage } } as unknown as HTMLIFrameElement
    sendWelfareAppearance(frame, 'https://bot.example/me/main-entry', {
      color: 'tide-blue', mode: 'dark', isDark: true, storageAvailable: true,
    }, radius)
    expect(postMessage).toHaveBeenCalledWith({
      type: 'sources:welfare-appearance', color: 'tide-blue', mode: 'dark', cornerRadius: expected,
    }, 'https://bot.example')
  })
})
