import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { GroupPlatform } from '@/types'
import { isImeKey } from '../keyboard'

export interface GuideTab {
  id: string
  label: string
  icon: 'terminal' | 'sparkles' | 'apple' | 'windows'
}

interface GuideAccess {
  platform: GroupPlatform | null
  claudeCodeOnly?: boolean
  allowMessagesDispatch?: boolean
}

const labels = {
  claude: 'claudeCode',
  codex: 'codexCli',
  'codex-ws': 'codexCliWs',
  opencode: 'opencode',
  gemini: 'geminiCli',
  grok: 'grokCli',
  systemone: 'systemOne'
}

// Order determines the initial client and the fallback when access changes.
function clients(props: GuideAccess): (keyof typeof labels)[] {
  if (!props.platform) return []
  if (props.claudeCodeOnly) return ['claude']
  switch (props.platform) {
    case 'openai':
      return props.allowMessagesDispatch
        ? ['codex', 'codex-ws', 'claude', 'opencode']
        : ['codex', 'codex-ws', 'opencode']
    case 'gemini':
      return ['gemini', 'codex', 'opencode']
    case 'antigravity':
      return ['claude', 'gemini', 'codex', 'opencode']
    case 'grok':
      return ['grok', 'claude', 'codex', 'opencode']
    case 'typesafe':
      return ['systemone']
    default:
      return ['claude', 'codex', 'opencode']
  }
}

const unix: GuideTab = { id: 'unix', label: 'macOS / Linux', icon: 'apple' }
const shellTabs: GuideTab[] = [
  unix,
  { id: 'cmd', label: 'Windows CMD', icon: 'windows' },
  { id: 'powershell', label: 'PowerShell', icon: 'windows' }
]
const osTabs: GuideTab[] = [unix, { id: 'windows', label: 'Windows', icon: 'windows' }]

export function navigateOptions(event: KeyboardEvent) {
  if (isImeKey(event) || !(event.currentTarget instanceof HTMLElement)) return
  const buttons = Array.from(event.currentTarget.querySelectorAll('button'))
  const index = buttons.findIndex(button => button === event.target)
  if (index < 0) return
  const destinations: Record<string, number> = {
    ArrowLeft: (index + buttons.length - 1) % buttons.length,
    ArrowRight: (index + 1) % buttons.length,
    Home: 0,
    End: buttons.length - 1
  }
  const next = buttons[destinations[event.key]]
  if (!next) return
  event.preventDefault()
  next.focus()
  next.click()
}

