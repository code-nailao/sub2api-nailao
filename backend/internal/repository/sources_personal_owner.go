package repository

import (
	"context"
	"crypto/rand"
	"database/sql"
	"database/sql/driver"
	"encoding/binary"
	"errors"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

// One session per busy pool, shared by all active admissions. No SQL
// transaction or per-user row lock survives the request's network I/O.
// PostgreSQL automatically drops the advisory lock on session/process death.
// A lost session cannot authorize a late send: dispatch compares the still
// live marker in a committed update before contacting the upstream.
type spendOwner struct {
	conn  *sql.Conn
	key   int64
	pid   int
	refs  int
	ready chan struct{}
}

var spendOwners = struct {
	sync.Mutex
	active map[*sql.DB]*spendOwner
}{active: make(map[*sql.DB]*spendOwner)}

func reserveSpendOwner(ctx context.Context, db *sql.DB) (*spendOwner, error) {
	// A session plus an independent short-lived SQL operation are required.
	if db.Stats().MaxOpenConnections == 1 {
		return nil, errors.New("personal spend protection requires a second database connection")
	}
	// Never wait on a pool or do I/O under the process-wide mutex. Other
	// databases and existing holders must be able to finish during an outage.
	for {
		spendOwners.Lock()
		current := spendOwners.active[db]
		if current == nil {
			owner := &spendOwner{refs: 1, ready: make(chan struct{})}
			spendOwners.active[db] = owner
			spendOwners.Unlock()
			err := owner.open(ctx, db)
			spendOwners.Lock()
			if err != nil {
				delete(spendOwners.active, db)
			}
			close(owner.ready)
			owner.ready = nil
			spendOwners.Unlock()
			if err != nil {
				return nil, err
			}
			return owner, nil
		}
		if ready := current.ready; ready != nil {
			spendOwners.Unlock()
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-ready:
				continue
			}
		}
		current.refs++
		spendOwners.Unlock()
		return current, nil
	}
}

func (o *spendOwner) open(ctx context.Context, db *sql.DB) error {
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	var token [8]byte
	if _, err := rand.Read(token[:]); err != nil {
		discardSpendSession(conn)
		return err
	}
	key := int64(binary.BigEndian.Uint64(token[:]))
	var locked bool
	if err = conn.QueryRowContext(ctx, "SELECT pg_backend_pid(),pg_try_advisory_lock($1::bigint)", key).Scan(&o.pid, &locked); err != nil || !locked {
		discardSpendSession(conn)
		return errors.New("personal spend owner unavailable")
	}
	o.conn, o.key = conn, key
	return nil
}

func discardSpendSession(conn *sql.Conn) {
	_ = conn.Raw(func(any) error { return driver.ErrBadConn })
	_ = conn.Close()
}

// A dedup claim and this exact association are committed with the debit,
// including when the worker batches unrelated requests from a single user.
func recordPersonalCharge(ctx context.Context, tx *sql.Tx, cmd *service.UsageBillingCommand, marker string) error {
	// A zero-cost bill can still have confirmed metered usage. Do not
	// silently equate an empty fallback breakdown with that evidence.
	if marker == "" || (cmd.BalanceCost <= 0 && cmd.InputTokens <= 0 && cmd.OutputTokens <= 0 && cmd.CacheReadTokens <= 0 && cmd.CacheCreationTokens <= 0) {
		return nil
	}
	return linkPersonalCharge(ctx, tx, cmd, marker, nil)
}

