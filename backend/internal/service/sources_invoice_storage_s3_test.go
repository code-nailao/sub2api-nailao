//go:build unit

package service_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/repository"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

type invoiceStorageSettings struct {
	service.SettingRepository
	values map[string]string
}

func (s invoiceStorageSettings) GetValue(_ context.Context, key string) (string, error) {
	return s.values[key], nil
}

func (s invoiceStorageSettings) Set(_ context.Context, key, value string) error {
	s.values[key] = value
	return nil
}

func TestInvoiceObjectStoreUploadSmallObject(t *testing.T) {
	t.Setenv("AWS_CONFIG_FILE", os.DevNull)
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", os.DevNull)
	t.Setenv("AWS_EC2_METADATA_DISABLED", "true")

	payload := []byte{0x25, 0x00, 0xff, 0x0a}
	var receivedPath atomic.Value
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil || r.Method != http.MethodPut || r.Header.Get("Content-Type") != "application/pdf" ||
			r.ContentLength != int64(len(payload)) || !bytes.Equal(body, payload) {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		receivedPath.Store(r.URL.Path)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	key := make([]byte, 32)
	_, err := rand.Read(key)
	require.NoError(t, err)
	cfg := &config.Config{Totp: config.TotpConfig{EncryptionKeyConfigured: true, EncryptionKey: hex.EncodeToString(key)}}
	encryptor, err := repository.NewAESEncryptor(cfg)
	require.NoError(t, err)
	settings := invoiceStorageSettings{values: make(map[string]string)}
	svc := service.NewBackupService(settings, cfg, encryptor, repository.NewS3BackupStoreFactory(), nil)
	ctx := t.Context()
	_, err = svc.UpdateS3Config(ctx, service.BackupS3Config{
		Endpoint: server.URL, Bucket: "fixture", ForcePathStyle: true,
		AccessKeyID: rand.Text(), SecretAccessKey: rand.Text(),
	})
	require.NoError(t, err)
	store, prefix, err := svc.InvoiceObjectStore(ctx)
	require.NoError(t, err)
	objectKey := prefix + "/file.pdf"
	n, err := store.Upload(ctx, objectKey, bytes.NewReader(payload), "application/pdf")
	require.NoError(t, err)
	require.Equal(t, int64(len(payload)), n)
	require.Equal(t, "/fixture/"+objectKey, receivedPath.Load())
}
