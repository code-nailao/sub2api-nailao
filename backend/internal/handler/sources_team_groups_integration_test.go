//go:build integration

package handler

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestSourcesTeamGroupProjectionPostgres(t *testing.T) {
	f := newTeamKeyFixture(t)
	var other, private, ownerOnly, creatorOnly int64
	insert := func(name, platform string, id *int64) {
		t.Helper()
		require.NoError(t, f.db.QueryRow(`INSERT INTO groups(name,platform,rate_multiplier,sort_order)
 VALUES($1,$2,1.25,1) RETURNING id`, name, platform).Scan(id))
	}
	insert("alternative", service.PlatformOpenAI, &other)
	insert("private", service.PlatformGemini, &private)
	insert("owner only", service.PlatformOpenAI, &ownerOnly)
	insert("creator only", service.PlatformAnthropic, &creatorOnly)
	f.exec(t, "UPDATE groups SET is_exclusive=true WHERE id=$1", private)
	f.exec(t, "UPDATE groups SET sort_order=2 WHERE id=$1", f.group)
	f.exec(t, "UPDATE users SET restrict_public_groups=true WHERE id IN ($1,$2)", f.owner, f.member)
	f.exec(t, `INSERT INTO user_allowed_groups(user_id,group_id)
 SELECT u.id,g.id FROM users u CROSS JOIN groups g WHERE u.id IN ($1,$2)
 AND (g.id IN ($3,$4,$5) OR (u.id=$1 AND g.id=$6) OR (u.id=$2 AND g.id=$7))`,
		f.owner, f.member, f.group, other, private, ownerOnly, creatorOnly)
	// Recommendation settings are a display preference, never an authorization grant.
	f.exec(t, `INSERT INTO settings(key,value,updated_at) VALUES ($1,$2,now())
 ON CONFLICT(key) DO UPDATE SET value=excluded.value`, service.SettingKeyKeyRecommendedGroupIDs,
		fmt.Sprintf("%d,%d,%d,%d", f.group, private, ownerOnly, creatorOnly))
	list := func() []gjson.Result {
		t.Helper()
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodGet, fmt.Sprintf("/teams/%d/groups", f.team), nil)
		c.Params = gin.Params{{Key: "id", Value: fmt.Sprint(f.team)}}
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: f.member})
		f.h.AvailableGroups(c)
		require.Equal(t, http.StatusOK, w.Code)
		require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
		return gjson.GetBytes(w.Body.Bytes(), "data").Array()
	}
	got := list()
	require.Len(t, got, 2)
	for i, want := range []struct {
		id             int64
		name, platform string
		rate           float64
	}{
		{other, "alternative", service.PlatformOpenAI, 1.25},
		{f.group, "fixture", service.PlatformAnthropic, 2},
	} {
		version := got[i].Get("group_version")
		require.Equal(t, gjson.String, version.Type)
		require.NotEmpty(t, version.String())
		require.JSONEq(t, fmt.Sprintf(`{"id":%d,"name":%q,"platform":%q,"rate_multiplier":%g,"group_version":%q}`, want.id, want.name, want.platform, want.rate, version.String()), got[i].Raw)
	}
	create := func(id int64, status int) {
		t.Helper()
		f.call(t, f.h.CreateKey, f.member, 0, fmt.Sprintf(`{"name":"candidate","group_id":%d}`, id), "", status, got[0].Get("group_version").String())
	}
	create(other, http.StatusOK)
	for _, id := range []int64{private, ownerOnly, creatorOnly} {
		create(id, http.StatusForbidden)
	}
	// Unknown input fields are rejected by the decoder before a transaction starts.
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	body := fmt.Sprintf(`{"name":"candidate","group_id":%d,"platform":%q}`, private, service.PlatformOpenAI)
	c.Request = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/teams/%d/api-keys", f.team), strings.NewReader(body))
	c.Params = gin.Params{{Key: "id", Value: fmt.Sprint(f.team)}}
	c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: f.member})
	f.h.CreateKey(c)
	require.Equal(t, http.StatusBadRequest, w.Code)
	require.Equal(t, 1., f.number(t, "SELECT count(*) FROM sources_team_keys WHERE team_id=$1", f.team))

	f.exec(t, "UPDATE groups SET platform=$2 WHERE id=$1", f.group, service.PlatformOpenAI)
	changed := list()
	require.Len(t, changed, 2)
	require.Equal(t, service.PlatformOpenAI, changed[1].Get("platform").String())
	for _, change := range []string{
		"status='inactive'", "platform='composite'", "subscription_type='subscription'",
		"request_speed_selection_enabled=true", "platform='grok',upstream_rejection_billing_enabled=true,upstream_rejection_price=1",
		fmt.Sprintf("fallback_group_id=%d", other), fmt.Sprintf("fallback_group_id_on_invalid_request=%d", other),
		"deleted_at=now()",
	} {
		t.Run(change, func(t *testing.T) {
			t.Cleanup(func() {
				f.exec(t, `UPDATE groups SET status='active',platform=$2,subscription_type='standard',request_speed_selection_enabled=false,
 upstream_rejection_billing_enabled=false,fallback_group_id=NULL,fallback_group_id_on_invalid_request=NULL,
 deleted_at=NULL WHERE id=$1`, f.group, service.PlatformOpenAI)
			})
			f.exec(t, "UPDATE groups SET "+change+" WHERE id=$1", f.group)
			filtered := list()
			require.Len(t, filtered, 1)
			require.Equal(t, other, filtered[0].Get("id").Int())
			create(f.group, http.StatusForbidden)
		})
	}
	f.exec(t, "DELETE FROM user_allowed_groups WHERE group_id=$1 AND user_id=$2", other, f.owner)
	create(other, http.StatusForbidden)
}
