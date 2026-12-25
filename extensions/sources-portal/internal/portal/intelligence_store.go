package portal

import (
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"sync"
	"time"
)

const (
	intelligenceModel       = "gpt-6.3-astra"
	intelligenceLegacyModel = "gpt-6-astra"
)

// These are request options, not a guarantee that a group accepts a model.
var intelligenceModels = []string{intelligenceModel, intelligenceLegacyModel}
var errIntelligenceModel = errors.New("unsupported_model")

func intelligenceModelAllowed(model string) bool {
	return slices.Contains(intelligenceModels, model)
}

func intelligenceDrawing(benchmark string) bool {
	return benchmark == "pelican" || benchmark == "creative"
}
func intelligenceCategory(benchmark string) string {
	if intelligenceDrawing(benchmark) {
		return "drawing"
	}
	return benchmark
}
func intelligenceNextDrawing(plan IntelligencePlan) string {
	if plan.CreativeEveryFive && plan.DrawingSequence%5 == 4 {
		return "creative"
	}
	return "pelican"
}

var intelligenceID = regexp.MustCompile(`^[a-f0-9]{32}$`)
var ErrIntelligenceInvalid = errors.New("invalid_intelligence_settings")
var ErrIntelligencePending = errors.New("intelligence_operation_pending")

type IntelligencePlan struct {
	LimitsNeedReview     bool       `json:"limits_need_review,omitempty"`
	LimitsResumeRequired bool       `json:"limits_resume_required,omitempty"`
	Visibility           string     `json:"visibility"`
	CreativeEveryFive    bool       `json:"creative_every_five"`
	DrawingSequence      uint64     `json:"drawing_sequence"`
	ID                   string     `json:"id"`
	Revision             int64      `json:"revision"`
	GroupID              int64      `json:"group_id"`
	Name                 string     `json:"name"`
	Model                string     `json:"model"`
	Effort               string     `json:"reasoning_effort"`
	Enabled              bool       `json:"enabled"`
	CandySeconds         int        `json:"candy_interval_seconds"`
	PelicanSeconds       int        `json:"pelican_interval_seconds"`
	NextCandy            time.Time  `json:"next_candy_at"`
	NextPelican          time.Time  `json:"next_pelican_at"`
	KeyID                int64      `json:"key_id"`
	OwnerID              int64      `json:"owner_id"`
	DailyLimit           float64    `json:"daily_limit"`
	Quota                float64    `json:"quota"`
	ExpiresAt            *time.Time `json:"expires_at,omitempty"`
	KeyStatus            string     `json:"key_status"`
	UpdatedAt            time.Time  `json:"updated_at"`
	CreatedAt            time.Time  `json:"created_at"`
}

func intelligenceKeyExpired(expiresAt *time.Time, now time.Time) bool {
	return expiresAt != nil && !expiresAt.After(now)
}

type IntelligenceRun struct {
	ID           string     `json:"id"`
	PlanID       string     `json:"plan_id"`
	Name         string     `json:"name"`
	Benchmark    string     `json:"benchmark"`
	Model        string     `json:"model"`
	Effort       string     `json:"reasoning_effort"`
	Status       string     `json:"status"`
	Phase        string     `json:"phase"`
	Verdict      string     `json:"verdict"`
	StartedAt    time.Time  `json:"started_at"`
	FinishedAt   *time.Time `json:"finished_at,omitempty"`
	DurationMS   *int64     `json:"duration_ms,omitempty"`
	InputTokens  *int64     `json:"input_tokens,omitempty"`
	OutputTokens *int64     `json:"output_tokens,omitempty"`
	HasResult    bool       `json:"has_result"`
	HasHTML      bool       `json:"has_html"`
	ErrorCode    string     `json:"error_code,omitempty"`
	Trigger      string     `json:"trigger"`
}

type intelligencePlanRecord struct {
	PendingLimits *intelligenceLimitIntent `json:"pending_limits,omitempty"`
	Plan          IntelligencePlan         `json:"plan"`
	Secret        string                   `json:"encrypted_key"`
	Attempted     bool                     `json:"key_create_attempted"`
	Operation     string                   `json:"key_operation"`
}

