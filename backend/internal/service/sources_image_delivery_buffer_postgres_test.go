//go:build integration

package service

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/migrations"
	_ "github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

// Never accept an application DSN. The private directory also isolates the
// socket from other clusters without opening a TCP listener.
func imageBufferPostgres(t *testing.T) *sql.DB {
	t.Helper()
	out, err := exec.Command("pg_config", "--bindir").Output()
	require.NoError(t, err)
	bin := strings.TrimSpace(string(out))
	require.True(t, filepath.IsAbs(bin))
	root, err := os.MkdirTemp("/tmp", "image-buffer-pg-")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, os.RemoveAll(root)) })
	run := func(tool string, args ...string) {
		t.Helper()
		cmd := exec.Command(filepath.Join(bin, tool), args...)
		cmd.Env = []string{"LC_ALL=C", "HOME=" + root, "PATH=" + os.Getenv("PATH")}
		require.NoError(t, cmd.Run(), tool)
	}
	data := filepath.Join(root, "data")
	run("initdb", "-D", data, "-U", "buffer_test", "--no-sync", "-E", "UTF8", "--auth-local=trust", "--auth-host=reject")
	run("pg_ctl", "-D", data, "-l", filepath.Join(root, "log"), "-o", "-F -k "+root+" -c listen_addresses=''", "-w", "start")
	t.Cleanup(func() { run("pg_ctl", "-D", data, "-m", "fast", "-w", "stop") })

	t.Setenv("PGPASSFILE", os.DevNull)
	t.Setenv("PGPASSWORD", "")
	db, err := sql.Open("postgres", "host="+root+" user=buffer_test dbname=postgres sslmode=disable statement_timeout=15000")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	var isolated bool
	require.NoError(t, db.QueryRow(`
		SELECT inet_server_addr() IS NULL AND current_setting('listen_addresses')=''
		   AND current_setting('unix_socket_directories')=$1`, root).Scan(&isolated))
	require.True(t, isolated)
	schema, err := migrations.FS.ReadFile("299_sources_image_delivery_buffer.sql")
	require.NoError(t, err)
	for range 2 {
		_, err = db.Exec(string(schema))
		require.NoError(t, err)
	}
	return db
}

