import metrics from './metrics'
import shell from './console'
import keys from './keys'
import core from './core'
import monitor from './monitor'
import catalog from './catalog'
import personal from './personal'

export default {
  dashboard: { ...metrics.dashboard, ...shell.dashboard },
  groups: shell.groups,
  keys: { ...keys.keys, ...shell.keys, ...core.keys },
  usage: { ...metrics.usage, ...shell.usage },
  monitorCommon: monitor.monitorCommon,
  channelStatus: monitor.channelStatus,
  availableChannels: catalog.availableChannels,
  modelPlaza: catalog.modelPlaza,
  affiliate: personal.affiliate,
  redeem: personal.redeem,
  profile: {
    ...personal.profile,
    ...core.profile,
    totp: { ...personal.profile.totp, ...core.profile.totp },
    authBindings: { ...personal.profile.authBindings, ...core.profile.authBindings }
  },
  empty: core.empty,
  table: core.table,
  pagination: core.pagination,
  errors: core.errors,
  dates: core.dates
}
