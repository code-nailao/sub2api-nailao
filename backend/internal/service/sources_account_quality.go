package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"
	"sort"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
)

const (
	accountProbeHistorySize = 30
	probeBankLimit          = 40
	probeBankMaxBytes       = 1 << 20
	probeLibraryMaxBytes    = 5 << 20
)

var (
	errProbeConflict    = infraerrors.Conflict("PROBE_CONFLICT", "This configuration changed. Refresh before saving.")
	errProbeInProgress  = infraerrors.Conflict("PROBE_BUSY", "This account already has a probe in progress.")
	errProbeUnresolved  = infraerrors.Conflict("PROBE_UNRESOLVED", "Review the previous uncertain result before starting another probe.")
	errProbeBankMissing = infraerrors.NotFound("PROBE_BANK_NOT_FOUND", "Question bank not found.")
	errProbeAccount     = infraerrors.BadRequest("PROBE_ACCOUNT_UNAVAILABLE", "An available OpenAI account is required.")
	errProbeModel       = infraerrors.BadRequest("PROBE_MODEL_INVALID", "Select a supported text model.")
	errProbeInvalid     = infraerrors.BadRequest("PROBE_INVALID", "Check the model, bank, schedule and cost confirmation.")
	errProbeCapacity    = infraerrors.TooManyRequests("PROBE_CAPACITY", "Probe capacity is busy. Try later.")
	errProbeBankInvalid = infraerrors.BadRequest("PROBE_BANK_INVALID", "Check the bank fields and ensure question codes are unique.")
	errProbeLibraryFull = infraerrors.BadRequest("PROBE_BANK_LIMIT", "Question bank storage limit reached.")
	probeRequestKey     = regexp.MustCompile(`^[a-f0-9]{32}$`)
)

type AccountQualityService struct {
	db          *sql.DB
	accounts    AccountRepository
	observe     func(context.Context, *Account, string, string) AccountProbeObservation
	invalidate  func()
	operations  func() *AccountOperationsService
	slots       chan struct{}
	metricCache qualityMetricCache
	ticking     atomic.Bool
}

func newAccountQualityService(db *sql.DB, test *AccountTestService, invalidate func()) *AccountQualityService {
	return &AccountQualityService{
		db: db, accounts: test.accountRepo, observe: test.ObserveOpenAIAccount,
		invalidate: invalidate, operations: test.AccountOperations, slots: make(chan struct{}, 4),
	}
}

func (s *AccountTestService) AccountQuality() *AccountQualityService {
	if s == nil {
		return nil
	}
	return s.quality
}

type ProbeQuestion struct {
	Code   string `json:"code"`
	Title  string `json:"title"`
	Prompt string `json:"prompt"`
	Answer string `json:"answer"`
}

type ProbeBank struct {
	ID        int64           `json:"id"`
	Name      string          `json:"name"`
	Category  string          `json:"category"`
	Version   string          `json:"version"`
	Revision  int64           `json:"revision"`
	Questions []ProbeQuestion `json:"questions"`
	UpdatedAt time.Time       `json:"updated_at"`
}

type ProbePlan struct {
	BankID             int64      `json:"bank_id"`
	BankIDs            []int64    `json:"bank_ids"`
	IsolatedAt         *time.Time `json:"isolated_at"`
	Model              string     `json:"model"`
	Enabled            bool       `json:"enabled"`
	IntervalMinutes    int        `json:"interval_minutes"`
	Revision           int64      `json:"revision"`
	NextRunAt          *time.Time `json:"next_run_at"`
	PausedReason       string     `json:"paused_reason"`
	GuardEnabled       bool       `json:"guard_enabled"`
	Isolated           bool       `json:"isolated"`
	WrongStreak        int        `json:"wrong_streak"`
	CorrectStreak      int        `json:"correct_streak"`
	streakBankRevision int64
	streakModel        string
}

