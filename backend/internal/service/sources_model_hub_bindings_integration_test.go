//go:build integration

package service

import (
	"testing"

	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/stretchr/testify/require"
)

func TestValidateHubBindingsPostgres(t *testing.T) {
	db := imageBufferPostgres(t)
	exec := func(t *testing.T, query string, args ...any) {
		t.Helper()
		_, err := db.ExecContext(t.Context(), query, args...)
		require.NoError(t, err)
	}
	for _, name := range []string{
		"001_init.sql", "003_subscription.sql", "005_schema_parity.sql",
		"029_add_group_claude_code_restriction.sql", "043b_add_group_invalid_request_fallback.sql",
		"081_add_group_account_filter.sql", "081_create_channels.sql", "154_account_spark_shadow.sql",
		"270_sources_request_speed.sql", "293_sources_api_key_routes.sql", "301_sources_teams.sql",
		"320_sources_model_hub_tasks.sql", "321_sources_model_hub_catalog.sql",
		"322_sources_model_hub_bindings.sql",
	} {
		raw, err := migrations.FS.ReadFile(name)
		require.NoError(t, err)
		exec(t, string(raw))
	}

	config := []HubBinding{{GroupID: 1, AccountIDs: []int64{2, 1}}}
	fresh := func(t *testing.T) {
		t.Helper()
		exec(t, `TRUNCATE groups, users, accounts, channels, sources_model_hub_bindings, sources_model_hub_tasks CASCADE;
			INSERT INTO groups(id,name,platform) VALUES (1,'hub','openai'),(2,'other','openai');
			INSERT INTO accounts(id,name,platform,type) SELECT id,'fixture','openai','apikey' FROM generate_series(1,3) id;
			INSERT INTO account_groups(account_id,group_id) VALUES (1,1),(2,1),(3,2);
			INSERT INTO users(id,email,password_hash) VALUES (1,'fixture','unused'),(2,'wallet','unused')`)
	}
	assertBound := func(t *testing.T, want bool) {
		t.Helper()
		var bound bool
		require.NoError(t, db.QueryRowContext(t.Context(),
			`SELECT EXISTS(SELECT 1 FROM sources_model_hub_bindings WHERE group_id=1)`).Scan(&bound))
		require.Equal(t, want, bound)
	}
	const personalKey = `INSERT INTO api_keys(id,user_id,key,name,group_id) VALUES (1,1,gen_random_uuid()::text,'fixture',1);`

	for _, tc := range []struct{ name, change string }{
		{"group platform", `UPDATE groups SET platform='other' WHERE id=1`},
		{"subscription", `UPDATE groups SET subscription_type='subscription' WHERE id=1`},
		{"speed selection", `UPDATE groups SET request_speed_selection_enabled=true WHERE id=1`},
		{"oauth only", `UPDATE groups SET require_oauth_only=true WHERE id=1`},
		{"deleted group", `UPDATE groups SET deleted_at=now() WHERE id=1`},
		{"fallback", `UPDATE groups SET fallback_group_id=2 WHERE id=1`},
		{"invalid request fallback", `UPDATE groups SET fallback_group_id_on_invalid_request=2 WHERE id=1`},
		{"incoming fallback", `UPDATE groups SET fallback_group_id=1 WHERE id=2`},
		{"incoming invalid request fallback", `UPDATE groups SET fallback_group_id_on_invalid_request=1 WHERE id=2`},
		{"channel", `INSERT INTO channels(id,name) VALUES (1,'fixture'); INSERT INTO channel_groups(channel_id,group_id) VALUES (1,1)`},
		{"missing account", `DELETE FROM account_groups WHERE account_id=2`},
		{"extra account", `UPDATE account_groups SET group_id=1 WHERE account_id=3`},
		{"wrong account with same count", `DELETE FROM account_groups WHERE account_id=2; UPDATE account_groups SET group_id=1 WHERE account_id=3`},
		{"shared account", `INSERT INTO account_groups(account_id,group_id) VALUES (2,2)`},
		{"account platform", `UPDATE accounts SET platform='other' WHERE id=2`},
		{"account type", `UPDATE accounts SET type='oauth' WHERE id=2`},
		{"deleted account", `UPDATE accounts SET deleted_at=now() WHERE id=2`},
		{"shadow", `UPDATE accounts SET parent_account_id=3,quota_dimension='spark' WHERE id=2`},
		{"parent", `UPDATE accounts SET parent_account_id=2,quota_dimension='spark' WHERE id=3`},
		{"preexisting key", personalKey},
		{"disabled key can be reactivated", personalKey + `UPDATE api_keys SET status='disabled'`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fresh(t)
			exec(t, tc.change)
			require.Error(t, ValidateHubBindings(t.Context(), db, config))
			assertBound(t, false)
		})
	}

	t.Run("serving preflight never changes the registry", func(t *testing.T) {
		fresh(t)
		require.NoError(t, validateHubRegistry(t.Context(), db, config, false))
		assertBound(t, false)
		require.NoError(t, validateHubRegistry(t.Context(), db, config, true))
		assertBound(t, true)
		exec(t, "UPDATE groups SET status='inactive'; UPDATE accounts SET status='inactive'")
		require.NoError(t, validateHubRegistry(t.Context(), db, []HubBinding{}, false))
		assertBound(t, true)
	})
	t.Run("one invalid group rolls back the entire configuration", func(t *testing.T) {
		fresh(t)
		both := []HubBinding{config[0], {GroupID: 2, AccountIDs: []int64{3}}}
		exec(t, `UPDATE groups SET subscription_type='subscription' WHERE id=2`)
		require.Error(t, ValidateHubBindings(t.Context(), db, both))
		assertBound(t, false)
	})

	t.Run("reordering is harmless but replacing an account requires explicit retirement", func(t *testing.T) {
		fresh(t)
		ctx := t.Context()
		require.NoError(t, ValidateHubBindings(ctx, db, config))
		require.Equal(t, []int64{2, 1}, config[0].AccountIDs)
		require.NoError(t, ValidateHubBindings(ctx, db, []HubBinding{{GroupID: 1, AccountIDs: []int64{1, 2}}}))
		exec(t, "UPDATE account_groups SET group_id=CASE account_id WHEN 2 THEN 2 ELSE 1 END WHERE account_id IN (2,3)")
		require.Error(t, ValidateHubBindings(ctx, db, []HubBinding{{GroupID: 1, AccountIDs: []int64{1, 3}}}))
		assertBound(t, true)
	})

	t.Run("restart preserves personal keys but rejects team and smart keys", func(t *testing.T) {
		fresh(t)
		ctx := t.Context()
		require.NoError(t, ValidateHubBindings(ctx, db, nil))
		exec(t, `INSERT INTO api_keys(id,user_id,key,name,group_id,deleted_at) VALUES (2,1,gen_random_uuid()::text,'retired',1,now())`)
		require.NoError(t, ValidateHubBindings(ctx, db, config))
		assertBound(t, true)
		exec(t, personalKey)
		require.NoError(t, ValidateHubBindings(ctx, db, config))
		require.Error(t, ValidateHubBindings(ctx, db, nil))
		assertBound(t, true)

		exec(t, `INSERT INTO sources_api_key_routes(api_key_id,position,group_id) VALUES (1,1,1),(1,2,2)`)
		require.Error(t, ValidateHubBindings(ctx, db, config))
		exec(t, `UPDATE api_keys SET group_id=2 WHERE id=1;
			DELETE FROM sources_api_key_routes;
			INSERT INTO sources_api_key_routes(api_key_id,position,group_id) VALUES (1,1,2),(1,2,1)`)
		require.Error(t, ValidateHubBindings(ctx, db, config))

		exec(t, `DELETE FROM sources_api_key_routes;
			INSERT INTO sources_teams(id,name,owner_user_id,wallet_user_id,max_members,max_api_keys) VALUES (1,'fixture',1,2,2,2);
			INSERT INTO sources_team_members(team_id,user_id,role) VALUES (1,1,'owner');
			UPDATE api_keys SET user_id=2,group_id=1 WHERE id=1;
			INSERT INTO sources_team_keys(api_key_id,team_id,user_id) VALUES (1,1,1)`)
		require.Error(t, ValidateHubBindings(ctx, db, config))
		assertBound(t, true)
	})

	t.Run("explicit removal requires disabled group and accounts, retired keys and final tasks", func(t *testing.T) {
		fresh(t)
		ctx := t.Context()
		require.NoError(t, ValidateHubBindings(ctx, db, config))
		exec(t, `INSERT INTO sources_model_hub_catalog(group_id,binding_digest,synced_at,paused)
			VALUES (1,'fixture',now(),false)`)
		assertPaused := func(want bool) {
			t.Helper()
			var paused bool
			require.NoError(t, db.QueryRowContext(ctx, `SELECT paused FROM sources_model_hub_catalog WHERE group_id=1`).Scan(&paused))
			require.Equal(t, want, paused)
		}
		remove := []HubBinding{}
		blocked := func() {
			t.Helper()
			require.Error(t, ValidateHubBindings(ctx, db, remove))
			assertBound(t, true)
			assertPaused(false)
		}
		exec(t, `UPDATE accounts SET status='disabled' WHERE id IN (1,2)`)
		blocked()
		exec(t, `UPDATE groups SET status='disabled' WHERE id=1; UPDATE accounts SET status='active' WHERE id=2`)
		blocked()
		exec(t, personalKey+`UPDATE accounts SET status='disabled' WHERE id=2`)
		blocked()
		exec(t, `UPDATE api_keys SET deleted_at=now();
			INSERT INTO sources_model_hub_tasks(id,user_id,api_key_id,group_id,account_id,account_ref,capability,
				path,model,stream,fingerprint,rate,hold,max_cost,account_rate,account_default,account_hold,
				account_concurrency,user_concurrency,state,next_at)
			VALUES ('task',1,1,1,2,'fixture','video','/videos','fixture',false,'fixture',1,0,'1',1,true,0,1,1,'reserved',now())`)
		for _, state := range []string{"reserved", "sending", "running", "review"} {
			exec(t, `UPDATE sources_model_hub_tasks SET state=$1`, state)
			blocked()
		}
		exec(t, `UPDATE sources_model_hub_tasks SET state='released'`)
		require.Error(t, ValidateHubBindings(ctx, db, nil))
		assertPaused(false)
		require.NoError(t, ValidateHubBindings(ctx, db, remove))
		assertBound(t, false)
		assertPaused(true)
		require.NoError(t, ValidateHubBindings(ctx, db, nil))
	})
}
