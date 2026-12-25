let session: typeof import('../../internal/portal/web/session.js') | undefined
export const guardMessage = '升级守护期间，检测暂停，页面只读。可以查看记录或找回原请求，解除守护后请刷新页面。'

const messages: Record<string, string> = {
  admin_login_required: '请先登录主站后查看检测记录。',
  admin_required: '当前账号没有管理员权限。',
  plan_owner_required: '只有创建该计划的管理员可以修改配置。',
  unsupported_model: '该检测型号不可用，请重新载入配置并选择可用型号。',
  main_identity_unavailable: '登录状态暂时无法核验，请稍后重试。',
  settings_changed: '配置或型号已变化，请刷新页面后核对。',
  model_refresh_required: '检测型号已更新，请刷新页面后查看分型号记录。',
  model_guard_active: guardMessage,
  key_limits_need_review: '检测限额仍待核对，计划保持暂停。请核对主站 Key 的每日限额和总额度，不要重复提交改动。',
  monitor_key_unavailable: '检测密钥不可用，请检查所属分组、额度和有效期。',
  test_in_progress: '该项检测正在进行，请等待现有任务完成。',
  key_creation_needs_review: '密钥创建结果待核对，请重新载入配置，不要重复创建。',
  record_unavailable: '这条记录已过期或结果尚未就绪。',
  invalid_settings: '请检查检测间隔、模型和额度设置。',
}

export class MonitorError extends Error {
  constructor(public status: number, public code: string) {
    super(messages[code] || '操作暂未完成，请稍后重试。')
  }
}

async function sessionModule() {
  try {
    session ??= await import('../../internal/portal/web/session.js')
    await session.currentToken()
    return session
  } catch {
    throw new MonitorError(401, 'admin_login_required')
  }
}

async function authenticatedRequest(path: string, options: { method?: string; body?: unknown } = {}) {
  const auth = await sessionModule()
  try {
    return await auth.authorizedJSON(path, options)
  } catch {
    try {
      if (!auth.isCurrentSession()) throw new Error('logged out')
    } catch { throw new MonitorError(401, 'admin_login_required') }
    throw new MonitorError(503, 'operation_failed')
  }
}

export async function monitorRequest<T>(suffix: string, method = 'GET', body?: unknown): Promise<T> {
  if (!/^\/(?:settings|order|plans(?:\/[a-f0-9]{32}(?:\/(?:run(?:\/lookup)?|clear-history))?)?)$/.test(suffix)) throw new Error('无效的检测操作')
  const query = method === 'GET' && suffix === '/settings' ? '?model_aware=1' : ''
  const result = await authenticatedRequest('/api/intelligence-tests' + suffix + query, { method, body })
  if (!result.ok) throw new MonitorError(result.status, result.data?.error || 'operation_failed')
  return result.data as T
}

export async function monitorRead<T>(suffix = ''): Promise<T> {
  if (suffix !== '' && !/^\/runs\/[a-f0-9]{32}$/.test(suffix)) throw new Error('无效的检测记录')
  const result = await authenticatedRequest('/api/intelligence-tests' + (suffix || '/snapshot?model_aware=1'))
  if (!result.ok) throw new MonitorError(result.status, result.data?.error || 'operation_failed')
  return result.data as T
}
