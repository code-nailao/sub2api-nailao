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
    expect(postMessage).toHaveBeenCalledWith({type:'sources:welfare-appearance',color:'teal',mode:'system'}, 'https://bot.example')
  })
})
