import shared from './shared'
import metrics from '../metrics'
import shell from '../console'
import backup from './backup'
import users from './users'
import groups from './groups'

export default {
  dashboard: { ...shared.dashboard, ...metrics.admin.dashboard, ...shell.admin.dashboard },
  backup: backup.backup,
  dataManagement: backup.dataManagement,
  affiliates: users.affiliates,
  users: {
    ...users.users,
    ...shared.users,
    ...shell.admin.users,
    columns: { ...users.users.columns, ...shared.users.columns }
  },
  groups: { ...groups.groups, ...shared.groups, ...shell.admin.groups }
}
