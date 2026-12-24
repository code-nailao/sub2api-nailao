import { computed, onScopeDispose, reactive, ref, shallowRef, watch } from 'vue'
import { useAuthStore } from '@/stores/auth'
import { teams, type Team, type Role } from './api'
import { errorKey } from './text'

export function active(team: Team) {
  return team.status === 'active' && team.my_status === 'active'
}

export function canManage(role?: Role) {
  return role === 'owner' || role === 'admin'
}

export function canEditMember(role: Role | undefined, target: Role) {
  return target !== 'owner' && (role === 'owner' || (role === 'admin' && target === 'member'))
}

export function useResource<T>(read: () => Promise<T>) {
  const value = shallowRef<T>()
  const loading = ref(false)
  const error = ref<ReturnType<typeof errorKey>>()
  let version = 0
  onScopeDispose(() => { version++ })
  async function load() {
    const request = ++version
    loading.value = true
    error.value = undefined
    try {
      const data = await read()
      if (request === version) value.value = data
    } catch (e) {
      if (request === version) {
        error.value = errorKey(e)
        value.value = undefined
      }
    } finally {
      if (request === version) loading.value = false
    }
  }
  return reactive({ value, loading, error, load })
}

function directory() {
  const data = shallowRef<Team[]>([])
  const selected = ref<number>()
  const enabled = ref(false)
  const error = ref(false)
  const loading = ref(false)
  const account = ref<number>()
  const key = () => 'sources.currentTeam.' + account.value
  const choices = computed(() => data.value.filter(active))
  const current = computed(() => choices.value.find(item => item.id === selected.value) || choices.value[0])
  let pending: Promise<void> | undefined
  let version = 0

  function reset(id?: number) {
    if (id === account.value) return
    version++
    pending = undefined
    account.value = id
    loading.value = enabled.value = error.value = false
    selected.value = undefined
    data.value = []
  }
  function choose(id: number) {
    if (!choices.value.some(team => team.id === id)) return
    selected.value = id
    try { localStorage.setItem(key(), String(id)) } catch { /* Optional device preference. */ }
  }
  function refresh(force = false) {
    if (!account.value) return Promise.resolve()
    if (pending && !force) return pending
    const request = ++version
    error.value = false
    loading.value = true
    pending = teams.mine().then(result => {
      if (request !== version) return
      enabled.value = result.enabled === true
      data.value = enabled.value ? result.teams || [] : []
      try { selected.value = Number(localStorage.getItem(key())) } catch { /* Memory only. */ }
    }).catch(() => {
      if (request !== version) return
      data.value = []
      enabled.value = false
      error.value = true
    }).finally(() => {
      if (request === version) {
        loading.value = false
        pending = undefined
      }
    })
    return pending
  }
  return reactive({ data, enabled, choices, current, error, loading, reset, choose, refresh })
}

const directories = new WeakMap<object, ReturnType<typeof directory>>()

export function useTeams(auth = useAuthStore()) {
  const state = directories.get(auth) ?? directory()
  directories.set(auth, state)
  watch(() => auth.isAuthenticated && !auth.isSimpleMode ? auth.user?.id : undefined, id => {
    state.reset(id)
    if (id) void state.refresh()
  }, {immediate: true, flush: 'sync'})
  return state
}