export function useGuideTabs(props: GuideAccess) {
  const { t } = useI18n()
  const activeTab = ref('unix')
  const activeClientTab = ref('claude')
  const clientTabs = computed<GuideTab[]>(() => clients(props).map(id => ({
    id,
    label: t(`keys.useKeyModal.cliTabs.${labels[id]}`),
    icon: id === 'gemini' ? 'sparkles' : 'terminal'
  })))
  const isCodex = computed(() => ['codex', 'codex-ws'].includes(activeClientTab.value))
  const currentTabs = computed(() => {
    if (activeClientTab.value === 'opencode') return []
    return isCodex.value || activeClientTab.value === 'grok' ? osTabs : shellTabs
  })

  watch([() => props.platform, () => props.claudeCodeOnly], () => {
    activeTab.value = 'unix'
    activeClientTab.value = clientTabs.value[0]?.id ?? 'claude'
  }, { immediate: true })
  watch(clientTabs, tabs => {
    if (!tabs.some(tab => tab.id === activeClientTab.value)) {
      activeClientTab.value = tabs[0]?.id ?? 'claude'
    }
  })
  watch(activeClientTab, () => { activeTab.value = 'unix' })

  const platformDescription = computed(() => {
    if (activeClientTab.value === 'codex' &&
      props.platform !== 'openai' &&
      props.platform !== 'grok' &&
      props.platform !== 'deepseek' &&
      props.platform !== 'minimax' &&
      props.platform !== 'composite') {
      return t('keys.useKeyModal.routedCodex.description')
    }
    switch (props.platform) {
      case 'openai':
        if (activeClientTab.value === 'claude') {
          return t('keys.useKeyModal.description')
        }
        return t('keys.useKeyModal.openai.description')
      case 'gemini':
        return t('keys.useKeyModal.gemini.description')
      case 'antigravity':
        return t('keys.useKeyModal.antigravity.description')
      case 'grok':
        if (activeClientTab.value === 'claude') {
          return t('keys.useKeyModal.grok.claudeDescription')
        }
        if (activeClientTab.value === 'codex') {
          return t('keys.useKeyModal.grok.codexDescription')
        }
        return t('keys.useKeyModal.grok.description')
      case 'deepseek':
        return activeClientTab.value === 'codex'
          ? t('keys.useKeyModal.deepseek.codexDescription')
          : t('keys.useKeyModal.deepseek.description')
      case 'minimax':
        return activeClientTab.value === 'codex'
          ? t('keys.useKeyModal.minimax.codexDescription')
          : t('keys.useKeyModal.minimax.description')
      case 'composite':
        return activeClientTab.value === 'codex'
          ? t('keys.useKeyModal.composite.codexDescription')
          : t('keys.useKeyModal.composite.description')
      case 'typesafe':
        return t('keys.useKeyModal.typesafe.description')
      default:
        return t('keys.useKeyModal.description')
    }
  })

  const platformNote = computed(() => {
    if (activeClientTab.value === 'codex' &&
      props.platform !== 'openai' &&
      props.platform !== 'grok' &&
      props.platform !== 'deepseek' &&
      props.platform !== 'minimax' &&
      props.platform !== 'composite') {
      return t('keys.useKeyModal.routedCodex.note')
    }
    switch (props.platform) {
      case 'openai':
        if (activeClientTab.value === 'claude') {
          return t('keys.useKeyModal.note')
        }
        return activeTab.value === 'windows'
          ? t('keys.useKeyModal.openai.noteWindows')
          : t('keys.useKeyModal.openai.note')
      case 'gemini':
        return t('keys.useKeyModal.gemini.note')
      case 'antigravity':
        return activeClientTab.value === 'claude'
          ? t('keys.useKeyModal.antigravity.claudeNote')
          : t('keys.useKeyModal.antigravity.geminiNote')
      case 'grok':
        if (activeClientTab.value === 'claude') {
          return t('keys.useKeyModal.grok.claudeNote')
        }
        if (activeClientTab.value === 'codex') {
          return activeTab.value === 'windows'
            ? t('keys.useKeyModal.grok.codexNoteWindows')
            : t('keys.useKeyModal.grok.codexNote')
        }
        // Grok CLI: shell-specific path guidance (env + ~/.grok/config.toml).
        if (activeClientTab.value === 'grok' && (activeTab.value === 'cmd' || activeTab.value === 'powershell')) {
          return t('keys.useKeyModal.grok.noteWindows')
        }
        if (activeClientTab.value === 'grok' && activeTab.value === 'windows') {
          return t('keys.useKeyModal.grok.noteWindows')
        }
        return t('keys.useKeyModal.grok.note')
      case 'deepseek':
        return activeClientTab.value === 'codex'
          ? t('keys.useKeyModal.deepseek.codexNote')
          : t('keys.useKeyModal.note')
      case 'minimax':
        return activeClientTab.value === 'codex'
          ? t('keys.useKeyModal.minimax.codexNote')
          : t('keys.useKeyModal.note')
      case 'composite':
        return activeClientTab.value === 'codex'
          ? t('keys.useKeyModal.composite.codexNote')
          : t('keys.useKeyModal.note')
      case 'typesafe':
        return t('keys.useKeyModal.typesafe.note')
      default:
        return t('keys.useKeyModal.note')
    }
  })

  return { activeTab, activeClientTab, clientTabs, currentTabs, isCodex, platformDescription, platformNote }
}