// A journal receipt supplies the exact dispatch even after its owner exited.
// Recheck the response and protocol acknowledgement in the debit transaction.
func linkPersonalCharge(ctx context.Context, tx *sql.Tx, cmd *service.UsageBillingCommand, marker string, tool *service.DeepSeekToolUsage) error {
	seq := cmd.PersonalDispatchSeq
	if cmd.PersonalSpendID == "" {
		seq = service.PersonalDispatchSequence(ctx)
	}
	if tool != nil && (seq <= 0 || marker == "" || cmd.PersonalSpendID != marker) {
		return service.ErrUsageBillingRequestConflict
	}
	if seq > 0 {
		// A bill from an earlier completed turn is valid, but must never
		// clear a newer unknown attempt on the same long-lived connection.
		res, err := tx.ExecContext(ctx, `UPDATE sources_personal_dispatches SET
			billing_request_id=$4,billing_fingerprint=$5,updated_at=clock_timestamp()
			WHERE user_id=$1 AND request_id=$2 AND seq=$3 AND outcome IN ('received','next','rejected')
			AND (NOT $6::boolean OR ((outcome='next' OR ($7::boolean AND outcome='received')) AND status_code BETWEEN 200 AND 299))
			AND ((billing_request_id IS NULL AND (NOT $6::boolean OR billing_fingerprint IS NULL))
			  OR (billing_request_id=$4 AND billing_fingerprint=$5))`,
			cmd.UserID, marker, seq, cmd.RequestID, cmd.RequestFingerprint, tool != nil, tool != nil && tool.Standalone)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n != 1 {
			return service.ErrUsageBillingRequestConflict
		}
	}
	res, err := tx.ExecContext(ctx, `UPDATE sources_personal_spends SET phase='charged',api_key_id=$3,
	billing_request_id=$4,billing_fingerprint=$5,updated_at=clock_timestamp()
	WHERE user_id=$1 AND request_id=$2 AND dispatch_seq=$6
	AND ((NOT $7::boolean AND (api_key_id IS NULL OR api_key_id=$3) AND phase IN ('admitted','sent','charged'))
	  OR ($7::boolean AND api_key_id=$3 AND owner_lock IS NOT NULL AND phase IN ('sent','unknown','charged')
	    AND (billing_fingerprint IS NULL OR (billing_request_id=$4 AND billing_fingerprint=$5))))`,
		cmd.UserID, marker, cmd.APIKeyID, cmd.RequestID, cmd.RequestFingerprint, seq, tool != nil)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n == 0 && seq > 0 {
		var earlier bool
		err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM sources_personal_spends WHERE
			user_id=$1 AND request_id=$2 AND api_key_id=$3 AND dispatch_seq>$4)`, cmd.UserID, marker, cmd.APIKeyID, seq).Scan(&earlier)
		if err == nil && earlier {
			return nil
		}
	}
	if err != nil || n != 1 {
		return service.ErrUsageBillingRequestConflict
	}
	return nil
}

// A statement timeout on a borrowed connection says nothing about the
// dedicated owner. Only a confirmed loss may retire it while peers are live.
// Probe from a separate connection: cancelling a timed-out query on the
// dedicated session itself could kill the very lock we are checking.
func (o *spendOwner) lost(db *sql.DB) bool {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	var held bool
	err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM pg_locks
	WHERE pid=$2 AND locktype='advisory' AND granted AND objsubid=1
	AND classid::bigint=(($1::bigint >> 32) & 4294967295)
	AND objid::bigint=($1::bigint & 4294967295))`, o.key, o.pid).Scan(&held)
	return err == nil && !held
}

func (o *spendOwner) release(db *sql.DB, checkSession bool) {
	broken := checkSession && o.lost(db)
	spendOwners.Lock()
	o.refs--
	if spendOwners.active[db] != o || o.ready != nil || (!broken && o.refs != 0) {
		spendOwners.Unlock()
		return
	}
	o.ready = make(chan struct{})
	spendOwners.Unlock()
	defer func() {
		spendOwners.Lock()
		delete(spendOwners.active, db)
		close(o.ready)
		spendOwners.Unlock()
	}()
	// The final reference always releases the session, even if cleanup
	// failed. Recovery can then verify this generation is no longer live.
	if broken {
		discardSpendSession(o.conn)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	var ok bool
	if err := o.conn.QueryRowContext(ctx, "SELECT pg_advisory_unlock($1::bigint)", o.key).Scan(&ok); err != nil || !ok {
		discardSpendSession(o.conn)
		return
	}
	_ = o.conn.Close()
}
