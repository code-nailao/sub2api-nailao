//go:build integration

package handler

import (
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/lib/pq"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func (f *teamKeyFixture) issueVersion(group int64, versions ...string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	body := fmt.Sprintf(`{"group_id":%d,"name":"choice","quota":1}`, group)
	c.Request = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/teams/%d/api-keys", f.team), strings.NewReader(body))
	for _, v := range versions {
		c.Request.Header.Add("X-Team-Group-Version", v)
	}
	c.Params = gin.Params{{Key: "id", Value: fmt.Sprint(f.team)}}
	c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: f.member})
	f.h.CreateKey(c)
	return w
}

func (f *teamKeyFixture) requireKeyCount(t *testing.T, want int) {
	t.Helper()
	var issued, associated int
	require.NoError(t, f.db.QueryRow(`SELECT (SELECT count(*) FROM api_keys),(SELECT count(*) FROM sources_team_keys)`).Scan(&issued, &associated))
	require.Equal(t, want, issued)
	require.Equal(t, want, associated)
}

func requireSelectionChanged(t *testing.T, w *httptest.ResponseRecorder) {
	t.Helper()
	require.Equal(t, http.StatusConflict, w.Code)
	require.Equal(t, "TEAM_GROUP_CHANGED", gjson.GetBytes(w.Body.Bytes(), "reason").String())
	require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
}

func TestSourcesTeamGroupVersionPostgres(t *testing.T) {
	f := newTeamKeyFixture(t)
	var other int64
	require.NoError(t, f.db.QueryRow("INSERT INTO groups(name,platform,rate_multiplier) VALUES('second',$1,2) RETURNING id", service.PlatformAnthropic).Scan(&other))
	selected := f.groupVersion(t, f.member, f.group)
	different := f.groupVersion(t, f.member, other)
	for _, headers := range [][]string{nil, {""}, {"stale"}, {selected, selected}, {selected + "," + different}, {different}} {
		requireSelectionChanged(t, f.issueVersion(f.group, headers...))
		f.requireKeyCount(t, 0)
	}
	for _, change := range []string{"name='edited'", "platform='openai'", "rate_multiplier=2.0001"} {
		t.Run(change, func(t *testing.T) {
			f.exec(t, "UPDATE groups SET "+change+" WHERE id=$1", f.group)
			require.NotEqual(t, selected, f.groupVersion(t, f.member, f.group))
			requireSelectionChanged(t, f.issueVersion(f.group, selected))
			f.requireKeyCount(t, 0)
			f.exec(t, "UPDATE groups SET name='fixture',platform=$2,rate_multiplier=2 WHERE id=$1", f.group, service.PlatformAnthropic)
		})
	}
	f.exec(t, "UPDATE groups SET sort_order=50,updated_at=now(),rate_multiplier=2.0000 WHERE id=$1", f.group)
	f.exec(t, "UPDATE groups SET rate_multiplier=3 WHERE id=$1", other)
	require.Equal(t, selected, f.groupVersion(t, f.member, f.group))
	require.Equal(t, 200, f.issueVersion(f.group, selected).Code)
	f.requireKeyCount(t, 1)
	f.exec(t, "UPDATE groups SET status='inactive' WHERE id=$1", f.group)
	require.Equal(t, 403, f.issueVersion(f.group).Code)
	require.Equal(t, 403, f.issueVersion(f.group, different).Code)
	f.requireKeyCount(t, 1)
}

// Synchronize on the exact transaction that blocks creation, not on a sleep
// or the length of the SQL fragment exposed by pg_stat_activity.
func (f *teamKeyFixture) waitForIssue(t *testing.T, tx *sql.Tx, version string) <-chan *httptest.ResponseRecorder {
	t.Helper()
	var pid int
	require.NoError(t, tx.QueryRow("SELECT pg_backend_pid()").Scan(&pid))
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- f.issueVersion(f.group, version) }()
	require.Eventually(t, func() bool {
		var blocked bool
		err := f.db.QueryRow("SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE datname=current_database() AND $1=ANY(pg_blocking_pids(pid)))", pid).Scan(&blocked)
		return err == nil && blocked
	}, 4*time.Second, 10*time.Millisecond)
	return done
}

