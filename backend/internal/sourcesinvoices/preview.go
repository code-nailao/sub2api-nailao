package sourcesinvoices

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// A quote is informational. No reservation or balance operation happens here.
type invoiceTerms struct {
	ShowTaxRate    bool   `json:"show_tax_rate,omitempty"`
	FeeBPS         int    `json:"fee_bps"`
	FeeCents       int64  `json:"fee_cents"`
	RuleID         string `json:"rule_id,omitempty"`
	Seller         string `json:"seller,omitempty"`
	Item           string `json:"item"`
	Category       string `json:"category"`
	TaxBPS         *int   `json:"tax_bps"`
	NetCents       int64  `json:"net_cents"`
	TaxCents       int64  `json:"tax_cents"`
	ProcessingDays int    `json:"processing_days"`
}

type quoteHeader struct {
	header
	PreviewRevision string `json:"preview_revision"`
}
type quoteLine struct {
	ID             int64  `json:"id"`
	Number         string `json:"order_no"`
	PaidCents      int64  `json:"paid_cents"`
	IssuedCents    int64  `json:"issued_cents"`
	PendingCents   int64  `json:"pending_cents"`
	RemainingCents int64  `json:"remaining_cents"`
	AllocatedCents int64  `json:"allocated_cents"`
	reservation    int64
}
type invoiceQuote struct {
	RequestID          string         `json:"request_id"`
	AvailableCents     int64          `json:"available_cents"`
	AmountCents        int64          `json:"amount_cents"`
	MaxAmountCents     int64          `json:"max_amount_cents"`
	MinimumAmountCents int64          `json:"minimum_amount_cents"`
	BelowMinimum       bool           `json:"below_minimum"`
	ProcessingDays     int            `json:"processing_days"`
	Options            []invoiceTerms `json:"options"`
	Headers            []quoteHeader  `json:"headers"`
	Lines              []quoteLine    `json:"lines"`
}

var (
	errPreviewChanged = errors.New("invoice preview changed")
	errBelowMinimum   = errors.New("本次开票合计金额低于开票下限，请增加金额或合并其他订单")
)

// Round the net once per merged invoice. Divide before multiplying to keep the
// entire supported range exact, including totals near the JSON safe integer limit.
func priceTerms(gross int64, rule invoiceRule, days int) invoiceTerms {
	net := gross
	if rule.TaxBPS != nil && *rule.TaxBPS > 0 {
		den := int64(10000 + *rule.TaxBPS)
		net = (gross/den)*10000 + (gross%den*10000+den/2)/den
	}
	// The separate service fee is based on the gross amount. It never
	// reduces the invoice or borrows the VAT rate.
	bps := int64(rule.FeeBPS)
	fee := (gross/10000)*bps + (gross%10000*bps+5000)/10000
	return invoiceTerms{FeeBPS: rule.FeeBPS, FeeCents: fee, Seller: rule.Seller, Item: rule.Item, Category: rule.Category,
		TaxBPS: rule.TaxBPS, NetCents: net, TaxCents: gross - net, ProcessingDays: days}
}

// A site-controlled rule identifier may include private operator notes. Only an
// opaque, version-specific reference is sent to the applicant.
func publicRuleID(revision, id string) string {
	sum := sha256.Sum256([]byte(revision + "\x00" + id))
	return hex.EncodeToString(sum[:])
}

