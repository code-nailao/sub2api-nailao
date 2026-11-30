package repository

import (
	"context"
	"database/sql"
	"strings"
	"sync"
	"testing"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
)

func TestModelPlazaReferenceCAS(t *testing.T) {
	db, err := sql.Open("sqlite", "file:"+strings.ReplaceAll(t.Name(), "/", "_")+"?mode=memory&cache=shared")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`CREATE TABLE settings (id INTEGER PRIMARY KEY AUTOINCREMENT, key TEXT UNIQUE NOT NULL, value TEXT NOT NULL, updated_at DATETIME NOT NULL)`)
	require.NoError(t, err)
	client := dbent.NewClient(dbent.Driver(entsql.OpenDB(dialect.SQLite, db)))
	r := &settingRepository{client: client}
	ctx := context.Background()
	require.NoError(t, r.Set(ctx, "other-setting", "preserve"))
	start := make(chan struct{})
	var wg sync.WaitGroup
	results := make(chan bool, 2)
	errs := make(chan error, 2)
	for _, v := range []string{"first", "second"} {
		wg.Add(1)
		go func(v string) {
			defer wg.Done()
			<-start
			ok, err := r.CompareAndSwapModelPlazaReferencePrices(ctx, nil, v)
			results <- ok
			errs <- err
		}(v)
	}
	close(start)
	wg.Wait()
	close(results)
	close(errs)
	winners := 0
	for ok := range results {
		if ok {
			winners++
		}
	}
	for err := range errs {
		require.NoError(t, err)
	}
	require.Equal(t, 1, winners)
	old, err := r.GetValue(ctx, service.SettingKeyModelPlazaReferencePrices)
	require.NoError(t, err)
	ok, err := r.CompareAndSwapModelPlazaReferencePrices(ctx, &old, "updated")
	require.NoError(t, err)
	require.True(t, ok)
	ok, err = r.CompareAndSwapModelPlazaReferencePrices(ctx, &old, "stale")
	require.NoError(t, err)
	require.False(t, ok)
	ok, err = r.CompareAndSwapModelPlazaReferencePrices(ctx, nil, "overwrite")
	require.NoError(t, err)
	require.False(t, ok)
	value, err := r.GetValue(ctx, service.SettingKeyModelPlazaReferencePrices)
	require.NoError(t, err)
	require.Equal(t, "updated", value)
	value, err = r.GetValue(ctx, "other-setting")
	require.NoError(t, err)
	require.Equal(t, "preserve", value)
}