func TestSourcesTeamGroupVersionWaitPostgres(t *testing.T) {
	f := newTeamKeyFixture(t)
	for _, lock := range []string{"team", "group"} {
		for _, change := range []string{"rate_multiplier=1.375", "platform='openai'", "name='updated'", "status='inactive'", "revoke"} {
			t.Run(lock+"/"+change, func(t *testing.T) {
				f.exec(t, "UPDATE groups SET name='fixture',platform=$2,status='active',rate_multiplier=2 WHERE id=$1", f.group, service.PlatformAnthropic)
				f.exec(t, "UPDATE users SET restrict_public_groups=true WHERE id=$1", f.owner)
				f.exec(t, "INSERT INTO user_allowed_groups(user_id,group_id) VALUES($1,$2) ON CONFLICT DO NOTHING", f.owner, f.group)
				version := f.groupVersion(t, f.member, f.group)
				tx, err := f.db.Begin()
				require.NoError(t, err)
				defer tx.Rollback()
				if lock == "team" {
					_, err = tx.Exec("SELECT id FROM sources_teams WHERE id=$1 FOR UPDATE", f.team)
				} else {
					_, err = tx.Exec("SELECT id FROM groups WHERE id=$1 FOR UPDATE", f.group)
				}
				require.NoError(t, err)
				done := f.waitForIssue(t, tx, version)
				if change == "revoke" {
					_, err = tx.Exec("DELETE FROM user_allowed_groups WHERE user_id=$1 AND group_id=$2", f.owner, f.group)
				} else {
					_, err = tx.Exec("UPDATE groups SET "+change+" WHERE id=$1", f.group)
				}
				require.NoError(t, err)
				require.NoError(t, tx.Commit())
				w := <-done
				if change == "revoke" || change == "status='inactive'" {
					require.Equal(t, 403, w.Code)
				} else {
					requireSelectionChanged(t, w)
				}
				f.requireKeyCount(t, 0)
			})
		}
	}
}

func TestSourcesTeamGroupVersionLocksThroughWritePostgres(t *testing.T) {
	f := newTeamKeyFixture(t)
	f.exec(t, "UPDATE users SET restrict_public_groups=true WHERE id IN ($1,$2)", f.member, f.owner)
	f.exec(t, "INSERT INTO user_allowed_groups(user_id,group_id) VALUES($1,$3),($2,$3)", f.member, f.owner, f.group)
	version := f.groupVersion(t, f.member, f.group)
	tx, err := f.db.Begin()
	require.NoError(t, err)
	defer tx.Rollback()
	_, err = tx.Exec("LOCK TABLE sources_team_keys IN SHARE MODE")
	require.NoError(t, err)
	done := f.waitForIssue(t, tx, version)
	// The association insert is blocked. The selected group and grants must
	// still be protected, and neither insert may be visible outside the transaction.
	f.requireKeyCount(t, 0)
	for _, probe := range []struct {
		query string
		id    int64
	}{
		{"SELECT id FROM groups WHERE id=$1 FOR UPDATE NOWAIT", f.group},
		{"SELECT id FROM users WHERE id=$1 FOR UPDATE NOWAIT", f.owner},
		{"SELECT id FROM users WHERE id=$1 FOR UPDATE NOWAIT", f.member},
		{"SELECT user_id FROM user_allowed_groups WHERE user_id=$1 FOR UPDATE NOWAIT", f.owner},
		{"SELECT user_id FROM user_allowed_groups WHERE user_id=$1 FOR UPDATE NOWAIT", f.member},
	} {
		_, err = f.db.Exec(probe.query, probe.id)
		var sqlErr *pq.Error
		require.True(t, errors.As(err, &sqlErr))
		require.Equal(t, pq.ErrorCode("55P03"), sqlErr.Code)
	}
	require.NoError(t, tx.Commit())
	require.Equal(t, 200, (<-done).Code)
	f.requireKeyCount(t, 1)
}