type intelligenceRunRecord struct {
	Run         IntelligenceRun `json:"run"`
	RemoteID    string          `json:"remote_id,omitempty"`
	NextPoll    time.Time       `json:"next_poll_at"`
	Deadline    time.Time       `json:"deadline"`
	RequestHash string          `json:"request_hash"`
}

type intelligenceRequest struct {
	RunID string    `json:"run_id"`
	At    time.Time `json:"at"`
}

const intelligenceModelVersion = 2

type intelligenceState struct {
	ModelSelection   bool                              `json:"model_selection,omitempty"`
	Version          int                               `json:"version"`
	Revision         int64                             `json:"revision"`
	AdminOnly        bool                              `json:"admin_only"`
	ViewerAccess     string                            `json:"viewer_access,omitempty"`
	ViewerPolicy     *intelligenceViewerPolicy         `json:"viewer_policy,omitempty"`
	SubmitAfter      time.Time                         `json:"submit_after"`
	SettingsRevision int64                             `json:"settings_revision"`
	OrderRevision    int64                             `json:"order_revision,omitempty"`
	PlanOrder        []string                          `json:"plan_order,omitempty"`
	Plans            map[string]intelligencePlanRecord `json:"plans"`
	Runs             map[string]intelligenceRunRecord  `json:"runs"`
	Requests         map[string]intelligenceRequest    `json:"requests"`
}

// Older readers ignore this policy and see the private legacy access fields.
type intelligenceViewerPolicy struct {
	Version int    `json:"version"`
	Access  string `json:"access"`
}

type IntelligenceResult struct {
	Answer string `json:"answer,omitempty"`
	HTML   string `json:"html,omitempty"`
}

// The existing Portal lifetime lock owns this store as well. No second writer,
// database or daemon is introduced.
type IntelligenceStore struct {
	mu           sync.Mutex
	dir          string
	path         string
	aead         cipher.AEAD
	state        intelligenceState
	verifiedHTML map[string]bool
	failed       error
	writer       func(string, any) error
}

func OpenIntelligenceStore(owner *Store) (*IntelligenceStore, error) {
	return OpenIntelligenceState(owner, false)
}

func OpenIntelligenceState(owner *Store, initialize bool) (*IntelligenceStore, error) {
	if owner == nil || owner.lock == nil {
		return nil, errors.New("portal_store_owner_required")
	}
	s := newIntelligenceStore(owner)
	if err := s.load(initialize); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Join(s.dir, "results"), 0700); err != nil {
		return nil, err
	}
	if intelligenceViewerMigrationNeeded(s.state) {
		if err := s.change(migrateIntelligenceViewer); err != nil {
			return nil, err
		}
	}
	return s, nil
}

// CheckIntelligenceStore reads and validates the state OpenIntelligenceStore
// would load, without creating directories or writing the viewer migration.
// The migration cannot reject a state that passed validation; it is applied to
// a discarded copy so the check exercises the same code. The returned store
// refuses every write.
func CheckIntelligenceStore(owner *Store) (*IntelligenceStore, error) {
	return CheckIntelligenceState(owner, false)
}

func CheckIntelligenceState(owner *Store, initialize bool) (*IntelligenceStore, error) {
	if owner == nil {
		return nil, errors.New("portal_store_owner_required")
	}
	s := newIntelligenceStore(owner)
	for _, dir := range []string{s.dir, filepath.Join(s.dir, "results")} {
		if err := checkCreatable(dir, true); err != nil {
			return nil, err
		}
	}
	if err := s.load(initialize); err != nil {
		return nil, err
	}
	if intelligenceViewerMigrationNeeded(s.state) {
		next := cloneIntelligenceState(s.state)
		if err := migrateIntelligenceViewer(&next); err != nil {
			return nil, err
		}
	}
	s.failed = errReadOnlyCheck
	s.writer = func(string, any) error { return errReadOnlyCheck }
	return s, nil
}

func newIntelligenceStore(owner *Store) *IntelligenceStore {
	dir := filepath.Join(filepath.Dir(owner.path), "intelligence")
	return &IntelligenceStore{dir: dir, path: filepath.Join(dir, "state.json"), aead: owner.aead, writer: writeJSONAtomic, verifiedHTML: make(map[string]bool)}
}