type ProbeRun struct {
	Usage        *ProbeUsage   `json:"usage,omitempty"`
	ID           int64         `json:"id"`
	AccountID    int64         `json:"account_id"`
	BankID       int64         `json:"bank_id"`
	Model        string        `json:"model"`
	ActualModel  string        `json:"actual_model"`
	Format       string        `json:"format"`
	Status       string        `json:"status"`
	Source       string        `json:"source"`
	DrawNo       int64         `json:"draw_no"`
	StartedAt    time.Time     `json:"started_at"`
	FirstTokenMS *int64        `json:"first_token_ms"`
	DurationMS   *int64        `json:"duration_ms"`
	ErrorCode    string        `json:"error_code"`
	BankName     string        `json:"bank_name"`
	BankVersion  string        `json:"bank_version"`
	BankRevision int64         `json:"bank_revision"`
	Category     string        `json:"category"`
	Question     ProbeQuestion `json:"question"`
	Output       string        `json:"output"`
	ReviewedAt   *time.Time    `json:"reviewed_at"`
	GuardAction  string        `json:"guard_action"`
	BankIDs      []int64       `json:"bank_ids"`
}

type ProbeDetails struct {
	Defaults *ProbeDefaults `json:"defaults,omitempty"`
	Plan     *ProbePlan     `json:"plan"`
	History  []ProbeRun     `json:"history"`
	Models   []string       `json:"models"`
}

func (s *AccountQualityService) account(ctx context.Context, id int64) (*Account, error) {
	if id <= 0 {
		return nil, errProbeAccount
	}
	a, err := s.accounts.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if a == nil || a.ID != id || !a.IsOpenAI() {
		return nil, errProbeAccount
	}
	return a, nil
}

// The list of suggestions is local. Opening a dialog must never contact a provider.
func accountProbeModels(a *Account) []string {
	options := map[string]struct{}{}
	add := func(id string) {
		if probeTextModel(id) && probeModelAvailable(a, id) {
			options[id] = struct{}{}
		}
	}
	for _, id := range openai.DefaultModelIDs() {
		add(id)
	}
	for id := range a.GetModelMapping() {
		add(id)
	}
	values := make([]string, 0, len(options))
	for id := range options {
		values = append(values, id)
	}
	sort.Strings(values)
	return values
}

func validateProbeBank(b *ProbeBank) error {
	valid := func(p *string, maxLen int) bool {
		*p = strings.TrimSpace(*p)
		return *p != "" && utf8.RuneCountInString(*p) <= maxLen && probePlainText(*p)
	}
	b.Category = strings.TrimSpace(b.Category)
	if !valid(&b.Name, 64) || !valid(&b.Version, 64) || (b.Category != "" && !valid(&b.Category, 64)) ||
		len(b.Questions) == 0 || len(b.Questions) > 100 || b.Revision < 0 {
		return errProbeBankInvalid
	}
	seen := make(map[string]bool, len(b.Questions))
	for i := range b.Questions {
		q := &b.Questions[i]
		q.Answer = trimProbeAnswer(q.Answer)
		if !valid(&q.Code, 32) || !valid(&q.Title, 120) || !valid(&q.Prompt, 4000) || !valid(&q.Answer, 512) {
			return errProbeBankInvalid
		}
		key := strings.ToLower(q.Code)
		if seen[key] {
			return errProbeBankInvalid
		}
		seen[key] = true
	}
	return nil
}

const probeBankColumns = "id,name,category,version,revision,questions,updated_at"

func scanProbeBank(row interface{ Scan(...any) error }) (*ProbeBank, error) {
	var b ProbeBank
	var raw []byte
	if err := row.Scan(&b.ID, &b.Name, &b.Category, &b.Version, &b.Revision, &raw, &b.UpdatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, errProbeBankMissing
		}
		return nil, err
	}
	if err := json.Unmarshal(raw, &b.Questions); err != nil {
		return nil, err
	}
	return &b, nil
}

