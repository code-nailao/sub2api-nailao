//go:build unit

package service

import (
	"context"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

type backupContextAwareSettings struct{ *mockSettingRepo }

func (r backupContextAwareSettings) Set(ctx context.Context, key, value string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return r.mockSettingRepo.Set(ctx, key, value)
}

type cancelingBackupExport struct {
	*mockDumper
	cancel context.CancelFunc
	calls  int
}

func (d *cancelingBackupExport) Dump(ctx context.Context) (io.ReadCloser, error) {
	d.calls++
	return io.NopCloser(io.MultiReader(strings.NewReader("partial synthetic dump"), backupExportCancelReader{ctx, d.cancel})), nil
}

type backupExportCancelReader struct {
	context.Context
	cancel context.CancelFunc
}

func (r backupExportCancelReader) Read([]byte) (int, error) {
	r.cancel()
	return 0, r.Err()
}

func TestBackupCanceledExportKeepsPriorArchiveAndRecordsFailure(t *testing.T) {
	for _, flow := range []string{"scheduled", "manual"} {
		t.Run(flow, func(t *testing.T) {
			temp := t.TempDir()
			t.Setenv("TMPDIR", temp)
			repo := newMockSettingRepo()
			seedS3Config(t, repo)
			store := newMockObjectStore()
			svc := newTestBackupService(repo, &mockDumper{dumpData: []byte("prior synthetic dump")}, store)
			defer svc.bgCancel()
			svc.settingRepo = backupContextAwareSettings{repo}
			prior, err := svc.CreateBackup(t.Context(), "manual", 0)
			require.NoError(t, err)
			validArchive := append([]byte(nil), store.objects[prior.S3Key]...)
			require.NotEmpty(t, validArchive)

			var id string
			switch flow {
			case "scheduled":
				exportCtx, stopExport := context.WithCancel(t.Context())
				defer stopExport()
				dumper := &cancelingBackupExport{mockDumper: &mockDumper{}, cancel: stopExport}
				svc.dumper = dumper
				record, err := svc.createBackup(exportCtx, "scheduled", 0, &BackupScheduleConfig{})
				require.ErrorIs(t, err, context.Canceled)
				require.Equal(t, 1, dumper.calls)
				id = record.ID
			case "manual":
				dumper := &cancelingBackupExport{mockDumper: &mockDumper{}, cancel: svc.bgCancel}
				svc.dumper = dumper
				record, err := svc.StartBackup(t.Context(), "manual", 0)
				require.NoError(t, err)
				svc.wg.Wait()
				require.Equal(t, 1, dumper.calls)
				id = record.ID
			}

			failed, err := svc.GetBackupRecord(t.Context(), id)
			require.NoError(t, err)
			require.Equal(t, "failed", failed.Status)
			require.Contains(t, failed.ErrorMsg, "context canceled")
			require.Empty(t, failed.Progress)
			require.NotEmpty(t, failed.FinishedAt)
			entries, err := os.ReadDir(temp)
			require.NoError(t, err)
			require.Empty(t, entries, "partial gzip must be removed")
			require.Equal(t, map[string][]byte{prior.S3Key: validArchive}, store.objects)
			require.Empty(t, store.deletedKeys)

			restore := &mockDumper{}
			svc.dumper = restore
			require.NoError(t, svc.RestoreBackup(t.Context(), prior.ID))
			require.Equal(t, "prior synthetic dump", string(restore.restored))
		})
	}
}