// load is the read, decode and validate step shared by OpenIntelligenceStore
// and CheckIntelligenceStore. Upgrades require the existing state file.
func (s *IntelligenceStore) load(initialize bool) error {
	dir, err := os.Lstat(s.dir)
	if os.IsNotExist(err) && initialize {
		s.state = intelligenceState{Version: 1, AdminOnly: true, Plans: map[string]intelligencePlanRecord{}, Runs: map[string]intelligenceRunRecord{}, Requests: map[string]intelligenceRequest{}}
		return nil
	}
	if err != nil || !dir.IsDir() {
		return errors.New("missing_intelligence_directory")
	}
	info, err := os.Lstat(s.path)
	if err != nil || !info.Mode().IsRegular() {
		return errors.New("missing_intelligence_state")
	}
	raw, err := os.ReadFile(s.path)
	if err != nil {
		return err
	}
	// v1 already wrote the version and all three maps without omitempty.
	// Decoding into a preinitialized state would turn a missing map into an
	// empty ledger and could lose the paid-request deduplication records.
	var decoded intelligenceState
	if json.Unmarshal(raw, &decoded) != nil || !decoded.supportedVersion() || decoded.Plans == nil || decoded.Runs == nil || decoded.Requests == nil {
		return errors.New("invalid_intelligence_store")
	}
	for id, p := range decoded.Plans {
		if !intelligenceID.MatchString(id) || p.Plan.ID != id {
			return errors.New("invalid_intelligence_plan")
		}
		if p.Secret != "" {
			if _, err := s.decrypt(p); err != nil {
				return errors.New("intelligence_key_mismatch")
			}
		}
	}
	for id, r := range decoded.Runs {
		if !intelligenceID.MatchString(id) || r.Run.ID != id {
			return errors.New("invalid_intelligence_run")
		}
	}
	if decoded.ViewerPolicy != nil && decoded.ViewerPolicy.Version != 1 {
		return errors.New("invalid_intelligence_viewer_policy")
	}
	s.state = decoded
	return nil
}

func (st *intelligenceState) supportedVersion() bool {
	return (st.Version == 1 && !st.ModelSelection) || (st.Version == intelligenceModelVersion && st.ModelSelection)
}

// The previous executable only accepts v1. Leave it usable through the
// deployer's fallback window. Only a post-guard signal may cross this boundary.
func (s *IntelligenceStore) ModelGuard() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state.Version != intelligenceModelVersion || s.failed != nil
}

func (s *IntelligenceService) EnableModelSelection() error {
	s.configMu.Lock()
	defer s.configMu.Unlock()
	if !s.Store.ModelGuard() {
		return nil
	}
	return s.Store.change(func(st *intelligenceState) error {
		if st.Version != 1 || st.ModelSelection {
			return ErrConflict
		}
		st.Version, st.ModelSelection = intelligenceModelVersion, true
		return nil
	})
}

func intelligenceViewerMigrationNeeded(st intelligenceState) bool {
	return st.ViewerPolicy == nil || !st.AdminOnly || st.ViewerAccess != "admin"
}

func migrateIntelligenceViewer(st *intelligenceState) error {
	if st.ViewerPolicy == nil {
		access := "admin"
		if st.ViewerAccess == "authenticated" {
			access = "authenticated"
		}
		st.ViewerPolicy = &intelligenceViewerPolicy{Version: 1, Access: access}
		for id, row := range st.Plans {
			// Preserve shared042 plans; after a legacy writer drops unknown policy
			// fields, its private access keeps every plan private on the next upgrade.
			row.Plan.Visibility = access
			st.Plans[id] = row
		}
	}
	st.AdminOnly, st.ViewerAccess = true, "admin"
	return nil
}

func cloneIntelligenceState(v intelligenceState) intelligenceState {
	raw, _ := json.Marshal(v)
	var out intelligenceState
	_ = json.Unmarshal(raw, &out)
	return out
}

func (s *IntelligenceStore) snapshot() intelligenceState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return cloneIntelligenceState(s.state)
}

func (s *IntelligenceStore) healthy() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.failed == nil
}

