import { beforeEach, describe, expect, it, vi } from 'vitest'
import { create, update } from '../keys'

const { post, put } = vi.hoisted(() => ({ post: vi.fn(), put: vi.fn() }))
vi.mock('../client', () => ({ apiClient: { post, put } }))

describe('native Key DeepSeek tool mode transport', () => {
  beforeEach(() => {
    post.mockReset().mockResolvedValue({ data: { id: 7 } })
    put.mockReset().mockResolvedValue({ data: { id: 7 } })
  })

  it.each(['inherit', 'enabled', 'disabled'] as const)('sends the %s mode in the Key creation request', async mode => {
    await create('DeepSeek key', 42, undefined, undefined, undefined, undefined, undefined, undefined, mode)
    expect(post).toHaveBeenCalledOnce()
    expect(post).toHaveBeenCalledWith('/keys', { name: 'DeepSeek key', group_id: 42, deepseek_tool_mode: mode })
    expect(put).not.toHaveBeenCalled()
  })

  it('omits the tool mode for ordinary keys', async () => {
    await create('Ordinary key', 43)
    expect(post).toHaveBeenCalledWith('/keys', { name: 'Ordinary key', group_id: 43 })
  })

  it('updates the override on an existing Key', async () => {
    await update(7, { deepseek_tool_mode: 'disabled' })
    expect(put).toHaveBeenCalledWith('/keys/7', { deepseek_tool_mode: 'disabled' })
  })
})
