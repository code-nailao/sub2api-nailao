//go:build unit || integration

package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"
)

func imageBufferTestKey(data []byte) imageDeliveryKey {
	return imageDeliveryKey{
		TaskID: "imgtask_buffer", UserID: 1, APIKeyID: 2, Target: strings.Repeat("a", 64),
		SHA256: fmt.Sprintf("%x", sha256.Sum256(data)), Size: int64(len(data)),
		ExpiresAt: time.Now().Add(time.Hour).Unix(),
	}
}

// An existing authenticated SecretEncryptor with a fresh, test-only key.
func imageBufferTestCipher(t *testing.T) SecretEncryptor {
	t.Helper()
	c := &liveAttestationAES{}
	_, err := rand.Read(c.key[:])
	require.NoError(t, err)
	return c
}

func TestImageDeliveryBufferValidation(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	b := newImageDeliveryBuffer(db, imageBufferTestCipher(t))
	ctx := t.Context()
	data := []byte{0x89, 'P', 'N', 'G', 0, 0xff}
	k := imageBufferTestKey(data)
	require.True(t, k.valid())
	for _, change := range []func(*imageDeliveryKey){
		func(k *imageDeliveryKey) { k.TaskID = "" },
		func(k *imageDeliveryKey) { k.TaskID = "task\nother" },
		func(k *imageDeliveryKey) { k.TaskID = "task/path" },
		func(k *imageDeliveryKey) { k.TaskID = strings.Repeat("x", 129) },
		func(k *imageDeliveryKey) { k.UserID = 0 },
		func(k *imageDeliveryKey) { k.APIKeyID = -1 },
		func(k *imageDeliveryKey) { k.Index = -1 },
		func(k *imageDeliveryKey) { k.Target = strings.Repeat("A", 64) },
		func(k *imageDeliveryKey) { k.Target = strings.Repeat("f", 63) },
		func(k *imageDeliveryKey) { k.SHA256 = strings.Repeat("g", 64) },
		func(k *imageDeliveryKey) { k.SHA256 = strings.Repeat("F", 64) },
		func(k *imageDeliveryKey) { k.Size = 0 },
		func(k *imageDeliveryKey) { k.Size = 32<<20 + 1 },
		func(k *imageDeliveryKey) { k.ExpiresAt = time.Now().Unix() },
	} {
		invalid := k
		change(&invalid)
		require.ErrorIs(t, b.Put(ctx, invalid, data), errImageBufferInvalid)
		got, err := b.Get(ctx, invalid)
		require.ErrorIs(t, err, errImageBufferInvalid)
		require.Nil(t, got)
	}
	require.ErrorIs(t, b.Put(ctx, k, data[:1]), errImageBufferInvalid)
	data[0]++
	require.ErrorIs(t, b.Put(ctx, k, data), errImageBufferInvalid)
	require.ErrorIs(t, b.Remove(ctx, k.TaskID, 0, k.APIKeyID), errImageBufferInvalid)
	require.ErrorIs(t, newImageDeliveryBuffer(db, nil).Put(ctx, k, data), errImageBufferUnavailable)
	_, err = newImageDeliveryBuffer(nil, b.encryptor).Get(ctx, k)
	require.ErrorIs(t, err, errImageBufferUnavailable)
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	require.ErrorIs(t, b.Put(canceled, k, data), context.Canceled)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestImageDeliveryBufferEnvelope(t *testing.T) {
	ctx := t.Context()
	c := imageBufferTestCipher(t)
	data := []byte{0xff, 0, '\n', 0x80, 0}
	k := imageBufferTestKey(data)
	expires := time.Unix(k.ExpiresAt-60, 0)
	header := k.header(expires.Unix())
	encrypt := func(plain string) string {
		t.Helper()
		sealed, err := c.Encrypt(plain)
		require.NoError(t, err)
		return sealed
	}
	sealed := encrypt(header + string(data))
	got, err := k.open(ctx, c, sealed, expires)
	require.NoError(t, err)
	require.Equal(t, data, got)

	reject := func(key imageDeliveryKey, payload string, expiry time.Time) {
		t.Helper()
		got, err := key.open(ctx, c, payload, expiry)
		require.ErrorIs(t, err, errImageBufferInvalid)
		require.Nil(t, got)
	}
	for _, change := range []func(*imageDeliveryKey){
		func(k *imageDeliveryKey) { k.TaskID += "x" },
		func(k *imageDeliveryKey) { k.UserID++ },
		func(k *imageDeliveryKey) { k.APIKeyID++ },
		func(k *imageDeliveryKey) { k.Index++ },
		func(k *imageDeliveryKey) { k.Target = strings.Repeat("b", 64) },
		func(k *imageDeliveryKey) { k.SHA256 = strings.Repeat("c", 64) },
		func(k *imageDeliveryKey) { k.Size++ },
		func(k *imageDeliveryKey) { k.ExpiresAt++ },
	} {
		other := k
		change(&other)
		require.True(t, other.valid())
		reject(other, sealed, expires)
	}
	reject(k, sealed, expires.Add(time.Second))
	reject(k, sealed, expires.Add(time.Millisecond))
	reject(k, sealed, time.Now().Add(-time.Minute))
	reject(k, sealed[:len(sealed)-1], expires)
	reject(k, encrypt("other-purpose\n"+header+string(data)), expires)
	reject(k, encrypt(header+string(data)+"x"), expires)
	data[0]--
	reject(k, encrypt(header+string(data)), expires)
}
