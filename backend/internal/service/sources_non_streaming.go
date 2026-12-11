package service

import (
	"context"
	"errors"
	"fmt"
)

// SupportsNonStreamingExtraKey describes an account's admission policy for
// non-streaming text generation. Only an explicit false disables admission.
const SupportsNonStreamingExtraKey = "supports_non_streaming"

var ErrNonStreamingAccountUnsupported = errors.New("account does not support non-streaming requests")

type textGenerationStreamContextKey struct{}

type freshNonStreamingDiagnosisContextKey struct{}

// WithFreshNonStreamingDiagnosis confirms a configuration error against the
// current account rows, rather than a diagnosis cached before an admin edit.
func WithFreshNonStreamingDiagnosis(ctx context.Context) context.Context {
	return context.WithValue(ctx, freshNonStreamingDiagnosisContextKey{}, true)
}

func freshNonStreamingDiagnosis(ctx context.Context) bool {
	fresh, _ := ctx.Value(freshNonStreamingDiagnosisContextKey{}).(bool)
	return fresh
}

// WithTextGenerationStream records the client's response mode before any
// protocol conversion. Call only for text generation, never for media, token
// counting, metadata, or WebSocket handshakes.
func WithTextGenerationStream(ctx context.Context, stream bool) context.Context {
	return context.WithValue(ctx, textGenerationStreamContextKey{}, stream)
}

// withoutTextGenerationStream prevents a parent text request's response mode
// from restricting a separate search/fetch supplier operation.
func withoutTextGenerationStream(ctx context.Context) context.Context {
	return context.WithValue(ctx, textGenerationStreamContextKey{}, struct{}{})
}

func IsNonStreamingTextGeneration(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	stream, present := ctx.Value(textGenerationStreamContextKey{}).(bool)
	return present && !stream
}

func (a *Account) SupportsNonStreaming() bool {
	if a == nil {
		return false
	}
	supported, present := a.Extra[SupportsNonStreamingExtraKey].(bool)
	return !present || supported
}

// AccountSupportsTextGenerationStream leaves all unmarked calls unchanged.
// The scheduler's existing priority and load rules run over the eligible pool.
func AccountSupportsTextGenerationStream(ctx context.Context, account *Account) bool {
	return !IsNonStreamingTextGeneration(ctx) || account.SupportsNonStreaming()
}

// recheckTextGenerationStreamAccount closes the queue-wait window using the
// authoritative account row. It checks only this capability and preserves the
// account snapshot already admitted by the other scheduling gates.
func recheckTextGenerationStreamAccount(ctx context.Context, selected *Account, repo AccountRepository) (*Account, error) {
	if !IsNonStreamingTextGeneration(ctx) {
		return selected, nil
	}
	if selected == nil {
		return nil, ErrNoAvailableAccounts
	}
	latest := selected
	if repo != nil {
		var err error
		latest, err = repo.GetByID(ctx, selected.ID)
		if err != nil {
			return selected, fmt.Errorf("non-streaming capability lookup: %w", err)
		}
	}
	if latest == nil || latest.ID != selected.ID || latest.Platform != selected.Platform || latest.Type != selected.Type {
		return selected, ErrNoAvailableAccounts
	}
	if !latest.SupportsNonStreaming() {
		return selected, ErrNonStreamingAccountUnsupported
	}
	return selected, nil
}

func (s *GatewayService) RecheckTextGenerationStreamAccount(ctx context.Context, selected *Account) (*Account, error) {
	return recheckTextGenerationStreamAccount(ctx, selected, s.accountRepo)
}

func (s *OpenAIGatewayService) RecheckTextGenerationStreamAccount(ctx context.Context, selected *Account) (*Account, error) {
	return recheckTextGenerationStreamAccount(ctx, selected, s.accountRepo)
}
