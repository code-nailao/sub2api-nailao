//go:build integration

package repository

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

// The harness owns its database and Redis. Only the remote object provider is
// synthetic. Never send a real image, use a production target or charge a user.
type nativeDeliveryObjects struct {
	writes   atomic.Int32
	verified atomic.Int32
	uploaded []byte
}

func (*nativeDeliveryObjects) ImageDeliveryID() string { return "persistent-fixture" }
func (o *nativeDeliveryObjects) Save(context.Context, string, string, []byte) (string, error) {
	o.writes.Add(1)
	return "", errors.New("storage interruption")
}
func (o *nativeDeliveryObjects) VerifyImageDelivery(context.Context, string, int64, string) (string, bool, error) {
	o.verified.Add(1)
	return "", true, nil
}
func (o *nativeDeliveryObjects) SaveImageDeliveryIfMissing(_ context.Context, k, _ string, data []byte) (string, error) {
	o.uploaded = append([]byte(nil), data...)
	return "https://images.invalid/" + k, nil
}

func TestImageDeliveryAcrossServiceRestart(t *testing.T) {
	ctx := t.Context()
	seed := make([]byte, 32)
	_, err := rand.Read(seed)
	require.NoError(t, err)
	cfg := config.Config{ImageTaskResultTTLSeconds: 720}
	cfg.Totp.EncryptionKey = hex.EncodeToString(seed)
	objects := &nativeDeliveryObjects{}
	start := func() *service.ImageTaskService {
		cipher, err := NewAESEncryptor(&cfg)
		require.NoError(t, err)
		resolver := service.NewImageStorageSettingService(nil, cipher, nil, func(context.Context, *config.ImageStorageConfig) (service.ImageStorage, error) {
			return objects, nil
		}, config.ImageStorageConfig{Enabled: true, Bucket: "test", AccessKeyID: "fixture", SecretAccessKey: "fixture"})
		wheel, err := service.NewTimingWheelService()
		require.NoError(t, err)
		t.Cleanup(wheel.Stop)
		return service.ProvideImageTaskService(NewImageTaskStore(integrationRedis), resolver, &cfg, integrationDB, wheel)
	}
	owner := service.ImageTaskOwner{UserID: 1<<57 + 3, APIKeyID: 1<<58 + 4}
	svc := start()
	accepted, err := svc.Create(ctx, owner)
	require.NoError(t, err)
	id := accepted.ID
	t.Cleanup(func() {
		_, _ = integrationDB.Exec("DELETE FROM sources_image_delivery_buffer WHERE task_id=$1", id)
		integrationRedis.Del(context.Background(), imageTaskKey(id))
	})
	initialTTL, err := integrationRedis.PTTL(ctx, imageTaskKey(id)).Result()
	require.NoError(t, err)
	run, err := svc.BeginExecution(ctx, owner, id)
	require.NoError(t, err)
	require.NotNil(t, run)
	data := []byte("generated-image-fixture")
	payload := json.RawMessage(`{"data":[{"b64_json":"` + base64.StdEncoding.EncodeToString(data) + `"}]}`)
	require.NoError(t, run.Complete(ctx, 200, payload))

	held, err := integrationRedis.Get(ctx, imageTaskKey(id)).Result()
	require.NoError(t, err)
	require.NotContains(t, held, "b64_json")
	require.NotContains(t, held, base64.StdEncoding.EncodeToString(data))
	require.Contains(t, held, "pending_verification")
	require.LessOrEqual(t, integrationRedis.PTTL(ctx, imageTaskKey(id)).Val(), initialTTL)
	var encrypted string
	require.NoError(t, integrationDB.QueryRowContext(ctx, "SELECT ciphertext FROM sources_image_delivery_buffer WHERE task_id=$1", id).Scan(&encrypted))
	require.NotContains(t, encrypted, string(data))
	require.NotContains(t, encrypted, base64.StdEncoding.EncodeToString(data))
	resumed := start()
	_, err = resumed.RecoverDelivery(ctx, service.ImageTaskOwner{UserID: owner.UserID, APIKeyID: owner.APIKeyID + 1}, id)
	require.ErrorIs(t, err, service.ErrImageTaskNotFound)
	view, err := resumed.Get(ctx, owner, id)
	require.NoError(t, err)
	require.Equal(t, service.ImageTaskStatusProcessing, view.Status)
	require.True(t, view.RequiresReview)
	require.Equal(t, accepted.ExpiresAt, view.ExpiresAt)
	require.Zero(t, objects.verified.Load())
	again, err := resumed.BeginExecution(ctx, owner, id)
	require.NoError(t, err)
	require.Nil(t, again)
	for range 2 {
		view, err = resumed.RecoverDelivery(ctx, owner, id)
		require.NoError(t, err)
		require.Equal(t, service.ImageTaskStatusCompleted, view.Status)
		require.Contains(t, view.ImageURL, id)
		require.InDelta(t, time.Now().Unix()+int64(cfg.ImageTaskResultTTLSeconds), view.ExpiresAt, 2)
	}
	require.Equal(t, data, objects.uploaded)
	require.EqualValues(t, 1, objects.verified.Load())
	require.EqualValues(t, 1, objects.writes.Load())
	var retained bool
	require.NoError(t, integrationDB.QueryRowContext(ctx, "SELECT EXISTS(SELECT FROM sources_image_delivery_buffer WHERE task_id=$1)", id).Scan(&retained))
	require.False(t, retained)
}
