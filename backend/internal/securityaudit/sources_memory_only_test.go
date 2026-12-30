package securityaudit

import (
	"context"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestMemoryOnlyPromptAudit(t *testing.T) {
	for _, tt := range []struct {
		name                                      string
		mode                                      Mode
		block, unavailable, excluded, legacyBlock bool
		want                                      DecisionKind
	}{
		{name: "off", mode: ModeOff, want: DecisionAllow},
		{name: "blocking outside scope", mode: ModeBlocking, excluded: true, want: DecisionAllow},
		{name: "async outside scope", mode: ModeAsync, excluded: true, want: DecisionAllow},
		{name: "blocking pass", mode: ModeBlocking, want: DecisionAllow},
		{name: "blocking denial", mode: ModeBlocking, block: true, want: DecisionBlock},
		{name: "blocking error", mode: ModeBlocking, unavailable: true, want: DecisionUnavailable},
		{name: "async pass", mode: ModeAsync, want: DecisionAllow},
		{name: "async finding is advisory", mode: ModeAsync, block: true, want: DecisionAllow},
		{name: "async failure is advisory", mode: ModeAsync, unavailable: true, want: DecisionAllow},
		{name: "legacy block wins", mode: ModeAsync, legacyBlock: true, want: DecisionBlock},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cfg := asyncConfig()
			cfg.Enabled = tt.mode != ModeOff
			cfg.BlockingEnabled = tt.mode == ModeBlocking
			cfg.AllGroups = !tt.excluded
			cfg.StorePassEvents = true
			cfg.Endpoints[0].InputLimit = DefaultInputLimit
			config := &fakeConfigStore{cfg: cfg, active: true}
			repo, payload := &fakeJobRepository{}, &fakePayloadStore{}
			var scanned []string
			scanner := PromptScannerFunc(func(_ context.Context, _ ActiveEndpoint, chunk string, _ []string) (*NormalizedResult, error) {
				scanned = append(scanned, chunk)
				switch {
				case tt.unavailable:
					return nil, &GuardError{Code: ErrorCodeUnavailable}
				case tt.block:
					return &NormalizedResult{Decision: EventCritical, Action: ActionBlock, RiskLevel: RiskCritical, ScannerEvidence: map[string]string{"pii": chunk}}, nil
				default:
					return &NormalizedResult{Decision: EventPass, Action: ActionAllow, RiskLevel: RiskLow}, nil
				}
			})
			prompt := &PromptService{
				config: config, evaluator: NewGuardEvaluator(scanner, repo, nil),
				enqueuer: NewEnqueuer(config, repo, payload), background: context.Background(), enqueueSlots: make(chan struct{}, 1),
			}
			legacy := &fakeLegacyEngine{decision: &LegacyDecision{Blocked: tt.legacyBlock}}
			ctx := service.WithMemoryOnlyModeration(context.Background())
			got := NewCoordinator(legacy, prompt).Check(ctx, asyncRequest())
			prompt.enqueueWG.Wait()
			require.Equal(t, tt.want, got.Kind)
			require.Equal(t, tt.want == DecisionAllow, got.AllowNextStage)
			if got.Prompt != nil {
				require.Nil(t, got.Prompt.Result)
			}
			if !tt.excluded && tt.mode != ModeOff {
				require.Equal(t, []string{"payload canary text"}, scanned)
			} else {
				require.Empty(t, scanned)
			}
			require.Nil(t, repo.createJob)
			require.Empty(t, payload.values)
			require.Zero(t, repo.recordBlockingCalls)
		})
	}
}

func TestMemoryOnlyPromptAuditDoesNotChangeOrdinaryRequests(t *testing.T) {
	cfg := asyncConfig()
	cfg.Endpoints[0].InputLimit = DefaultInputLimit
	cfg.BlockingLatestTurnOnly = true
	config := &fakeConfigStore{cfg: cfg, active: true}
	repo, payload := &fakeJobRepository{}, &fakePayloadStore{}
	var scanned []string
	scanner := PromptScannerFunc(func(_ context.Context, _ ActiveEndpoint, chunk string, _ []string) (*NormalizedResult, error) {
		scanned = append(scanned, chunk)
		return &NormalizedResult{Decision: EventPass, Action: ActionAllow, RiskLevel: RiskLow}, nil
	})
	prompt := &PromptService{
		config: config, evaluator: NewGuardEvaluator(scanner, repo, nil),
		enqueuer: NewEnqueuer(config, repo, payload), background: context.Background(), enqueueSlots: make(chan struct{}, 1),
	}
	coordinator := NewCoordinator(nil, prompt)
	req := asyncRequest()
	req.Body = []byte(`{"messages":[{"role":"system","content":"fixture-system"},{"role":"user","content":"fixture-user"}]}`)
	ctx := context.Background()
	memoryOnly := service.WithMemoryOnlyModeration(ctx)
	coordinator.Check(memoryOnly, req)
	require.Equal(t, []string{"fixture-user", "fixture-system"}, scanned)
	coordinator.Check(ctx, req)
	prompt.enqueueWG.Wait()
	require.NotNil(t, repo.createJob)
	require.NotEmpty(t, payload.values)

	scanned = nil
	config.cfg.BlockingEnabled = true
	coordinator.Check(memoryOnly, req)
	require.Equal(t, []string{"fixture-user"}, scanned)
	require.Zero(t, repo.recordBlockingCalls)
	coordinator.Check(ctx, req)
	require.Equal(t, 1, repo.recordBlockingCalls)
}

func TestMemoryOnlyAsyncPromptAuditCapacity(t *testing.T) {
	config := &fakeConfigStore{cfg: asyncConfig(), active: true}
	repo, payload := &fakeJobRepository{}, &fakePayloadStore{}
	scanner := &scriptedScanner{}
	prompt := &PromptService{
		config: config, evaluator: NewGuardEvaluator(scanner, repo, nil),
		enqueuer: NewEnqueuer(config, repo, payload), enqueueSlots: make(chan struct{}, 1),
	}
	ctx := service.WithMemoryOnlyModeration(context.Background())
	coordinator := NewCoordinator(nil, prompt)
	prompt.enqueueSlots <- struct{}{}
	require.True(t, coordinator.Check(ctx, asyncRequest()).AllowNextStage)
	require.Empty(t, scanner.calls)
	<-prompt.enqueueSlots

	prompt.evaluator = nil
	require.True(t, coordinator.Check(ctx, asyncRequest()).AllowNextStage)
	require.Empty(t, prompt.enqueueSlots)
	require.Nil(t, repo.createJob)
	require.Empty(t, payload.values)
}
