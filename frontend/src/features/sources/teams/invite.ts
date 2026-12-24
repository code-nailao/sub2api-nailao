// Fragments never become login query parameters, logs or persistent browser storage.
let pending = ''

export function invitationCode(value: string) {
  const raw = value.trim()
  const code = raw.includes('#') ? new URLSearchParams(raw.split('#')[1]).get('invite') : raw
  return code && /^[a-zA-Z0-9_-]{12,256}$/.test(code) ? code : ''
}

export function rememberInvitation(fullPath: string) {
  pending = invitationCode(fullPath)
}

export function takeInvitation() {
  const value = pending
  pending = ''
  return value
}
