export default {
  backup: {
    title: 'Database Backup',
    description: 'Full database backup to S3-compatible storage with scheduled backup and restore',
    s3: {
      title: 'S3 Storage Configuration',
      description: 'Configure S3-compatible storage (supports Cloudflare R2)',
      descriptionPrefix: 'Configure S3-compatible storage (supports',
      descriptionSuffix: ')',
      enabled: 'Enable S3 Storage',
      endpoint: 'Endpoint',
      region: 'Region',
      bucket: 'Bucket',
      prefix: 'Key Prefix',
      accessKeyId: 'Access Key ID',
      secretAccessKey: 'Secret Access Key',
      secretConfigured: 'Already configured, leave empty to keep',
      forcePathStyle: 'Force Path Style',
      testConnection: 'Test Connection',
      testSuccess: 'S3 connection test successful',
      testFailed: 'S3 connection test failed',
      saved: 'S3 configuration saved'
    },
    imageStorage: {
      title: 'Async image object storage',
      description: 'Enables the asynchronous image endpoints and offloads generated images to object storage, keeping only short links in Redis. Shares the S3 client with backups and takes effect on save — no restart needed.',
      enabled: 'Enable async image tasks',
      reuseBackupS3: 'Reuse the backup S3 configuration above (different bucket/prefix only)',
      bucket: 'Bucket',
      bucketInherited: 'Leave empty to use the backup bucket',
      prefix: 'Key prefix',
      publicBaseUrl: 'Public base URL',
      publicBaseUrlPlaceholder: 'Leave empty to return presigned links',
      presignExpiryHours: 'Presigned link TTL (hours)',
      saved: 'Async image object storage saved'
    },
    schedule: {
      title: 'Scheduled Backup',
      description: 'Configure automatic scheduled backups',
      enabled: 'Enable Scheduled Backup',
      cronExpr: 'Cron Expression',
      cronHint: 'e.g. "0 2 * * *" means every day at 2:00 AM',
      retainDays: 'Backup Expire Days',
      retainDaysHint: 'Ordinary backups are deleted after this many days; 0 = no age limit',
      retainCount: 'Max Retain Count',
      retainCountHint: 'Maximum ordinary backups to keep; 0 = no count limit',
      ordinaryRetention: 'Ordinary backup retention',
      ordinaryHint: 'Clean up the oldest ordinary backups when either limit is reached. Monthly archives are retained separately.',
      preview: 'Retention preview',
      previewBoth: 'Keep up to {count} ordinary backups from the last {days} days.',
      previewDays: 'Keep ordinary backups from the last {days} days, with no count limit.',
      previewCount: 'Keep the latest {count} ordinary backups, with no age limit.',
      previewUnlimited: 'Ordinary backups are not automatically deleted.',
      saved: 'Schedule configuration saved'
    },
    archive: {
      title: 'Monthly archives',
      enabled: 'Enable',
      dates: 'Archive dates (select multiple)',
      selectDates: 'Select at least one archive date',
      selectedDates: '{count} dates selected',
      day: 'Day {day}',
      monthEnd: 'Month end',
      done: 'Done',
      datesHint: 'Archive the first successful scheduled backup for each selected date, using its start date and the schedule time zone.',
      retention: 'Archive retention',
      count: 'Number of archives to keep',
      copies: 'copies',
      forever: 'Keep forever',
      foreverHint: 'Keep all new archives permanently. Existing permanent archives remain protected after settings change.',
      countHint: 'Count non-permanent archives across all selected dates together; delete the oldest when the limit is exceeded.',
      fallbackHint: 'If no backup succeeds on a selected date, use the next successful backup in that month. Missing dates use month end. Count each backup only once.',
      independentHint: 'Archives reuse scheduled backups and do not count toward ordinary retention. No archive is created if the month has no later successful backup.',
      disabledHint: 'Disabling stops new archives. Existing archives keep their previous retention policy.',
      invalidRetention: 'Retention days and counts must be non-negative integers. Non-permanent archives require at least 1 copy.',
      preview: 'Archive one backup on {dates} each month: {retention}.',
      retainLatest: 'keep the latest {count} archives in total',
      badge: 'Monthly archive',
      deleteConfirm: 'This is a monthly archive. Remove archive protection and permanently delete this backup? This cannot be undone.',
    },
    operations: {
      title: 'Backup Records',
      description: 'Create manual backups and manage existing backup records',
      createBackup: 'Create Backup',
      backing: 'Backing up...',
      backupCreated: 'Backup created successfully',
      expireDays: 'Expire Days',
      alreadyInProgress: 'A backup is already in progress',
      backupRunning: 'Backup in progress...',
      backupFailed: 'Backup failed',
      restoreRunning: 'Restore in progress...',
      restoreFailed: 'Restore failed',
    },
    columns: {
      status: 'Status',
      fileName: 'File Name',
      size: 'Size',
      parts: 'Parts',
      expiresAt: 'Expires At',
      triggeredBy: 'Triggered By',
      startedAt: 'Started At',
      actions: 'Actions'
    },
    status: {
      pending: 'Pending',
      running: 'Running',
      completed: 'Completed',
      failed: 'Failed'
    },
    progress: {
      pending: 'Preparing',
      dumping: 'Dumping database',
      uploading: 'Uploading',
    },
    trigger: {
      manual: 'Manual',
      scheduled: 'Scheduled'
    },
    neverExpire: 'Never',
    empty: 'No backup records',
    actions: {
      download: 'Download',
      downloadParts: 'Download Parts',
      downloadPartsHint: 'Download every part in order and concatenate the gzip bytes: on Linux/macOS run cat payload.part-* > backup.sql.gz; on Windows run copy /b payload.part-000001+payload.part-000002 backup.sql.gz.',
      partLabel: 'Part {index}',
      downloadFailed: 'Download URL is empty',
      restore: 'Restore',
      restoreConfirm: 'Are you sure you want to restore from this backup? This will overwrite the current database!',
      restorePasswordPrompt: 'Please enter your admin password to confirm the restore operation',
      restoreSuccess: 'Database restored successfully',
      deleteConfirm: 'Are you sure you want to delete this backup?',
      deleted: 'Backup deleted'
    },
    r2Guide: {
      title: 'Cloudflare R2 Setup Guide',
      intro: 'Cloudflare R2 provides S3-compatible object storage with a free tier of 10GB storage + 1M Class A requests/month, ideal for database backups.',
      step1: {
        title: 'Create an R2 Bucket',
        line1: 'Log in to the Cloudflare Dashboard (dash.cloudflare.com), select "R2 Object Storage" from the sidebar',
        line2: 'Click "Create bucket", enter a name (e.g. sub2api-backups), choose a region',
        line3: 'Click create to finish'
      },
      step2: {
        title: 'Create an API Token',
        line1: 'On the R2 page, click "Manage R2 API Tokens" in the top right',
        line2: 'Click "Create API token", set permission to "Object Read & Write"',
        line3: 'Recommended: restrict to specific bucket for better security',
        line4: 'After creation, you will see the Access Key ID and Secret Access Key',
        warning: 'The Secret Access Key is only shown once — copy and save it immediately!'
      },
      step3: {
        title: 'Get the S3 Endpoint',
        desc: 'Find your Account ID on the R2 overview page (in the URL or the right panel). The endpoint format is:',
        accountId: 'your_account_id'
      },
      step4: {
        title: 'Fill in the Configuration',
        checkEnabled: 'Checked',
        bucketValue: 'Your bucket name',
        fromStep2: 'Value from Step 2',
        unchecked: 'Unchecked'
      },
      freeTier: 'R2 Free Tier: 10GB storage + 1M Class A requests + 10M Class B requests per month — more than enough for database backups.'
    }
  },
  dataManagement: {
    title: 'Data Management',
    description: 'Manage data management agent status, object storage settings, and backup jobs in one place',
    agent: {
      title: 'Data Management Agent Status',
      description: 'The system probes a fixed Unix socket and enables data management only when reachable.',
      enabled: 'Data management agent is ready. Data management operations are available.',
      disabled: 'Data management agent is unavailable. Only diagnostic information is available now.',
      socketPath: 'Socket Path',
      version: 'Version',
      status: 'Status',
      uptime: 'Uptime',
      reasonLabel: 'Unavailable Reason',
      reason: {
        DATA_MANAGEMENT_AGENT_SOCKET_MISSING: 'Data management socket file is missing',
        DATA_MANAGEMENT_AGENT_UNAVAILABLE: 'Data management agent is unreachable',
        BACKUP_AGENT_SOCKET_MISSING: 'Backup socket file is missing',
        BACKUP_AGENT_UNAVAILABLE: 'Backup agent is unreachable',
        UNKNOWN: 'Unknown reason'
      }
    },
    sections: {
      config: {
        title: 'Backup Configuration',
        description: 'Configure backup source, retention policy, and S3 settings.'
      },
      s3: {
        title: 'S3 Object Storage',
        description: 'Configure and test uploads of backup artifacts to a standard S3-compatible storage.'
      },
      backup: {
        title: 'Backup Operations',
        description: 'Trigger PostgreSQL, Redis, and full backup jobs.'
      },
      history: {
        title: 'Backup History',
        description: 'Review backup job status, errors, and artifact metadata.'
      }
    },
    form: {
      sourceMode: 'Source Mode',
      backupRoot: 'Backup Root',
      activePostgresProfile: 'Active PostgreSQL Profile',
      activeRedisProfile: 'Active Redis Profile',
      activeS3Profile: 'Active S3 Profile',
      retentionDays: 'Retention Days',
      keepLast: 'Keep Last Jobs',
      uploadToS3: 'Upload to S3',
      useActivePostgresProfile: 'Use Active PostgreSQL Profile',
      useActiveRedisProfile: 'Use Active Redis Profile',
      useActiveS3Profile: 'Use Active Profile',
      idempotencyKey: 'Idempotency Key (Optional)',
      secretConfigured: 'Configured already, leave empty to keep unchanged',
      source: {
        profileID: 'Profile ID (Unique)',
        profileName: 'Profile Name',
        setActive: 'Set as active after creation'
      },
      postgres: {
        title: 'PostgreSQL',
        host: 'Host',
        port: 'Port',
        user: 'User',
        password: 'Password',
        database: 'Database',
        sslMode: 'SSL Mode',
        containerName: 'Container Name (docker_exec mode)'
      },
      redis: {
        title: 'Redis',
        addr: 'Address (host:port)',
        username: 'Username',
        password: 'Password',
        db: 'Database Index',
        containerName: 'Container Name (docker_exec mode)'
      },
      s3: {
        enabled: 'Enable S3 Upload',
        profileID: 'Profile ID (Unique)',
        profileName: 'Profile Name',
        endpoint: 'Endpoint (Optional)',
        region: 'Region',
        bucket: 'Bucket',
        accessKeyID: 'Access Key ID',
        secretAccessKey: 'Secret Access Key',
        prefix: 'Object Prefix',
        forcePathStyle: 'Force Path Style',
        useSSL: 'Use SSL',
        setActive: 'Set as active after creation'
      }
    },
    sourceProfiles: {
      createTitle: 'Create Source Profile',
      editTitle: 'Edit Source Profile',
      empty: 'No source profiles yet, create one first',
      deleteConfirm: 'Delete source profile {profileID}?',
      columns: {
        profile: 'Profile',
        active: 'Active',
        connection: 'Connection',
        database: 'Database',
        updatedAt: 'Updated At',
        actions: 'Actions'
      }
    },
    s3Profiles: {
      createTitle: 'Create S3 Profile',
      editTitle: 'Edit S3 Profile',
      empty: 'No S3 profiles yet, create one first',
      editHint: 'Click "Edit" to modify profile details in the right drawer.',
      deleteConfirm: 'Delete S3 profile {profileID}?',
      columns: {
        profile: 'Profile',
        active: 'Active',
        storage: 'Storage',
        updatedAt: 'Updated At',
        actions: 'Actions'
      }
    },
    history: {
      total: '{count} jobs',
      empty: 'No backup jobs yet',
      columns: {
        jobID: 'Job ID',
        type: 'Type',
        status: 'Status',
        triggeredBy: 'Triggered By',
        pgProfile: 'PostgreSQL Profile',
        redisProfile: 'Redis Profile',
        s3Profile: 'S3 Profile',
        finishedAt: 'Finished At',
        artifact: 'Artifact',
        error: 'Error'
      },
      status: {
        queued: 'Queued',
        running: 'Running',
        succeeded: 'Succeeded',
        failed: 'Failed',
        partial_succeeded: 'Partial Succeeded'
      }
    },
    actions: {
      refresh: 'Refresh Status',
      disabledHint: 'Start datamanagementd first and ensure the socket is reachable.',
      reloadConfig: 'Reload Config',
      reloadSourceProfiles: 'Reload Source Profiles',
      reloadProfiles: 'Reload Profiles',
      newSourceProfile: 'New Source Profile',
      saveConfig: 'Save Config',
      configSaved: 'Configuration saved',
      testS3: 'Test S3 Connection',
      s3TestOK: 'S3 connection test succeeded',
      s3TestFailed: 'S3 connection test failed',
      newProfile: 'New Profile',
      saveProfile: 'Save Profile',
      activateProfile: 'Activate',
      profileIDRequired: 'Profile ID is required',
      profileNameRequired: 'Profile name is required',
      profileSelectRequired: 'Select a profile to edit first',
      profileCreated: 'S3 profile created',
      profileSaved: 'S3 profile saved',
      profileActivated: 'S3 profile activated',
      profileDeleted: 'S3 profile deleted',
      sourceProfileCreated: 'Source profile created',
      sourceProfileSaved: 'Source profile saved',
      sourceProfileActivated: 'Source profile activated',
      sourceProfileDeleted: 'Source profile deleted',
      createBackup: 'Create Backup Job',
      jobCreated: 'Backup job created: {jobID} ({status})',
      refreshJobs: 'Refresh Jobs',
      loadMore: 'Load More'
    }
  }
}