// Bind the confirmation to the version of the rules, the sorted order evidence
// and the selected buyer. Never derive an amount or an entitlement from the hash.
func previewRevision(version string, items []quoteLine, buyer header) (string, error) {
	raw, err := json.Marshal(struct {
		Version string
		Items   []quoteLine
		Buyer   header
	}{version, items, buyer})
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

func (h *Handler) preview(c *gin.Context, uid int64) (any, error) {
	var input struct {
		OrderIDs    []int64       `json:"order_ids"`
		AmountCents invoiceAmount `json:"amount_cents,omitempty"`
	}
	if !decode(c, &input) {
		return nil, errInput
	}
	b, err := splitOrders(input.OrderIDs)
	if err != nil {
		return nil, err
	}
	ctx := c.Request.Context()
	tx, err := h.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	items, err := b.readLines(ctx, tx, uid, 0)
	if err != nil {
		return nil, err
	}
	if err := items.allocate(input.AmountCents); err != nil {
		return nil, err
	}
	policy, err := readInvoicePolicy(ctx, tx, false)
	if err != nil {
		return nil, err
	}
	headers, err := readHeaders(ctx, tx, uid)
	if err != nil {
		return nil, err
	}
	// Frozen funds have already been removed from users.balance by the billing service.
	var available int64
	if err := tx.QueryRowContext(ctx, `SELECT floor(balance*100)::bigint FROM users WHERE id=$1 AND deleted_at IS NULL`, uid).Scan(&available); err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	result := invoiceQuote{
		AvailableCents: available, RequestID: uuid.NewString(), Lines: items.items,
		AmountCents: items.total, MaxAmountCents: items.maximum, ProcessingDays: policy.ProcessingDays,
		MinimumAmountCents: policy.MinimumAmountCents, BelowMinimum: items.total < policy.MinimumAmountCents,
		Options: make([]invoiceTerms, 0, len(policy.Rules)), Headers: make([]quoteHeader, 0, len(headers)),
	}
	for _, rule := range policy.Rules {
		if rule.Enabled {
			terms := priceTerms(items.total, rule, policy.ProcessingDays)
			terms.ShowTaxRate = rule.ShowTaxRate
			terms.Seller = "" // Routing is internal. Only the opaque rule reference leaves the service.
			terms.RuleID = publicRuleID(policy.Revision, rule.ID)
			result.Options = append(result.Options, terms)
		}
	}
	for _, buyer := range headers {
		revision, err := previewRevision(policy.Revision+":"+result.RequestID, result.Lines, buyer)
		if err != nil {
			return nil, err
		}
		result.Headers = append(result.Headers, quoteHeader{buyer, revision})
	}
	return result, nil
}

func verifyApplication(ctx context.Context, tx *sql.Tx, uid int64, items lines, buyer header, a application) (*invoiceTerms, error) {
	policy, err := readInvoicePolicy(ctx, tx, true)
	if err != nil {
		return nil, err
	}
	if items.total < policy.MinimumAmountCents {
		// A raised minimum must not turn a retry of an accepted request into
		// a fresh validation failure, even after rejection released its orders.
		if id, err := uuid.Parse(a.RequestID); err == nil {
			var submitted bool
			if err := tx.QueryRowContext(ctx, `SELECT EXISTS (
				SELECT FROM sources_invoices WHERE user_id=$1 AND request_id=$2
			)`, uid, id).Scan(&submitted); err != nil {
				return nil, err
			}
			if submitted {
				return nil, errAlreadySubmitted
			}
		}
		return nil, errBelowMinimum
	}
	// Existing clients may still submit the original form on unconfigured sites.
	if a.PreviewRevision == "" && a.RuleID == "" && len(policy.Rules) == 0 {
		return nil, nil
	}
	if id, err := uuid.Parse(a.RequestID); err != nil || id == uuid.Nil || id.String() != a.RequestID {
		return nil, errPreviewChanged
	}
	expected, err := previewRevision(policy.Revision+":"+a.RequestID, items.items, buyer)
	if err != nil {
		return nil, err
	}
	if expected != a.PreviewRevision {
		return nil, errPreviewChanged
	}
	if len(policy.Rules) == 0 && a.RuleID == "" {
		return nil, nil
	}
	for _, rule := range policy.Rules {
		if !rule.Enabled || publicRuleID(policy.Revision, rule.ID) != a.RuleID {
			continue
		}
		if rule.Category == "special" && buyer.Kind != "company" {
			return nil, errInput
		}
		priced := priceTerms(items.total, rule, policy.ProcessingDays)
		if priced.FeeCents > 0 && !a.ConfirmedFee {
			return nil, errConfirmFee
		}
		return &priced, nil
	}
	return nil, errInput
}
