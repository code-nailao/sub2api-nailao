package handler

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
	"sources.local/mediaengine"
)

func TestAsyncImageErrorsDoNotExposeImplementation(t *testing.T) {
	_, _, invalid := service.SourcesMediaEngineAuditInput("/v1/images/generations/async", "application/json", []byte(`{"model":"unsupported-model","prompt":"test"}`))
	if invalid == nil {
		t.Fatal("invalid model unexpectedly accepted")
	}
	for _, err := range []error{fmt.Errorf("invalid media engine request: %w", invalid), errors.New("media engine https://private-provider.invalid credential unavailable"), errors.New("legacyname https://private-provider.invalid credential unavailable")} {
		out := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(out)
		sourcesImageError(c, err)
		for _, forbidden := range []string{"media engine", "media-engine", "legacyname", "upstream", "provider", "private-provider.invalid", "credential"} {
			if strings.Contains(strings.ToLower(out.Body.String()), forbidden) {
				t.Fatalf("public error leaks implementation: %s", out.Body)
			}
		}
	}
}
func TestAsyncImagePublicTaskDoesNotExposeProviderFailures(t *testing.T) {
	for _, phase := range []string{"failed", "unknown", "delivery_review"} {
		for _, failure := range []string{"upstream_failed", "provider_rejected", "media engine https://private-provider.invalid", "legacyname https://private-provider.invalid"} {
			raw, _ := json.Marshal(sourcesPublicImageTask(&mediaengine.Task{ID: "image-test", Phase: phase, Failure: failure}, mediaengine.RecoverySummary{}))
			for _, forbidden := range []string{"media engine", "media-engine", "legacyname", "upstream", "provider", "https://"} {
				if strings.Contains(strings.ToLower(string(raw)), forbidden) {
					t.Fatalf("public task leaks implementation: %s", raw)
				}
			}
		}
	}
}

func TestAsyncImageRecoveryStatusFollowsEngine(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.Chmod(dir, 0700))
	store, err := mediaengine.Open(dir, make([]byte, 32), mediaengine.Namespace{})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	enabled := true
	producer, err := mediaengine.NewProducer(store, mediaengine.Options{
		RecoveryPolicy:  &mediaengine.RecoveryPolicy{ID: "fixture-policy", EffectiveFrom: 1, TimeoutSeconds: 3600, MaxReleaseAmount: "1", MaxClosuresPerAccount24h: 5},
		RecoveryEnabled: func() bool { return enabled },
	})
	require.NoError(t, err)
	h := AsyncImageHandler{mediaEngine: &service.SourcesMediaEngine{Engine: &mediaengine.Engine{Producer: producer}}}
	owner := mediaengine.Owner{UserID: 1, KeyID: 2, GroupID: 3}
	task, err := producer.Create(mediaengine.Input{
		Owner: owner, IdempotencyKey: "fixture", PayloadHash: strings.Repeat("b", 64),
		Body: json.RawMessage(`{"prompt":"private-input"}`), Ticket: json.RawMessage(`{}`),
		Credential: mediaengine.Credential{AccountID: 4},
	})
	require.NoError(t, err)
	task.Phase = "unknown"
	task.SubmittedAt = task.CreatedAt + 10
	poll := func() gjson.Result {
		t.Helper()
		require.NoError(t, store.Save(task))
		out := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(out)
		c.Request = httptest.NewRequest("GET", "/v1/images/tasks/"+task.ID, nil)
		c.Params = gin.Params{{Key: "task_id", Value: task.ID}}
		c.Set(string(middleware.ContextKeyAPIKey), &service.APIKey{ID: owner.KeyID, UserID: owner.UserID, GroupID: &owner.GroupID, Group: &service.Group{ID: owner.GroupID}})
		h.Get(c)
		require.Equal(t, 200, out.Code)
		require.Equal(t, "no-store", out.Header().Get("Cache-Control"))
		require.NotContains(t, out.Body.String(), "private-input")
		require.NotContains(t, out.Body.String(), "fixture-policy")
		return gjson.ParseBytes(out.Body.Bytes())
	}
	auto := poll()
	require.Equal(t, "processing", auto.Get("status").String())
	require.False(t, auto.Get("requires_review").Exists())
	require.False(t, auto.Get("review_reason").Exists())
	require.Equal(t, "recovering", auto.Get("recovery_status").String())
	require.Equal(t, task.SubmittedAt+3600, auto.Get("recovery_deadline_at").Int())

	enabled = false
	manual := poll()
	require.True(t, manual.Get("requires_review").Bool())
	require.Equal(t, "manual_required", manual.Get("recovery_status").String())
	require.False(t, manual.Get("recovery_deadline_at").Exists())
	enabled = true
	task.RecoveryManualReason = "financial_conflict"
	require.True(t, poll().Get("requires_review").Bool())
	task.RecoveryManualReason = ""
	task.Phase = "delivery_review"
	require.True(t, poll().Get("requires_review").Bool())
	task.Phase = "failed"
	task.Failure = "automatic_unknown_release"
	closed := poll()
	require.Equal(t, "failed", closed.Get("status").String())
	require.Equal(t, "image_task_closed", closed.Get("error.code").String())
	require.False(t, closed.Get("requires_review").Exists())
}