func (s *IntelligenceStore) change(fn func(*intelligenceState) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failed != nil {
		return ErrPersistenceUncertain
	}
	next := cloneIntelligenceState(s.state)
	if err := fn(&next); err != nil {
		return err
	}
	next.Revision++
	err := s.writer(s.path, next)
	if err == nil || writeCommitted(err) {
		s.state = next
		for id := range s.verifiedHTML {
			if _, ok := next.Runs[id]; !ok {
				delete(s.verifiedHTML, id)
			}
		}
	}
	if err != nil {
		s.failed = err
	}
	return err
}

func intelligenceAAD(p IntelligencePlan) []byte {
	return []byte(fmt.Sprintf("intelligence-key\n%s\n%d", p.ID, p.GroupID))
}

func (s *IntelligenceStore) encrypt(p IntelligencePlan, key string) (string, error) {
	nonce := make([]byte, s.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(s.aead.Seal(nonce, nonce, []byte(key), intelligenceAAD(p))), nil
}

func (s *IntelligenceStore) decrypt(p intelligencePlanRecord) (string, error) {
	raw, err := base64.StdEncoding.DecodeString(p.Secret)
	if err != nil || len(raw) < s.aead.NonceSize() {
		return "", ErrCredential
	}
	n := s.aead.NonceSize()
	plain, err := s.aead.Open(nil, raw[:n], raw[n:], intelligenceAAD(p.Plan))
	return string(plain), err
}

func (s *IntelligenceStore) saveResult(id string, result IntelligenceResult) error {
	if !intelligenceID.MatchString(id) || len(result.HTML) > 2<<20 || len(result.Answer) > 512<<10 {
		return ErrIntelligenceInvalid
	}
	if !s.resultSafe(result) {
		return ErrUnsafeIntelligenceResult
	}
	return s.writer(filepath.Join(s.dir, "results", id+".json"), result)
}

func (s *IntelligenceStore) result(id string) (IntelligenceResult, error) {
	var result IntelligenceResult
	if !intelligenceID.MatchString(id) {
		return result, ErrNotFound
	}
	state := s.snapshot()
	r, ok := state.Runs[id]
	if !ok || !r.Run.HasResult {
		return result, ErrNotFound
	}
	result, err := s.readStoredResult(id)
	if err != nil {
		return result, err
	}
	if !s.resultSafe(result) {
		return IntelligenceResult{}, ErrUnsafeIntelligenceResult
	}
	return result, nil
}

func (s *IntelligenceStore) readStoredResult(id string) (IntelligenceResult, error) {
	var result IntelligenceResult
	if !intelligenceID.MatchString(id) {
		return result, ErrNotFound
	}
	raw, err := os.ReadFile(filepath.Join(s.dir, "results", id+".json"))
	if err != nil || len(raw) > 16<<20 || json.Unmarshal(raw, &result) != nil {
		return IntelligenceResult{}, ErrResponse
	}
	return result, nil
}

func intelligenceActive(status string) bool {
	return status == "queued" || status == "submitting" || status == "running"
}

func intelligenceInFlight(r intelligenceRunRecord, now time.Time) bool {
	return intelligenceActive(r.Run.Status) || r.Run.Status == "unknown" && r.Deadline.After(now)
}

func (s *IntelligenceStore) prune(now time.Time) error {
	var removed []string
	err := s.change(func(st *intelligenceState) error {
		buckets := map[string][]intelligenceRunRecord{}
		for _, r := range st.Runs {
			if !intelligenceInFlight(r, now) {
				key := r.Run.PlanID + ":" + intelligenceCategory(r.Run.Benchmark)
				buckets[key] = append(buckets[key], r)
			}
		}
		for _, rows := range buckets {
			sort.Slice(rows, func(i, j int) bool { return rows[i].Run.StartedAt.After(rows[j].Run.StartedAt) })
			keep := 60
			if intelligenceDrawing(rows[0].Run.Benchmark) {
				keep = 20
			}
			for i, r := range rows {
				if i >= keep || r.Run.StartedAt.Before(now.Add(-7*24*time.Hour)) {
					delete(st.Runs, r.Run.ID)
					removed = append(removed, r.Run.ID)
				}
			}
		}
		for key, r := range st.Requests {
			if r.At.Before(now.Add(-7 * 24 * time.Hour)) {
				delete(st.Requests, key)
			}
		}
		return nil
	})
	if err == nil {
		for _, id := range removed {
			_ = os.Remove(filepath.Join(s.dir, "results", id+".json"))
		}
	}
	return err
}
