//go:build unit

package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestInvoiceObjectStoreReloadsBackupTarget(t *testing.T) {
	ctx := t.Context()
	repo := newMockSettingRepo()
	writer := newTestBackupService(repo, nil, nil)
	cached := newMockObjectStore()
	reader := newTestBackupService(repo, nil, cached)
	cfg := BackupS3Config{
		Endpoint: "first", Region: "auto", Bucket: "original", ForcePathStyle: true,
		AccessKeyID: "fixture", SecretAccessKey: "initial", Prefix: "tenant/archive/",
	}
	_, err := writer.UpdateS3Config(ctx, cfg)
	require.NoError(t, err)
	original := cfg
	_, err = reader.getOrCreateStore(ctx, &original)
	require.NoError(t, err)

	// 另一实例保存配置不会清空 reader 持有的备份客户端。
	var created *mockObjectStore
	reader.storeFactory = func(gotCtx context.Context, got *BackupS3Config) (BackupObjectStore, error) {
		require.Equal(t, ctx, gotCtx)
		require.True(t, cfg == *got, "factory must receive the latest decrypted settings")
		created = newMockObjectStore()
		return created, nil
	}
	check := func() {
		t.Helper()
		_, err := writer.UpdateS3Config(ctx, cfg)
		require.NoError(t, err)
		created = nil
		store, prefix, err := reader.InvoiceObjectStore(ctx)
		require.NoError(t, err)
		require.NotNil(t, created)
		require.Same(t, created, store)
		require.Same(t, cached, reader.store)
		require.Same(t, &original, reader.s3Cfg)
		require.Equal(t, invoiceObjectPrefix(cfg.Prefix), prefix)
	}
	cfg.Endpoint = "second"
	check()
	cfg.Bucket = "replacement"
	check()
	cfg.SecretAccessKey = "rotated"
	check()
	cfg.Prefix = "tenant/other"
	check()
}

func TestInvoiceObjectStoreFailsClosed(t *testing.T) {
	ctx := t.Context()
	readErr := errors.New("settings unavailable")
	for _, tc := range []struct {
		name          string
		raw           string
		readErr, want error
	}{
		{"read failure", "", readErr, readErr},
		{"missing", "", ErrSettingNotFound, ErrBackupS3NotConfigured},
		{"empty", "", nil, ErrBackupS3NotConfigured},
		{"corrupt", "{", nil, ErrBackupS3ConfigCorrupt},
		{"incomplete", `{"bucket":"fixture"}`, nil, ErrBackupS3NotConfigured},
		{"blank bucket", `{"bucket":" ","access_key_id":"fixture","secret_access_key":"ENC:value"}`, nil, ErrBackupS3NotConfigured},
		{"decryption failed", `{"bucket":"fixture","access_key_id":"fixture","secret_access_key":"invalid"}`, nil, ErrBackupS3ConfigCorrupt},
		{"empty secret", `{"bucket":"fixture","access_key_id":"fixture","secret_access_key":"ENC:"}`, nil, ErrBackupS3ConfigCorrupt},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := newMockSettingRepo()
			repo.getValueErr = tc.readErr
			require.NoError(t, repo.Set(ctx, settingKeyBackupS3Config, tc.raw))
			svc := newTestBackupService(repo, nil, nil)
			svc.store, svc.s3Cfg = newMockObjectStore(), &BackupS3Config{}
			svc.storeFactory = func(context.Context, *BackupS3Config) (BackupObjectStore, error) {
				t.Fatal("invalid settings must not reach the factory")
				return nil, nil
			}
			store, prefix, err := svc.InvoiceObjectStore(ctx)
			require.ErrorIs(t, err, tc.want)
			require.Nil(t, store)
			require.Empty(t, prefix)
		})
	}
}

func TestInvoiceObjectStoreFactoryFailure(t *testing.T) {
	repo := newMockSettingRepo()
	seedS3Config(t, repo)
	svc := newTestBackupService(repo, nil, nil)
	failure := errors.New("client unavailable")
	svc.storeFactory = func(context.Context, *BackupS3Config) (BackupObjectStore, error) {
		return newMockObjectStore(), failure
	}
	store, prefix, err := svc.InvoiceObjectStore(t.Context())
	require.ErrorIs(t, err, failure)
	require.Nil(t, store)
	require.Empty(t, prefix)
}

func TestInvoiceObjectPrefix(t *testing.T) {
	sum := sha256.Sum256([]byte("backups"))
	for _, p := range []string{"", "/", "backups", "backups///"} {
		require.Equal(t, "invoice-files/"+hex.EncodeToString(sum[:]), invoiceObjectPrefix(p))
	}
	seen := make(map[string]bool)
	for _, p := range []string{"tenant/a", "tenant/A", "/tenant/a", "../路径", "invoice", "invoice-files", "invoice-files/archive", "billing-files"} {
		prefix := invoiceObjectPrefix(p)
		require.Regexp(t, `^(invoice-files|billing-files)/[a-f0-9]{64}$`, prefix)
		require.False(t, strings.HasPrefix(prefix, p) || strings.HasPrefix(p, prefix))
		require.False(t, seen[prefix])
		seen[prefix] = true
	}
}

func TestTicketStoreUsesIsolatedPrefix(t *testing.T) {
	ctx := t.Context()
	repo := newMockSettingRepo()
	s := newTestBackupService(repo, nil, newMockObjectStore())
	for _, prefix := range []string{"archive/", "ticket-images/", "ticket", "support-images/", "invoice-files/"} {
		_, err := s.UpdateS3Config(ctx, BackupS3Config{Bucket: "fixture", AccessKeyID: "fixture", SecretAccessKey: "fixture", Prefix: prefix})
		require.NoError(t, err)
		store, dir, err := s.TicketObjectStore(ctx)
		require.NoError(t, err)
		require.NotNil(t, store)
		require.NotEqual(t, invoiceObjectPrefix(prefix), dir)
		require.False(t, strings.HasPrefix(dir, strings.TrimRight(prefix, "/")))
	}
}
