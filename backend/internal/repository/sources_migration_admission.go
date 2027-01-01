package repository

import (
	"context"
	"database/sql"
	"io/fs"
	"regexp"
	"time"

	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/lib/pq"
)

// SourcesMigrationAdmission is a diagnostic receipt for the deploy tool. The
// runner still checks the approved plan while holding the migration lock.
type SourcesMigrationAdmission string

const (
	sourcesMigrationReady              SourcesMigrationAdmission = "ready"
	sourcesMigrationPlanUnverified     SourcesMigrationAdmission = "unverified plan"
	sourcesMigrationDatabaseUnverified SourcesMigrationAdmission = "unverified database"
	sourcesMigrationStatsUnverified    SourcesMigrationAdmission = "unverified session statistics"
	sourcesMigrationMutexBusy          SourcesMigrationAdmission = "blocked migration lock"
	sourcesMigrationRelationBusy       SourcesMigrationAdmission = "blocked relation locks"
	sourcesMigrationOldSnapshot        SourcesMigrationAdmission = "blocked old snapshot"
	sourcesMigrationLongTransaction                              = 10 * time.Second
)

func CheckSourcesMigrationAdmission(ctx context.Context, db *sql.DB, approved []string) (SourcesMigrationAdmission, error) {
	return checkSourcesMigrationAdmission(ctx, db, approved, sourcesMigrationLongTransaction)
}

func checkSourcesMigrationAdmission(ctx context.Context, db *sql.DB, approved []string, longAge time.Duration) (SourcesMigrationAdmission, error) {
	if err := CheckSourcesDeploymentMigrationPlan(ctx, db, approved); err != nil {
		return sourcesMigrationPlanUnverified, err
	}
	scope, err := sourcesMigrationScope(migrations.FS, approved)
	if err != nil {
		return sourcesMigrationPlanUnverified, err
	}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return sourcesMigrationDatabaseUnverified, err
	}
	defer func() { _ = tx.Rollback() }()
	var mutexBusy, relationBusy, oldSnapshot, statsHidden bool
	if err := tx.QueryRowContext(ctx, sourcesMigrationAdmissionSQL, migrationsAdvisoryLockID,
		scope.transactional, scope.concurrent, scope.broadIndexCheck,
		pq.Array(scope.createTables), pq.Array(scope.dropIndexes), longAge.Milliseconds(),
		scope.deepSeekRecovery, "public."+deepSeekUsageRecoveryIndex,
	).Scan(&mutexBusy, &relationBusy, &oldSnapshot, &statsHidden); err != nil {
		return sourcesMigrationDatabaseUnverified, err
	}
	if err := tx.Commit(); err != nil {
		return sourcesMigrationDatabaseUnverified, err
	}
	switch {
	case mutexBusy:
		return sourcesMigrationMutexBusy, nil
	case relationBusy:
		return sourcesMigrationRelationBusy, nil
	case oldSnapshot:
		return sourcesMigrationOldSnapshot, nil
	case statsHidden:
		return sourcesMigrationStatsUnverified, nil
	default:
		return sourcesMigrationReady, nil
	}
}

type sourcesMigrationLockScope struct {
	transactional    bool
	concurrent       bool
	broadIndexCheck  bool
	deepSeekRecovery bool
	createTables     []string
	dropIndexes      []string
}

const admissionIdentifier = `(?:[a-z_][a-z_0-9$]*|"(?:[^"]|"")+")`
const admissionRelation = admissionIdentifier + `(?:\s*\.\s*` + admissionIdentifier + `)?`

var (
	admissionCreateIndex = regexp.MustCompile(`(?i)^CREATE\s+(?:UNIQUE\s+)?INDEX\s+CONCURRENTLY\s+IF\s+NOT\s+EXISTS\s+` +
		admissionIdentifier + `\s+ON\s+(?:ONLY\s+)?(` + admissionRelation + `)(?:\s|\()`)
	admissionDropIndex = regexp.MustCompile(`(?i)^DROP\s+INDEX\s+CONCURRENTLY\s+IF\s+EXISTS\s+(` + admissionRelation + `)(?:\s+RESTRICT)?$`)
)

func sourcesMigrationScope(files fs.FS, approved []string) (sourcesMigrationLockScope, error) {
	var scope sourcesMigrationLockScope
	for _, name := range approved {
		content, err := fs.ReadFile(files, name)
		if err != nil {
			return scope, err
		}
		body := string(content)
		nonTx, err := validateMigrationExecutionMode(name, body)
		if err != nil {
			return scope, err
		}
		if !nonTx {
			scope.transactional = true
			continue
		}
		scope.concurrent = true
		scope.deepSeekRecovery = scope.deepSeekRecovery || name == deepSeekUsageRecoveryMigration
		for _, stmt := range splitSQLStatements(body) {
			stmt = stripSQLLineComment(stmt)
			if stmt == "" {
				continue
			}
			if match := admissionCreateIndex.FindStringSubmatch(stmt); match != nil {
				scope.createTables = append(scope.createTables, match[1])
			} else if match := admissionDropIndex.FindStringSubmatch(stmt); match != nil {
				scope.dropIndexes = append(scope.dropIndexes, match[1])
			} else {
				// Unfamiliar syntax widens observation. It must not silently
				// remove the lock check for an approved concurrent statement.
				scope.broadIndexCheck = true
			}
		}
	}
	return scope, nil
}

