package sourcesinvoices

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"

	"github.com/gin-gonic/gin"
)

const (
	invoicePolicyKey      = "sources_invoice_policy"
	initialPolicyRevision = "initial"
	maxInvoicePolicyBytes = 64 << 10
	selectInvoicePolicy   = "SELECT value FROM settings WHERE key = $1"

	defaultMinimumAmountCents = 10_000
	maxMinimumAmountCents     = 99_999_999_999
)

var (
	errPolicyConflict = errors.New("invoice policy changed")
	errStoredPolicy   = errors.New("invalid stored invoice policy")
	invoiceRuleID     = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
)

type invoicePolicy struct {
	Revision           string        `json:"revision"`
	ProcessingDays     int           `json:"processing_days"`
	MinimumAmountCents int64         `json:"minimum_amount_cents"`
	Rules              []invoiceRule `json:"rules"`
}

type invoiceRule struct {
	ID          string `json:"id"`
	Seller      string `json:"seller"`
	Item        string `json:"item"`
	Category    string `json:"category"`
	TaxBPS      *int   `json:"tax_bps"`
	FeeBPS      int    `json:"fee_bps"`
	Enabled     bool   `json:"enabled"`
	ShowTaxRate bool   `json:"show_tax_rate,omitzero"`
}

func (r *invoiceRule) normalize() bool {
	if !invoiceRuleID.MatchString(r.ID) || (r.Seller != "default" && r.Seller != "tech") || !cleanText(r.Item, 60) {
		return false
	}
	r.Item = strings.TrimSpace(r.Item)
	if r.FeeBPS < 0 || r.FeeBPS > 10_000 || r.Item == "" || (r.TaxBPS != nil && (*r.TaxBPS < 0 || *r.TaxBPS > 10_000)) {
		return false
	}
	return r.Category == "normal" || (r.Category == "special" && r.TaxBPS != nil && *r.TaxBPS > 0)
}

// Only an explicit null tax means exempt, and only an explicit empty array
// clears the configured rules.
func decodeInvoicePolicy(raw []byte) (invoicePolicy, error) {
	p, _, err := decodeInvoicePolicyUpdate(raw)
	return p, err
}

// An omitted minimum defaults on read, but a legacy PUT must inherit the
// current value under the policy lock. Explicit zero disables the minimum.
func decodeInvoicePolicyUpdate(raw []byte) (invoicePolicy, bool, error) {
	var doc struct {
		Revision           string         `json:"revision"`
		ProcessingDays     *int           `json:"processing_days"`
		MinimumAmountCents jsontext.Value `json:"minimum_amount_cents"`
		Rules              []struct {
			invoiceRule
			TaxBPS      jsontext.Value `json:"tax_bps"`
			FeeBPS      jsontext.Value `json:"fee_bps"`
			ShowTaxRate jsontext.Value `json:"show_tax_rate"`
			Enabled     *bool          `json:"enabled"`
		} `json:"rules"`
	}
	if len(raw) > maxInvoicePolicyBytes || json.Unmarshal(raw, &doc, json.RejectUnknownMembers(true)) != nil ||
		doc.Revision == "" || strings.TrimSpace(doc.Revision) != doc.Revision || !cleanText(doc.Revision, 64) ||
		doc.ProcessingDays == nil || *doc.ProcessingDays < 0 || *doc.ProcessingDays > 90 ||
		doc.Rules == nil || len(doc.Rules) > 32 {
		return invoicePolicy{}, false, errInput
	}
	minimum := int64(defaultMinimumAmountCents)
	hasMinimum := len(doc.MinimumAmountCents) != 0
	if hasMinimum && (doc.MinimumAmountCents.Kind() != '0' || json.Unmarshal(doc.MinimumAmountCents, &minimum) != nil ||
		minimum < 0 || minimum > maxMinimumAmountCents) {
		return invoicePolicy{}, false, errInput
	}

	rules := make([]invoiceRule, len(doc.Rules))
	ids := make(map[string]bool, len(rules))
	type rateKey struct {
		seller, item, category string
		tax, fee               int
	}
	combinations := make(map[rateKey]bool, len(rules))
	hasNormal := false
	for i, src := range doc.Rules {
		r := src.invoiceRule
		if src.Enabled == nil || len(src.TaxBPS) == 0 || json.Unmarshal(src.TaxBPS, &r.TaxBPS) != nil {
			return invoicePolicy{}, false, errInput
		}
		// Missing on legacy rules means free. An explicit null or a string must not
		// silently switch an existing charge to zero.
		if len(src.FeeBPS) != 0 && (src.FeeBPS.Kind() != '0' || json.Unmarshal(src.FeeBPS, &r.FeeBPS) != nil) {
			return invoicePolicy{}, false, errInput
		}
		if len(src.ShowTaxRate) != 0 {
			if src.ShowTaxRate.Kind() != 't' && src.ShowTaxRate.Kind() != 'f' {
				return invoicePolicy{}, false, errInput
			}
			r.ShowTaxRate = src.ShowTaxRate.Kind() == 't'
		}
		r.Enabled = *src.Enabled
		if !r.normalize() {
			return invoicePolicy{}, false, errInput
		}
		// Exempt and zero-rated invoices are distinct choices.
		key := rateKey{r.Seller, r.Item, r.Category, -1, r.FeeBPS}
		if r.TaxBPS != nil {
			key.tax = *r.TaxBPS
		}
		if ids[r.ID] || combinations[key] {
			return invoicePolicy{}, false, errInput
		}
		hasNormal = hasNormal || (r.Category == "normal" && r.Enabled)
		ids[r.ID], combinations[key] = true, true
		rules[i] = r
	}
	if len(rules) > 0 && !hasNormal {
		return invoicePolicy{}, false, errInput
	}
	return invoicePolicy{
		Revision: doc.Revision, ProcessingDays: *doc.ProcessingDays,
		MinimumAmountCents: minimum, Rules: rules,
	}, hasMinimum, nil
}

