import shell from './console'
import billing from './billing'
import core from './core'
import orderManagement from './orderManagement'

export default {
  subscriptionProgress: shell.subscriptionProgress,
  version: shell.version,
  purchase: billing.purchase,
  customPage: shell.customPage,
  announcements: core.announcements,
  userSubscriptions: billing.userSubscriptions,
  onboarding: shell.onboarding,
  payment: { ...billing.payment, ...shell.payment, ...orderManagement.payment }
}
