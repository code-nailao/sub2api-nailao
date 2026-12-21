import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAuthStore } from '@/stores/auth'

const zh = {
  requester: '提交人', retry: '重试',
  manageUser: '用户管理', openUser: '在新标签页中查看此用户', noUsername: '未设置用户名',
  registrationEmail: '注册邮箱', copyEmail: '复制邮箱', copiedEmail: '邮箱已复制',
  recharged: '累计充值', spent: '累计实际消费', spendRange: '包含今天及所有可查历史的实际消费。',
  profileError: '用户资料加载失败', spendError: '累计实际消费加载失败', accountUnavailable: '未找到用户',
}

const en: typeof zh = {
  requester: 'Requester', retry: 'Retry',
  manageUser: 'Manage user', openUser: 'View this user in a new tab', noUsername: 'No username',
  registrationEmail: 'Account email', copyEmail: 'Copy email', copiedEmail: 'Email copied',
  recharged: 'Total recharged', spent: 'Total spent', spendRange: 'Actual spend today and across all available history.',
  profileError: 'Could not load user', spendError: 'Could not load total spend', accountUnavailable: 'User not found',
}

export function useAdminRequesterText() {
  const { locale } = useI18n()
  return computed(() => locale.value.startsWith('zh') ? zh : en)
}

export function useAdminRequester(props: { userId?: number }) {
  const auth = useAuthStore()
  const id = computed(() => {
    const value = props.userId
    return auth.isAdmin && value && Number.isSafeInteger(value) && value > 0 ? value : undefined
  })
  const userLink = computed(() => id.value
    ? { path: '/admin/users', query: { user_id: String(id.value) } }
    : undefined)
  return { auth, id, userLink, text: useAdminRequesterText() }
}
