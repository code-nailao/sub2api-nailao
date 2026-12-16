import shared from './shared'
import shell from '../console'
import metrics from '../metrics'
import backup from './backup'
import users from './users'
import groups from './groups'

export default {
  dashboard: { ...shared.dashboard, ...shell.admin.dashboard, ...metrics.admin.dashboard },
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
