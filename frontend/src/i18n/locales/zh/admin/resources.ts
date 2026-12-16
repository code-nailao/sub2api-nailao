import connections from './connections'
import shared from './shared'
import business from './business'
import shell from '../console'
import metrics from '../metrics'

export default {
  scheduledTests: connections.scheduledTests,
  proxies: { ...connections.proxies, ...shared.proxies },
  redeem: { ...business.redeem, ...shell.admin.redeem },
  announcements: business.announcements,
  promo: business.promo,
  usage: { ...shared.usage, ...metrics.admin.usage, ...shell.admin.usage }
}