func (s *AccountQualityService) Banks(ctx context.Context) ([]ProbeBank, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+probeBankColumns+" FROM sources_probe_banks ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]ProbeBank, 0)
	for rows.Next() {
		b, err := scanProbeBank(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *b)
	}
	return out, rows.Err()
}

// Edits are bounded and infrequent. Serialize the library quota check; use
// optimistic revisions to avoid an accidental overwrite in a second tab.
func (s *AccountQualityService) SaveBank(ctx context.Context, id int64, b ProbeBank) (*ProbeBank, error) {
	if id < 0 || (id == 0) != (b.Revision == 0) {
		return nil, errProbeConflict
	}
	if err := validateProbeBank(&b); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(b.Questions)
	if err != nil || len(raw) > probeBankMaxBytes {
		return nil, errProbeLibraryFull
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('sources:probe:library',0))`); err != nil {
		return nil, err
	}
	var count, total int
	err = tx.QueryRowContext(ctx, `SELECT count(*),COALESCE(sum(octet_length(questions::text)),0)
        FROM sources_probe_banks WHERE id<>$1`, id).Scan(&count, &total)
	if err != nil {
		return nil, err
	}
	if count >= probeBankLimit || total+len(raw) > probeLibraryMaxBytes {
		return nil, errProbeLibraryFull
	}
	args := []any{b.Name, b.Category, b.Version, string(raw)}
	query := `INSERT INTO sources_probe_banks(name,category,version,questions)
        VALUES($1,$2,$3,$4::jsonb) RETURNING ` + probeBankColumns
	if id != 0 {
		query = `UPDATE sources_probe_banks SET name=$1,category=$2,version=$3,questions=$4::jsonb,
               revision=revision+1,updated_at=clock_timestamp() WHERE id=$5 AND revision=$6 RETURNING ` + probeBankColumns
		args = append(args, id, b.Revision)
	}
	saved, err := scanProbeBank(tx.QueryRowContext(ctx, query, args...))
	if errors.Is(err, errProbeBankMissing) {
		return nil, errProbeConflict
	}
	if err != nil {
		return nil, err
	}
	if id != 0 {
		// Do not combine scores across versions. A rewritten question cannot
		// clear an existing hold without a fresh sequence of correct answers.
		_, err = tx.ExecContext(ctx, `UPDATE sources_account_probe_plans
            SET wrong_streak=0,correct_streak=0,streak_bank_revision=0,streak_model=''
            WHERE bank_id=$1 OR $1=ANY(bank_ids)`, id)
		if err != nil {
			return nil, err
		}
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return saved, nil
}

func (s *AccountQualityService) DeleteBank(ctx context.Context, id, revision int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var found int64
	err = tx.QueryRowContext(ctx, `SELECT revision FROM sources_probe_banks WHERE id=$1 FOR UPDATE`, id).Scan(&found)
	if errors.Is(err, sql.ErrNoRows) {
		return errProbeBankMissing
	}
	if err != nil {
		return err
	}
	if revision != found {
		return errProbeConflict
	}
	var inUse bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM sources_account_probe_plans p JOIN accounts a ON a.id=p.account_id
        WHERE (p.bank_id=$1 OR $1=ANY(p.bank_ids)) AND (p.enabled OR p.isolated) AND a.deleted_at IS NULL)`, id).Scan(&inUse)
	if err != nil {
		return err
	}
	if !inUse {
		err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM sources_account_probe_defaults WHERE $1=ANY(bank_ids))`, id).Scan(&inUse)
		if err != nil {
			return err
		}
	}
	if inUse {
		return infraerrors.Conflict("PROBE_BANK_IN_USE", "Remove this bank from active plans and defaults before deleting it.")
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM sources_account_probe_plans WHERE bank_id=$1 OR $1=ANY(bank_ids)", id); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM sources_probe_banks WHERE id=$1", id); err != nil {
		return err
	}
	return tx.Commit()
}