// Keep the exact stored bytes for compare-and-swap. A malformed row must not
// be mistaken for a site that has never configured invoice options.
func scanInvoicePolicy(row *sql.Row) (invoicePolicy, string, error) {
	var raw string
	err := row.Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return invoicePolicy{Revision: initialPolicyRevision, MinimumAmountCents: defaultMinimumAmountCents, Rules: []invoiceRule{}}, "", nil
	}
	if err != nil {
		return invoicePolicy{}, "", err
	}
	p, err := decodeInvoicePolicy([]byte(raw))
	if err != nil || p.Revision == initialPolicyRevision {
		return invoicePolicy{}, "", errStoredPolicy
	}
	return p, raw, nil
}

// A row lock alone cannot protect the initial, absent setting. Applications
// share this lock until commit. Take it in a separate statement so a waiter
// reads the writer's committed revision under READ COMMITTED.
func readInvoicePolicy(ctx context.Context, tx *sql.Tx, lock bool) (invoicePolicy, error) {
	query := selectInvoicePolicy
	if lock {
		if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock_shared(hashtextextended($1, 0))`, invoicePolicyKey); err != nil {
			return invoicePolicy{}, err
		}
		query += " FOR SHARE"
	}
	p, _, err := scanInvoicePolicy(tx.QueryRowContext(ctx, query, invoicePolicyKey))
	return p, err
}

func (h *Handler) getPolicy(c *gin.Context, _ int64) (any, error) {
	p, _, err := scanInvoicePolicy(h.db.QueryRowContext(c.Request.Context(), selectInvoicePolicy, invoicePolicyKey))
	return p, err
}

func (h *Handler) putPolicy(c *gin.Context, _ int64) (any, error) {
	raw, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, maxInvoicePolicyBytes))
	if err != nil {
		return nil, errInput
	}
	next, hasMinimum, err := decodeInvoicePolicyUpdate(raw)
	if err != nil {
		return nil, err
	}
	ctx := c.Request.Context()
	err = h.write(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, invoicePolicyKey); err != nil {
			return err
		}
		current, previous, err := scanInvoicePolicy(tx.QueryRowContext(ctx, selectInvoicePolicy, invoicePolicyKey))
		if err != nil {
			return err
		}
		if current.Revision != next.Revision {
			return errPolicyConflict
		}
		if !hasMinimum {
			next.MinimumAmountCents = current.MinimumAmountCents
		}
		// Even an identical save or an explicit reset advances the revision.
		next.Revision = rand.Text()
		return saveInvoicePolicy(ctx, tx, previous, next)
	})
	if err != nil {
		return nil, err
	}
	return next, nil
}

func saveInvoicePolicy(ctx context.Context, tx *sql.Tx, previous string, next invoicePolicy) error {
	data, err := json.Marshal(next)
	if err != nil {
		return err
	}
	var result sql.Result
	if previous == "" {
		result, err = tx.ExecContext(ctx, `INSERT INTO settings (key, value, updated_at)
			VALUES ($1, $2, NOW()) ON CONFLICT (key) DO NOTHING`, invoicePolicyKey, string(data))
	} else {
		result, err = tx.ExecContext(ctx, `UPDATE settings SET value = $2, updated_at = NOW()
			WHERE key = $1 AND value = $3`, invoicePolicyKey, string(data), previous)
	}
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return errPolicyConflict
	}
	return nil
}