// Return booleans only. Do not select query text, user, database/client name or
// application_name. PIDs only correlate catalog rows inside this statement.
const sourcesMigrationAdmissionSQL = `
WITH this_database AS (
  SELECT oid FROM pg_catalog.pg_database WHERE datname = current_database()
), sessions AS MATERIALIZED (
  SELECT pid, state, backend_xmin IS NOT NULL
     AND xact_start < statement_timestamp() - $7::bigint * INTERVAL '1 millisecond' AS old_snapshot,
     xact_start < statement_timestamp() - $7::bigint * INTERVAL '1 millisecond' AS old_transaction
  FROM pg_catalog.pg_stat_activity
  WHERE datid = (SELECT oid FROM this_database) AND pid <> pg_backend_pid()
    AND (backend_type IS NULL OR backend_type IN ('client backend', 'parallel worker', 'logical replication worker'))
), locks AS MATERIALIZED (
  SELECT locktype, mode, granted, pid, relation, classid, objid, objsubid
  FROM pg_catalog.pg_locks
  WHERE database = (SELECT oid FROM this_database) AND pid IS DISTINCT FROM pg_backend_pid()
), create_targets AS (
  SELECT pg_catalog.to_regclass(name) AS oid FROM unnest($5::text[]) AS names(name)
), drop_targets AS (
  SELECT i.indrelid AS oid FROM unnest($6::text[]) AS names(name)
  JOIN pg_catalog.pg_index i ON i.indexrelid = pg_catalog.to_regclass(names.name)
), recovery_index AS (
  -- Only the approved recovery migration can need the short locked cleanup.
  -- Its runner still verifies the definition, privileges and dependencies.
  SELECT indexrelid, indrelid FROM pg_catalog.pg_index
  WHERE $8::boolean AND indexrelid = pg_catalog.to_regclass($9)
    AND indrelid = pg_catalog.to_regclass('public.deepseek_usage_journal')
    AND NOT indisvalid AND indislive
)
SELECT
  EXISTS (SELECT FROM locks WHERE locktype='advisory' AND objsubid=1
       AND classid=(($1::bigint >> 32) & 4294967295)::oid AND objid=($1::bigint & 4294967295)::oid),
  EXISTS (
    SELECT FROM locks l LEFT JOIN sessions s USING (pid)
    WHERE l.locktype='relation' AND (
      -- Transactional SQL can reach other tables through foreign keys and triggers.
      ($2::boolean AND (NOT l.granted OR l.mode IN ('ShareLock', 'ShareRowExclusiveLock', 'ExclusiveLock', 'AccessExclusiveLock')
                       OR l.pid IS NULL OR s.old_transaction))
      OR
      -- Existing strong table locks compete with concurrent index DDL. Older
      -- writers may also delay concurrent creation between scans.
      (($4::boolean OR l.relation IN (SELECT oid FROM create_targets UNION SELECT oid FROM drop_targets))
        AND (NOT l.granted OR l.mode IN ('ShareUpdateExclusiveLock', 'ShareLock', 'ShareRowExclusiveLock', 'ExclusiveLock', 'AccessExclusiveLock')
             OR (l.mode = 'RowExclusiveLock' AND (l.pid IS NULL OR s.old_transaction))))
      OR (($4::boolean OR l.relation IN (SELECT oid FROM drop_targets)) AND (l.pid IS NULL OR s.old_transaction))
      OR EXISTS (
        SELECT FROM recovery_index i
        -- Cleanup takes ACCESS EXCLUSIVE on the table and drops the index;
        -- any reader can conflict, even without a snapshot between statements.
        WHERE l.relation IN (i.indrelid, i.indexrelid)
           OR (l.relation = pg_catalog.to_regclass('public.schema_migrations')
               AND l.mode IN ('RowExclusiveLock', 'ShareUpdateExclusiveLock', 'ShareRowExclusiveLock',
                              'ExclusiveLock', 'AccessExclusiveLock'))
      )
    )
  ),
  $3::boolean AND EXISTS (SELECT FROM sessions WHERE old_snapshot),
  EXISTS (SELECT FROM sessions WHERE state IS NULL OR state = 'disabled')`
