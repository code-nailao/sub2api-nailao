package service

import (
	"context"
	"errors"
	"math"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/stretchr/testify/require"
)

type referenceSettingRepo struct {
	SettingRepository
	values   map[string]string
	err      error
	conflict bool
	writes   int
}

func (r *referenceSettingRepo) GetMultiple(context.Context, []string) (map[string]string, error) {
	return r.values, r.err
}
func (r *referenceSettingRepo) CompareAndSwapModelPlazaReferencePrices(_ context.Context, old *string, value string) (bool, error) {
	if r.err != nil {
		return false, r.err
	}
	current, present := r.values[SettingKeyModelPlazaReferencePrices]
	if r.conflict || present != (old != nil) || old != nil && current != *old {
		return false, nil
	}
	if r.values == nil {
		r.values = map[string]string{}
	}
	r.values[SettingKeyModelPlazaReferencePrices] = value
	r.writes++
	return true, nil
}

func referenceTestEntry() ModelPlazaReferenceEntry {
	v := 2e-6
	return ModelPlazaReferenceEntry{Platform: " Kimi ", Model: " Model-Example ", Currency: " cny ", ModelPlazaReferenceAmounts: ModelPlazaReferenceAmounts{InputPrice: &v}}
}

func TestModelPlazaReferenceNormalize(t *testing.T) {
	e := referenceTestEntry()
	zero := 0.0
	e.CacheReadPrice = &zero
	in := &ModelPlazaReferencePrices{Entries: []ModelPlazaReferenceEntry{e}}
	out, err := NormalizeModelPlazaReferencePrices(in)
	require.NoError(t, err)
	require.Equal(t, "kimi", out.Entries[0].Platform)
	require.Equal(t, "model-example", out.Entries[0].Model)
	require.Equal(t, "CNY", out.Entries[0].Currency)
	require.NotNil(t, out.Entries[0].CacheReadPrice)
	require.Zero(t, *out.Entries[0].CacheReadPrice)
	require.Nil(t, out.Entries[0].OutputPrice)
	require.Equal(t, " Kimi ", in.Entries[0].Platform)
}

func TestModelPlazaReferenceValidation(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(*ModelPlazaReferenceEntry)
	}{
		{"negative", func(e *ModelPlazaReferenceEntry) { v := -1.0; e.InputPrice = &v }},
		{"nan", func(e *ModelPlazaReferenceEntry) { v := math.NaN(); e.InputPrice = &v }},
		{"infinite", func(e *ModelPlazaReferenceEntry) { v := math.Inf(1); e.InputPrice = &v }},
		{"currency", func(e *ModelPlazaReferenceEntry) { e.Currency = "EUR" }},
		{"wildcard", func(e *ModelPlazaReferenceEntry) { e.Model = "model-*" }},
		{"url_credentials", func(e *ModelPlazaReferenceEntry) { e.SourceURL = "https://user:secret@example.com/pricing" }},
		{"url_query", func(e *ModelPlazaReferenceEntry) { e.SourceURL = "https://example.com/pricing?token=secret" }},
		{"date", func(e *ModelPlazaReferenceEntry) { e.VerifiedAt = "not-a-date" }},
		{"empty_price", func(e *ModelPlazaReferenceEntry) { e.InputPrice = nil }},
		{"gap", func(e *ModelPlazaReferenceEntry) {
			max := 10
			e.Intervals = []ModelPlazaReferenceInterval{{MinTokens: 0, MaxTokens: &max}, {MinTokens: 11}}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := referenceTestEntry()
			tc.edit(&e)
			_, err := NormalizeModelPlazaReferencePrices(&ModelPlazaReferencePrices{Entries: []ModelPlazaReferenceEntry{e}})
			require.Error(t, err)
		})
	}
	e := referenceTestEntry()
	_, err := NormalizeModelPlazaReferencePrices(&ModelPlazaReferencePrices{Entries: []ModelPlazaReferenceEntry{e, e}})
	require.Error(t, err)
	_, err = NormalizeModelPlazaReferencePrices(&ModelPlazaReferencePrices{})
	require.Error(t, err)
}

func TestModelPlazaReferenceSaveRevisionAndClear(t *testing.T) {
	r := &referenceSettingRepo{values: map[string]string{"unrelated": "keep"}}
	s := NewSettingService(r, &config.Config{})
	empty, err := s.GetModelPlazaReferencePrices(context.Background())
	require.NoError(t, err)
	require.Empty(t, empty.Entries)
	require.NotEmpty(t, empty.Revision)
	request := &ModelPlazaReferencePrices{Entries: []ModelPlazaReferenceEntry{referenceTestEntry()}, Revision: empty.Revision}
	saved, err := s.SetModelPlazaReferencePrices(context.Background(), request)
	require.NoError(t, err)
	require.NotEqual(t, empty.Revision, saved.Revision)
	require.Equal(t, "keep", r.values["unrelated"])
	_, err = s.SetModelPlazaReferencePrices(context.Background(), request)
	require.Equal(t, "MODEL_PLAZA_REFERENCE_CONFLICT", infraerrors.Reason(err))
	require.Equal(t, 1, r.writes)
	cleared, err := s.SetModelPlazaReferencePrices(context.Background(), &ModelPlazaReferencePrices{Entries: []ModelPlazaReferenceEntry{}, Revision: saved.Revision})
	require.NoError(t, err)
	require.Empty(t, cleared.Entries)
	require.NotEqual(t, empty.Revision, cleared.Revision, "missing and explicitly empty are distinct")
}

func TestModelPlazaReferenceReadAndCASFailures(t *testing.T) {
	r := &referenceSettingRepo{values: map[string]string{SettingKeyModelPlazaReferencePrices: "bad-json"}}
	s := NewSettingService(r, &config.Config{})
	_, err := s.GetModelPlazaReferencePrices(context.Background())
	require.Error(t, err)
	r.values = nil
	r.err = errors.New("unavailable")
	_, err = s.GetModelPlazaReferencePrices(context.Background())
	require.Error(t, err)
	r.err = nil
	r.conflict = true
	empty, err := s.GetModelPlazaReferencePrices(context.Background())
	require.NoError(t, err)
	_, err = s.SetModelPlazaReferencePrices(context.Background(), &ModelPlazaReferencePrices{Entries: []ModelPlazaReferenceEntry{referenceTestEntry()}, Revision: empty.Revision})
	require.Equal(t, "MODEL_PLAZA_REFERENCE_CONFLICT", infraerrors.Reason(err))
	require.Zero(t, r.writes)
}
