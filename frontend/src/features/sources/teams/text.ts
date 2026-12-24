import { computed } from 'vue'
import { useI18n } from 'vue-i18n'

const labels = {
  teams: ['团队协作', 'Teams'], joined: ['已加入团队', 'Joined teams'], current: ['当前团队', 'Current team'],
  personal: ['个人工作台', 'Personal dashboard'], enter: ['进入团队', 'Open workspace'], browse: ['查看团队', 'View teams'],
  create: ['创建团队', 'Create team'], switch: ['切换团队', 'Switch team'], select: ['请选择', 'Select'],
  newHere: ['还没有加入团队', 'No teams yet'], emptyHint: ['创建团队，或使用邀请链接加入已有团队。', 'Create a team or join one with an invitation.'],
  owner: ['所有者', 'Owner'], admin: ['管理员', 'Admin'], member: ['成员', 'Member'], you: ['我', 'Me'],
  active: ['正常', 'Active'], inactive: ['已停用', 'Inactive'], disabled: ['已禁用', 'Disabled'], suspended: ['已暂停', 'Suspended'],
  enable: ['启用', 'Enable'], disable: ['停用', 'Disable'], resume: ['恢复', 'Resume'], pause: ['暂停', 'Suspend'],
  members: ['团队成员', 'Members'], memberCount: ['成员数', 'Members'], role: ['角色', 'Role'], status: ['状态', 'Status'],
  balance: ['团队余额', 'Team balance'], personalBalance: ['个人余额', 'Personal balance'], frozen: ['已冻结', 'Frozen'],
  withdrawable: ['可转回', 'Available to withdraw'], wallet: ['共享钱包', 'Shared wallet'], ledger: ['资金流水', 'Transactions'],
  amount: ['金额（USD）', 'Amount (USD)'], after: ['变动后余额', 'Balance after'], actor: ['操作人', 'Actor'], note: ['备注', 'Note'],
  deposit: ['转入团队', 'Deposit'], withdraw: ['转回个人', 'Withdraw'], consumption: ['调用扣费', 'Usage charge'],
  password: ['当前账号密码', 'Current password'],
  depositHint: ['从个人余额转入。团队先用管理员出资，同类按转入先后消耗。只有所有者能随时转回本人剩余出资，管理员剩余出资在团队解散时原路退回。', 'Funds come from your personal balance. Admin deposits are spent first, oldest first within each category. Owners can withdraw only their own remainder. Unspent admin funds return to each contributor on dissolution.'],
  withdrawHint: ['将可转回资金退至所有者的个人余额。', 'Return eligible funds to the owner’s personal balance.'],
  uncertain: ['未确认结果。请核对资金流水。重试本笔将使用相同的操作编号。', 'Outcome unknown. Check transactions. Retrying this transfer keeps its original reference.'],
  retryTransfer: ['重试原转账', 'Retry original transfer'], transferDone: ['转账已确认', 'Transfer confirmed'],
  checkReceipt: ['查询回执', 'Check receipt'], checkingReceipt: ['正在查询原转账回执…', 'Checking the original receipt…'],
  noReceipt: ['尚未查到回执。请先核对流水，确认后可重试原转账。', 'No receipt found yet. Check the ledger before retrying the original transfer.'],
  storage: ['无法核对本机待查记录或当前账号。请检查浏览器存储与登录状态，再查询回执。', 'Cannot verify this account or the locally saved transfer. Check browser storage and sign-in, then check the receipt again.'],
  originalNote: ['重新输入原备注', 'Re-enter the original note'],
  wrongNote: ['备注与原转账不一致，未提交。', 'The note differs from the original. Nothing was submitted.'],
  groupScope: ['仅显示你和团队所有者均可使用的分组。', 'Groups must be available to both you and the team owner.'],
  groupChanged: ['分组已变更，请核对平台和倍率后重新选择。', 'The group changed. Check the platform and rate, then select a group again.'],
  groupVersionMissing: ['缺少版本信息的分组暂不可用，请刷新分组。', 'Groups without version information are unavailable. Refresh groups to check again.'],
  createTeamKey: ['创建团队密钥', 'Create team key'],
  keyNameExample: ['例如，研发环境', 'e.g. Development'],
  teamKeyBilling: ['调用费用从团队共享钱包扣除', 'Usage is charged to the shared team wallet'],
  keyPlatform: ['平台', 'Platform'], domestic: ['国产模型', 'Chinese AI'], other: ['其他', 'Other'],
  chooseGroup: ['请选择一个分组', 'Select a group'],
  searchGroup: ['搜索分组名称或平台', 'Search groups or platforms'],
  noMatch: ['没有匹配的分组', 'No matching groups'],
  refreshGroups: ['刷新分组', 'Refresh groups'],
  lifetimeLimit: ['累计配额', 'Lifetime quota'],
  limitNote: ['填 0 表示不限，仍受成员配额和团队预算限制。', 'Zero means unlimited. Member and team limits still apply.'],
  groupDenied: ['当前分组或建钥权限不可用。请核对最新分组或联系团队所有者。', 'Group access or key creation was denied. Check available groups or contact the team owner.'],
  keySwitch: ['关闭后将限制成员建钥和自助管理，已生效的密钥仍可调用。需要撤权时请单独停用密钥或暂停成员。', 'Turning this off restricts creation and self-service management. Existing active keys still work. To revoke access, disable keys or suspend the member.'],
  simpleAdmin: ['简易模式已关闭用户团队入口。站管仍可核验冻结记录、管理或解散已有团队。', 'Simple mode disables the user workspace. Site admins can review holds, manage or dissolve existing teams.'],
  transferHint: ['接任者获得所有者权限，原成员配额改为不限，消费历史保留。你将成为管理员，待接受的邀请会失效。', 'The new owner gains full control. Their member quota becomes unlimited and spending history is retained. You become an admin and pending invitations are revoked.'],
  settings: ['团队设置', 'Team settings'], edit: ['编辑', 'Edit'], name: ['团队名称', 'Team name'], description: ['简介', 'Description'],
  allowKeys: ['允许成员创建密钥', 'Allow members to create keys'], yes: ['允许', 'Allowed'], no: ['不允许', 'Off'],
  budget: ['预算与用量', 'Budget & usage'], dailyBudget: ['每日预算', 'Daily budget'], monthlyBudget: ['每月预算', 'Monthly budget'],
  budgetHint: ['预算和配额以美元计，填 0 表示不限。按北京时间重置。', 'Budgets and quotas are in USD. Zero means unlimited. Resets follow Beijing time.'],
  cumulativeQuotaHint: ['若已完成的请求仅因累计配额不足而冻结，且原始账单凭证有效，请只调高配额并保持为正数，其他设置不变。保存不会扣款，仍需站管按原凭证核验。', 'If a completed request with valid billing evidence is held solely by this cumulative cap, raise only the cap to a higher positive amount. Saving does not charge the wallet. A site admin must still reconcile the original bill.'],
  used: ['已使用', 'Used'], unlimited: ['不限', 'Unlimited'], quota: ['配额', 'Quota'], mine: ['我的配额', 'My quota'],
  period: ['重置周期', 'Reset period'], daily: ['每天', 'Daily'], weekly: ['每周', 'Weekly'], monthly: ['每月', 'Monthly'], none: ['不自动重置', 'No automatic reset'],
  reset: ['重置已用配额', 'Reset usage'], resetHint: ['清零本期已用配额，历史消费不会退回。', 'Reset current quota usage. Previous charges are unchanged.'],
  invites: ['邀请管理', 'Invitations'], invite: ['邀请成员', 'Invite member'], received: ['收到的邀请', 'Invitations received'],
  direct: ['指定邮箱', 'By email'], link: ['邀请链接', 'Invite link'], email: ['受邀邮箱', 'Invitee email'],
  accepts: ['可使用次数', 'Maximum uses'], hours: ['有效期（小时）', 'Expires in hours'], expires: ['到期时间', 'Expires'],
  pending: ['待接受', 'Pending'], accepted: ['已接受', 'Accepted'], declined: ['已拒绝', 'Declined'], revoked: ['已撤销', 'Revoked'], expired: ['已过期', 'Expired'],
  accept: ['接受邀请', 'Accept'], decline: ['拒绝', 'Decline'], revoke: ['撤销邀请', 'Revoke invite'], join: ['加入团队', 'Join team'],
  inviter: ['邀请人', 'Invited by'], paste: ['粘贴邀请链接或邀请码', 'Paste an invitation link or code'], preview: ['预览邀请', 'Preview invite'],
  invalidLink: ['邀请无效、已过期或不属于当前账号。', 'Invitation invalid, expired or for a different account.'],
  keys: ['团队密钥', 'Team keys'], keyName: ['密钥名称', 'Key name'], group: ['分组', 'Group'], issue: ['创建密钥', 'Create key'],
  keyId: ['密钥编号', 'Key ID'], keyHint: ['团队密钥只扣团队余额，个人密钥仍扣个人余额。', 'Team keys charge the team. Personal keys charge your own balance.'],
  noGroups: ['没有可用的公开普通分组', 'No public standard groups available'], onlyMine: ['仅显示本人数据', 'Only your data is shown'],
  oneTime: ['仅本次可复制，请妥善保管。', 'Copy now and store securely. This is shown only once.'], copy: ['复制', 'Copy'], copied: ['已复制', 'Copied'],
  copyFailed: ['复制失败，请手动复制。', 'Could not copy. Copy manually.'], reveal: ['显示', 'Show'], hide: ['隐藏', 'Hide'],
  deleteKey: ['删除密钥', 'Delete key'], remove: ['移除成员', 'Remove member'], leave: ['退出团队', 'Leave team'], dissolve: ['解散团队', 'Dissolve team'],
  ownership: ['转让所有权', 'Transfer ownership'], successor: ['新所有者', 'New owner'], zeroBalance: ['请先清空团队余额并确认无冻结资金。', 'Clear the team balance and any holds first.'],
  irreversible: ['此操作无法撤销。', 'This cannot be undone.'],
  disableKeys: ['相关密钥将永久停用，未使用的相关邀请会失效。', 'Affected keys are permanently disabled and pending invitations revoked.'],
  dissolveHint: ['解散后密钥和邀请将失效，剩余资金按出资记录分别退回原出资人。存在冻结或在途请求时无法解散。原出资账号已删除时需人工核实。', 'Dissolving revokes keys and invitations. Each contributor receives their unspent funds. Holds and in-flight requests prevent dissolution. Deleted contributor accounts require manual review.'],
  holds: ['冻结核验', 'Hold review'], held: ['冻结中', 'Held'], settled: ['已结算', 'Settled'], released: ['已释放', 'Released'],
  reserved: ['未出站', 'Reserved'], rejected: ['已确认拒绝', 'Rejected'], recorded: ['账单已留存', 'Bill recorded'],
  sent: ['已出站', 'Sent'], unknown: ['结果未知', 'Unknown outcome'], legacy_unknown: ['历史状态未知', 'Unknown legacy state'],
  billingFailed: ['结算未完成', 'Settlement failed'], phase: ['处理阶段', 'Phase'], detail: ['查看详情', 'View details'],
  holdId: ['冻结编号', 'Hold ID'], request: ['请求编号', 'Request ID'], upstream: ['上游回执', 'Upstream reference'],
  reason: ['原因', 'Reason'], audit: ['核验记录', 'Audit history'], systemActor: ['系统', 'System'],
  reconcile: ['核验此笔', 'Reconcile hold'], reviewBlocked: ['证据不足或结算未完成，保持冻结。请核对原始凭证和处理记录。', 'Insufficient evidence or incomplete settlement. Funds remain held. Review the original evidence and audit history.'],
  reviewUnknown: ['尚未确认核验结果。请刷新详情查看最终状态。', 'Reconciliation outcome unconfirmed. Refresh the details to check the current status.'],
  releaseHint: ['服务端确认请求未出站或已被明确拒绝后，才会释放该笔冻结。', 'The server releases this hold only if it confirms the request was never sent or was rejected.'],
  settleHint: ['服务端将使用已留存的原始账单核验结算。不会重发模型请求。', 'The server checks settlement against the original bill. The model request will not be sent again.'],
  quota_exhausted: ['配额已用完', 'Quota exhausted'],
  rotate: ['轮换密钥', 'Rotate key'],
  rotateHint: ['旧密钥将立即失效，已发出的请求仍会结算。请及时更新应用中的密钥。', 'The previous key stops working immediately. In-flight requests are still billed. Update the key in your applications.'],
  quotaRestriction: ['已有配额只能调低，不能设为不限。', 'An existing limit can only be lowered, not removed.'],
  pendingCharges: ['仍有冻结资金或待结算请求，请稍后再试。', 'Some funds or requests are still pending. Try again later.'],
  keyQuota: ['配额按累计消费计算，填 0 表示不限。', 'Quota covers total spending. Zero means unlimited.'],
  usage: ['用量明细', 'Usage records'], requests: ['请求数', 'Requests'], cost: ['实际消费', 'Cost'], model: ['模型', 'Model'],
  input: ['输入 Token', 'Input tokens'], output: ['输出 Token', 'Output tokens'], start: ['开始日期', 'From'], end: ['结束日期', 'To'],
  rangeHint: ['默认近 30 天，最多 366 天（北京时间）。', 'Last 30 days by default. Up to 366 days in Beijing time.'],
  breakdown: ['成员用量', 'Usage by member'], export: ['导出本页 CSV', 'Export page to CSV'], time: ['时间', 'Time'], filter: ['筛选', 'Filter'],
  id: ['用户编号', 'User ID'], search: ['搜索团队', 'Search teams'], all: ['全部', 'All'], total: ['共', 'Total'],
  maxTeams: ['每人可创建团队数', 'Teams per owner'], maxMembers: ['成员上限', 'Member limit'], maxKeys: ['密钥上限', 'Key limit'],
  system: ['团队功能设置', 'Team feature settings'], enabled: ['开启团队协作', 'Enable team collaboration'], manage: ['管理', 'Manage'],
  disabledHint: ['团队协作暂不可用', 'Team collaboration is unavailable'], back: ['返回列表', 'Back to teams'], refresh: ['刷新', 'Refresh'],
  prev: ['上一页', 'Previous'], next: ['下一页', 'Next'], retry: ['重试', 'Retry'], loading: ['加载中…', 'Loading…'], empty: ['暂无记录', 'No records'],
  save: ['保存', 'Save'], saved: ['已保存', 'Saved'], confirm: ['确认', 'Confirm'], cancel: ['取消', 'Cancel'], close: ['关闭', 'Close'],
  invalid: ['请核对输入内容。', 'Check your input.'], forbidden: ['权限不足或团队状态已变更，请刷新后重试。', 'Access denied or team status changed. Refresh to check access.'],
  missing: ['找不到对应记录，可能已被移除。', 'Record unavailable. It may have been removed.'],
  conflict: ['状态已变化或已达到限制，请刷新后核对。', 'A limit was reached or the record changed. Refresh to check.'],
  failed: ['操作未完成，请检查网络后刷新。', 'Request failed. Check your connection and refresh.'],
  denied: ['请核对账号密码、余额及操作权限。', 'Check your password, available balance and permissions.'],
  slow: ['操作太频繁，请稍后重试。', 'Too many attempts. Try again later.'],
} as const

