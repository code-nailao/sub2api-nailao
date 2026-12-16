import channelPricing from './channelPricing'
import riskControl from './riskControl'
import channelMonitor from './channelMonitor'
import business from './business'

export default {
  availableChannels: channelPricing.availableChannels,
  channels: channelPricing.channels,
  riskControl: riskControl.riskControl,
  channelMonitor: channelMonitor.channelMonitor,
  subscriptions: business.subscriptions
}
