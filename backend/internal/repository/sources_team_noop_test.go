//go:build unit

package repository

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func teamNoopFixture(t *testing.T) (*service.UsageBillingCommand, []byte) {
	t.Helper()
	group := int64(5)
	hold := service.TeamHold{TeamKeyBinding: service.TeamKeyBinding{TeamID: 1, WalletID: 2, MemberID: 3, KeyID: 4, GroupID: group}, ID: "private-hold", RequestID: "private-request"}
	cmd := &service.UsageBillingCommand{UserID: 2, APIKeyID: 4, RequestID: hold.RequestID, TeamHold: &hold, BalanceCost: 1, TeamUsage: &service.UsageLog{UserID: 2, APIKeyID: 4, RequestID: hold.RequestID, GroupID: &group, ActualCost: 1, InputTokens: 2}}
	cmd.Normalize()
	receipt, err := teamReceipt(cmd)
	require.NoError(t, err)
	return cmd, receipt
}

func expectTeamLock(m sqlmock.Sqlmock, request, state, phase string, receipt []byte) {
	m.ExpectBegin()
	m.ExpectQuery("SELECT wallet_user_id").WillReturnRows(sqlmock.NewRows([]string{"wallet"}).AddRow(2))
	m.ExpectQuery("SELECT h.user_id").WillReturnRows(sqlmock.NewRows([]string{"member", "key", "request", "state", "phase", "evidence"}).AddRow(3, 4, request, state, phase, receipt))
}

func TestTeamNoopRollback(t *testing.T) {
	for _, op := range []string{"normal", "receipt", "settled", "release", "observe", "recorded"} {
		t.Run(op, func(t *testing.T) {
			var log bytes.Buffer
			old := slog.Default()
			slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
			t.Cleanup(func() { slog.SetDefault(old) })
			db, m, err := sqlmock.New()
			require.NoError(t, err)
			cmd, receipt := teamNoopFixture(t)
			billing := &usageBillingRepository{db: db}
			keys := &apiKeyRepository{sql: db}
			cleanup := errors.New("private-driver-text")
			query := errors.New("second transaction failed")
			switch op {
			case "release":
				m.ExpectBegin()
				m.ExpectQuery("SELECT id FROM sources_teams").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))
				m.ExpectQuery("UPDATE sources_team_holds").WillReturnRows(sqlmock.NewRows([]string{"amount"}))
				m.ExpectRollback().WillReturnError(cleanup)
				err = keys.ReleaseTeam(t.Context(), *cmd.TeamHold)
			case "observe":
				m.ExpectBegin()
				m.ExpectExec("UPDATE sources_team_holds").WillReturnResult(sqlmock.NewResult(0, 0))
				m.ExpectRollback().WillReturnError(cleanup)
				err = keys.ObserveTeam(t.Context(), *cmd.TeamHold, "sent", "private-reason", "private-ref")
			default:
				state, phase := "settled", "settled"
				if op == "recorded" {
					state, phase = "held", "recorded"
				}
				expectTeamLock(m, cmd.RequestID, state, phase, receipt)
				rb := m.ExpectRollback()
				if op == "receipt" || op == "recorded" {
					rb.WillReturnError(cleanup)
				}
				// Matching evidence in the first transaction never substitutes for the second read.
				if op == "recorded" {
					m.ExpectBegin()
					m.ExpectQuery("SELECT wallet_user_id").WillReturnError(query)
					m.ExpectRollback()
				} else {
					expectTeamLock(m, cmd.RequestID, state, phase, receipt)
					rb = m.ExpectRollback()
					if op == "settled" {
						rb.WillReturnError(cleanup)
					}
				}
				var result *service.UsageBillingApplyResult
				result, err = billing.Apply(t.Context(), cmd)
				if op == "recorded" {
					require.ErrorIs(t, err, query)
					require.NotErrorIs(t, err, cleanup)
					require.Nil(t, result)
				} else {
					require.NoError(t, err)
					require.NotNil(t, result)
					require.False(t, result.Applied)
				}
			}
			if op != "recorded" {
				require.NoError(t, err)
			}
			if op == "normal" {
				require.Empty(t, log.String())
			} else {
				require.Equal(t, 1, bytes.Count(log.Bytes(), []byte("team_hold_noop_rollback_failed")))
				require.NotContains(t, log.String(), "private-")
			}
			m.ExpectClose()
			require.NoError(t, db.Close())
			require.NoError(t, m.ExpectationsWereMet())
		})
	}
}

func TestTeamNoopDoesNotHideErrors(t *testing.T) {
	for _, op := range []string{"query", "request", "receipt", "fingerprint", "second", "affected", "update", "event", "commit", "canceled"} {
		t.Run(op, func(t *testing.T) {
			db, m, err := sqlmock.New()
			require.NoError(t, err)
			cmd, receipt := teamNoopFixture(t)
			keys := &apiKeyRepository{sql: db}
			primary := errors.New("operation failed")
			cleanup := errors.New("rollback failed")
			switch op {
			case "query":
				m.ExpectBegin()
				m.ExpectQuery("SELECT id FROM sources_teams").WillReturnError(primary)
				m.ExpectRollback().WillReturnError(cleanup)
				err = keys.ReleaseTeam(t.Context(), *cmd.TeamHold)
			case "request", "receipt", "fingerprint", "second":
				request := cmd.RequestID
				if op == "second" {
					expectTeamLock(m, request, "settled", "settled", receipt)
					m.ExpectRollback()
				}
				if op == "request" {
					request = "other"
				}
				if op == "receipt" || op == "second" {
					receipt = []byte("{}")
				}
				if op == "fingerprint" {
					cmd.RequestFingerprint = "other"
					receipt, err = teamReceipt(cmd)
					require.NoError(t, err)
				}
				expectTeamLock(m, request, "settled", "settled", receipt)
				m.ExpectRollback().WillReturnError(cleanup)
				primary = service.ErrUsageBillingRequestConflict
				result, e := (&usageBillingRepository{db: db}).Apply(t.Context(), cmd)
				require.Nil(t, result)
				err = e
			case "canceled":
				ctx, cancel := context.WithCancel(t.Context())
				cancel()
				err = keys.ObserveTeam(ctx, *cmd.TeamHold, "sent", "", "")
				primary = context.Canceled
			default:
				m.ExpectBegin()
				update := m.ExpectExec("UPDATE sources_team_holds")
				switch op {
				case "affected":
					update.WillReturnResult(sqlmock.NewErrorResult(primary))
				case "update":
					update.WillReturnError(primary)
				default:
					update.WillReturnResult(sqlmock.NewResult(0, 1))
					event := m.ExpectExec("INSERT INTO sources_team_hold_events")
					if op == "event" {
						event.WillReturnError(primary)
					} else {
						event.WillReturnResult(sqlmock.NewResult(1, 1))
						m.ExpectCommit().WillReturnError(primary)
					}
				}
				if op != "commit" {
					m.ExpectRollback().WillReturnError(cleanup)
				}
				err = keys.ObserveTeam(t.Context(), *cmd.TeamHold, "sent", "", "")
			}
			require.ErrorIs(t, err, primary)
			if op != "commit" && op != "canceled" {
				require.ErrorIs(t, err, cleanup)
			}
			m.ExpectClose()
			require.NoError(t, db.Close())
			require.NoError(t, m.ExpectationsWereMet())
		})
	}
}