export function useTeamText() {
  const { locale } = useI18n()
  const text = computed(() => Object.fromEntries(Object.entries(labels).map(([key, pair]) =>
    [key, pair[locale.value === 'zh' ? 0 : 1]])) as Record<keyof typeof labels, string>)
  return text
}

export function errorKey(error: unknown) {
  switch ((error as {reason?: string})?.reason) {
    case 'TEAM_STORAGE': return 'storage'
    case 'TEAM_TRANSFER_PENDING': return 'uncertain'
    case 'TEAM_NOTE_MISMATCH': return 'wrongNote'
    case 'TEAM_RECEIPT_NOT_FOUND': return (error as {status?: number}).status === 404 ? 'noReceipt' : 'conflict'
    case 'TEAM_GROUP_CHANGED': return 'groupChanged'
    case 'TEAM_GROUP_DENIED': return 'groupDenied'
    case 'TEAM_INVITATION': return 'invalidLink'
    case 'TEAM_PASSWORD': case 'TEAM_FUNDS': return 'denied'
    case 'TEAM_BUSY': return 'pendingCharges'
  }
  switch ((error as {status?: number})?.status) {
    case 400: case 422: return 'invalid'
    case 401: case 403: return 'forbidden'
    case 404: return 'missing'
    case 409: return 'conflict'
    case 429: return 'slow'
    default: return 'failed'
  }
}

export function money(value?: number) {
  if (value == null || !Number.isFinite(value)) return '—'
  return value.toLocaleString('en-US', {style: 'currency', currency: 'USD', maximumFractionDigits: 8})
}

export function date(value: string) {
  return new Date(value).toLocaleString(undefined, { timeZone: 'Asia/Shanghai', hour12: false })
}