func TestImageDeliveryBufferPostgres(t *testing.T) {
	db := imageBufferPostgres(t)
	b := newImageDeliveryBuffer(db, imageBufferTestCipher(t))
	data := []byte{0x89, 'P', 'N', 'G', 0, 0xff, '\n', 0x80}
	fresh := func(t *testing.T) imageDeliveryKey {
		t.Helper()
		_, err := db.Exec("DELETE FROM sources_image_delivery_buffer")
		require.NoError(t, err)
		return imageBufferTestKey(data)
	}

	t.Run("write once, independent slots and owner-scoped deletion", func(t *testing.T) {
		ctx, k := t.Context(), fresh(t)
		k.ExpiresAt = time.Now().Add(24 * time.Hour).Unix()
		before := time.Now()
		require.NoError(t, b.Put(ctx, k, data))
		var sealed string
		var expiry time.Time
		require.NoError(t, db.QueryRow("SELECT ciphertext, expires_at FROM sources_image_delivery_buffer").Scan(&sealed, &expiry))
		require.NotContains(t, sealed, string(data))
		require.NotContains(t, sealed, k.Target)
		require.NotContains(t, sealed, k.SHA256)
		require.GreaterOrEqual(t, expiry.Unix(), before.Add(6*time.Hour).Unix())
		require.LessOrEqual(t, expiry.Unix(), time.Now().Add(6*time.Hour).Unix())

		restarted := newImageDeliveryBuffer(db, b.encryptor)
		require.NoError(t, restarted.Put(ctx, k, data))
		var unchanged bool
		require.NoError(t, db.QueryRow("SELECT ciphertext=$1 AND expires_at=$2 FROM sources_image_delivery_buffer", sealed, expiry).Scan(&unchanged))
		require.True(t, unchanged)
		changed := k
		changed.Target = strings.Repeat("b", 64)
		require.Error(t, b.Put(ctx, changed, data))
		replacement := bytes.Repeat([]byte{0xab}, len(data))
		changed = k
		changed.SHA256 = imageBufferTestKey(replacement).SHA256
		require.Error(t, b.Put(ctx, changed, replacement))

		next := changed
		next.Index++
		require.NoError(t, b.Put(ctx, next, replacement))
		other := k
		other.TaskID += "_other"
		other.ExpiresAt = time.Now().Add(time.Hour).Unix()
		require.NoError(t, b.Put(ctx, other, data))
		require.NoError(t, db.QueryRow("SELECT expires_at FROM sources_image_delivery_buffer WHERE task_id=$1", other.TaskID).Scan(&expiry))
		require.Equal(t, other.ExpiresAt, expiry.Unix())
		for _, owner := range [][2]int64{{k.UserID + 1, k.APIKeyID}, {k.UserID, k.APIKeyID + 1}} {
			wrong := k
			wrong.UserID, wrong.APIKeyID = owner[0], owner[1]
			got, err := b.Get(ctx, wrong)
			require.ErrorIs(t, err, sql.ErrNoRows)
			require.Nil(t, got)
			require.Error(t, b.Put(ctx, wrong, data))
			wrong.Index = 2
			require.Error(t, b.Put(ctx, wrong, data))
			require.NoError(t, b.Remove(ctx, k.TaskID, wrong.UserID, wrong.APIKeyID))
		}
		got, err := restarted.Get(ctx, k)
		require.NoError(t, err)
		require.Equal(t, data, got)
		got, err = b.Get(ctx, next)
		require.NoError(t, err)
		require.Equal(t, replacement, got)
		for range 2 {
			require.NoError(t, b.Remove(ctx, k.TaskID, k.UserID, k.APIKeyID))
		}
		for _, removed := range []imageDeliveryKey{k, next} {
			_, err := b.Get(ctx, removed)
			require.ErrorIs(t, err, sql.ErrNoRows)
		}
		got, err = b.Get(ctx, other)
		require.NoError(t, err)
		require.Equal(t, data, got)
	})

	t.Run("reject moved, expired and corrupt copies", func(t *testing.T) {
		ctx, k := t.Context(), fresh(t)
		require.NoError(t, b.Put(ctx, k, data))
		_, err := newImageDeliveryBuffer(db, imageBufferTestCipher(t)).Get(ctx, k)
		require.ErrorIs(t, err, errImageBufferInvalid)
		_, err = db.Exec("UPDATE sources_image_delivery_buffer SET user_id=user_id+1")
		require.NoError(t, err)
		k.UserID++
		_, err = b.Get(ctx, k)
		require.ErrorIs(t, err, errImageBufferInvalid)
		k.UserID--
		_, err = db.Exec("UPDATE sources_image_delivery_buffer SET user_id=user_id-1, expires_at=expires_at-interval '1 second'")
		require.NoError(t, err)
		_, err = b.Get(ctx, k)
		require.ErrorIs(t, err, errImageBufferInvalid)
		_, err = db.Exec("UPDATE sources_image_delivery_buffer SET expires_at=expires_at+interval '1 second', ciphertext='damaged'")
		require.NoError(t, err)
		require.Error(t, b.Put(ctx, k, data))
		_, err = b.Get(ctx, k)
		require.ErrorIs(t, err, errImageBufferInvalid)
		_, err = db.Exec(`UPDATE sources_image_delivery_buffer
			SET stored_at=now()-interval '2 hours', expires_at=now()-interval '1 hour'`)
		require.NoError(t, err)
		_, err = b.Get(ctx, k)
		require.ErrorIs(t, err, sql.ErrNoRows)
		require.Error(t, b.Put(ctx, k, data))
	})

	t.Run("bounded expiry sweep skips locked rows", func(t *testing.T) {
		ctx, k := t.Context(), fresh(t)
		require.NoError(t, b.Put(ctx, k, data))
		_, err := db.Exec(`INSERT INTO sources_image_delivery_buffer
			(task_id,image_index,user_id,api_key_id,stored_at,expires_at,ciphertext)
			SELECT 'expired', n, 1, 2, now()-interval '2 hours', now()-interval '1 hour', 'expired'
			FROM generate_series(0,$1::int) n`, imageBufferBatch+1)
		require.NoError(t, err)
		tx, err := db.Begin()
		require.NoError(t, err)
		defer tx.Rollback()
		_, err = tx.Exec("SELECT 1 FROM sources_image_delivery_buffer WHERE task_id='expired' AND image_index=0 FOR UPDATE")
		require.NoError(t, err)
		require.NoError(t, b.Prune(ctx))
		var count int
		require.NoError(t, db.QueryRow("SELECT count(*) FROM sources_image_delivery_buffer WHERE task_id='expired'").Scan(&count))
		require.Equal(t, 2, count)
		require.NoError(t, tx.Rollback())
		require.NoError(t, b.Prune(ctx))
		require.NoError(t, db.QueryRow("SELECT count(*) FROM sources_image_delivery_buffer").Scan(&count))
		require.Equal(t, 1, count)
		_, err = b.Get(ctx, k)
		require.NoError(t, err)
	})

	t.Run("busy database fails quickly", func(t *testing.T) {
		k := fresh(t)
		tx, err := db.Begin()
		require.NoError(t, err)
		defer tx.Rollback()
		var locked bool
		require.NoError(t, tx.QueryRow(imageBufferLockSQL).Scan(&locked))
		require.True(t, locked)
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
		defer cancel()
		require.ErrorIs(t, b.Put(ctx, k, data), errImageBufferBusy)
		_, err = tx.Exec("LOCK TABLE sources_image_delivery_buffer IN ACCESS EXCLUSIVE MODE")
		require.NoError(t, err)
		require.Error(t, b.Prune(ctx))
		// Lowering MaxOpenConns alone can leave a previously idle
		// connection available beside the one held by tx.
		db.SetMaxIdleConns(0)
		defer db.SetMaxIdleConns(2)
		db.SetMaxOpenConns(1)
		defer db.SetMaxOpenConns(0)
		require.Equal(t, 1, db.Stats().OpenConnections)
		require.ErrorIs(t, b.Put(ctx, k, data), context.DeadlineExceeded)
		require.NoError(t, ctx.Err())
		require.NoError(t, tx.Rollback())
		require.NoError(t, b.Put(ctx, k, data))
	})

	t.Run("raw size boundary", func(t *testing.T) {
		fresh(t)
		raw := make([]byte, 32<<20+1)
		raw[0] = 0xff
		require.ErrorIs(t, b.Put(t.Context(), imageBufferTestKey(raw), raw), errImageBufferInvalid)
		raw = raw[:32<<20]
		k := imageBufferTestKey(raw)
		require.NoError(t, b.Put(t.Context(), k, raw))
		got, err := b.Get(t.Context(), k)
		require.NoError(t, err)
		require.True(t, bytes.Equal(raw, got))
	})

	t.Run("atomic ciphertext quotas", func(t *testing.T) {
		ctx, k := t.Context(), fresh(t)
		k.TaskID = "candidate-0"
		probe, err := b.encryptor.Encrypt(k.header(k.ExpiresAt) + string(data))
		require.NoError(t, err)
		// Compressible synthetic rows leave exactly one ciphertext of room.
		// The first user's existing rows belong to a different API key.
		_, err = db.Exec(`INSERT INTO sources_image_delivery_buffer
			(task_id,image_index,user_id,api_key_id,expires_at,ciphertext)
			SELECT 'seed', n, $1, $2, now()+interval '1 hour',
			       repeat('x', 16777216 - CASE WHEN n=1 THEN $3::int ELSE 0 END)
			FROM generate_series(1,6) n`, k.UserID, k.APIKeyID+1, len(probe))
		require.NoError(t, err)

		race := func(global bool, limit int64) {
			t.Helper()
			type result struct {
				key imageDeliveryKey
				err error
			}
			start, done := make(chan struct{}), make(chan result, 8)
			for i := range cap(done) {
				candidate := k
				candidate.TaskID = fmt.Sprintf("candidate-%d", i)
				if global {
					candidate.UserID = int64(i + 2)
				}
				go func() {
					<-start
					done <- result{candidate, newImageDeliveryBuffer(db, b.encryptor).Put(ctx, candidate, data)}
				}()
			}
			close(start)
			var winner imageDeliveryKey
			var wins int
			for range cap(done) {
				r := <-done
				if r.err == nil {
					winner, wins = r.key, wins+1
				} else {
					require.True(t, errors.Is(r.err, errImageBufferFull) || errors.Is(r.err, errImageBufferBusy), "%v", r.err)
				}
			}
			require.Equal(t, 1, wins)
			require.NoError(t, b.Put(ctx, winner, data))
			winner.Index++
			require.ErrorIs(t, b.Put(ctx, winner, data), errImageBufferFull)
			var total int64
			require.NoError(t, db.QueryRow("SELECT sum(octet_length(ciphertext)) FROM sources_image_delivery_buffer").Scan(&total))
			require.Equal(t, limit, total)
		}

		race(false, 96<<20)
		_, err = db.Exec(`DELETE FROM sources_image_delivery_buffer WHERE task_id<>'seed';
			INSERT INTO sources_image_delivery_buffer (task_id,image_index,user_id,api_key_id,expires_at,ciphertext)
			SELECT 'fill-'||n, 0, n+10, n+10, now()+interval '1 hour', repeat('x',16777216)
			FROM generate_series(1,26) n`)
		require.NoError(t, err)
		race(true, 512<<20)
	})
}
