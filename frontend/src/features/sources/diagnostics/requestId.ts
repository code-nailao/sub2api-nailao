// Apply the same checks before putting an ID in a link or sending a lookup.
const idPattern = /^[A-Za-z0-9][A-Za-z0-9_.:-]{0,127}$/
const credentialPattern = /(^|[:._-])(sk[-_]|rk[-_]|pk[-_]|akia|asia[0-9a-z]{16}|aiza|gh[pousr]_|github_pat_|glpat-|xox[baprs]-|eyj[a-z0-9_-]+\.|bearer|basic[:._-]|authorization|password|secret|api[-_]?key|access[-_]?token|refresh[-_]?token|session[-_]?token|token[:._-]|gocspx-)/i

export function diagnosticRequestId(value: unknown): string {
  const id = typeof value === 'string' ? value.trim() : ''
  return idPattern.test(id) && !credentialPattern.test(id) ? id : ''
}
