package service

import (
	"context"
	"errors"
	"testing"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/stretchr/testify/require"
)

type generateBatchRepo struct {
	RedeemCodeRepository
	calls int
	err   error
}

func (r *generateBatchRepo) CreateBatch(_ context.Context, codes []RedeemCode) error {
	r.calls++
	for i := range codes {
		codes[i].ID = int64(i + 1)
	}
	return r.err
}

func TestAdminGenerateRedeemCodesBatch(t *testing.T) {
	repo := &generateBatchRepo{}
	svc := &adminServiceImpl{redeemCodeRepo: repo}
	expires := time.Now().UTC().Add(time.Hour)
	input := &GenerateRedeemCodesInput{Type: RedeemTypeBalance, Value: 5, ExpiresAt: &expires}
	for _, count := range []int{-1, 0, 1001} {
		input.Count = count
		_, err := svc.GenerateRedeemCodes(t.Context(), input)
		require.True(t, infraerrors.IsBadRequest(err))
	}
	require.Zero(t, repo.calls)
	input.Count = 1000
	codes, err := svc.GenerateRedeemCodes(t.Context(), input)
	require.NoError(t, err)
	require.Equal(t, 1, repo.calls)
	require.Len(t, codes, input.Count)
	seen := make(map[string]bool, input.Count)
	for i, code := range codes {
		require.Equal(t, int64(i+1), code.ID)
		require.Equal(t, input.Type, code.Type)
		require.Equal(t, input.Value, code.Value)
		require.Equal(t, input.ExpiresAt, code.ExpiresAt)
		require.Equal(t, StatusUnused, code.Status)
		require.Len(t, code.Code, 32)
		require.False(t, seen[code.Code])
		seen[code.Code] = true
	}

	repo.err = errors.New("batch failed")
	codes, err = svc.GenerateRedeemCodes(t.Context(), input)
	require.ErrorIs(t, err, repo.err)
	require.Nil(t, codes)
}
