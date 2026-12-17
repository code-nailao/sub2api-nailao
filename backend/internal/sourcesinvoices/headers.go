package sourcesinvoices

import (
	"context"
	"database/sql"
	"net/http"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
)

type header struct {
	ID      int64  `json:"id"`
	Kind    string `json:"kind"`
	Name    string `json:"name"`
	Tax     string `json:"tax"`
	Email   string `json:"email"`
	Address string `json:"address"`
	Phone   string `json:"phone"`
	Bank    string `json:"bank"`
	Account string `json:"account"`
	Default bool   `json:"is_default"`
}

var (
	taxNumber = regexp.MustCompile(`^([0-9]{15}|[A-Z0-9]{18}|[A-Z0-9]{20})$`)
	nameText  = regexp.MustCompile(`[\p{L}\p{N}]`)
)

func (v *header) normalize() bool {
	for _, s := range []*string{&v.Name, &v.Tax, &v.Email, &v.Address, &v.Phone, &v.Bank, &v.Account} {
		*s = strings.TrimSpace(*s)
	}
	if !cleanText(v.Name, 80) || utf8.RuneCountInString(v.Name) < 2 || !nameText.MatchString(v.Name) {
		return false
	}
	if v.Email != "" && !validEmail(v.Email) {
		return false
	}
	if v.Kind == "person" {
		v.Tax, v.Address, v.Phone, v.Bank, v.Account = "", "", "", "", ""
		return true
	}
	v.Tax = strings.ToUpper(v.Tax)
	return v.Kind == "company" && taxNumber.MatchString(v.Tax) && cleanText(v.Address, 120) && cleanText(v.Phone, 32) && cleanText(v.Bank, 80) && cleanText(v.Account, 40)
}

const headerSelect = `SELECT id,kind,name,tax,email,address,phone,bank,account,is_default
    FROM sources_invoice_headers WHERE user_id=$1`

func (v *header) scan(row interface{ Scan(...any) error }) error {
	return row.Scan(&v.ID, &v.Kind, &v.Name, &v.Tax, &v.Email, &v.Address, &v.Phone, &v.Bank, &v.Account, &v.Default)
}

func (h *Handler) headers(c *gin.Context, uid int64) (any, error) {
	return readHeaders(c.Request.Context(), h.db, uid)
}

func readHeaders(ctx context.Context, db interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}, uid int64) ([]header, error) {
	rows, err := db.QueryContext(ctx, headerSelect+` ORDER BY is_default DESC,id`, uid)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	items := []header{}
	for rows.Next() {
		var v header
		if err := v.scan(rows); err != nil {
			return nil, err
		}
		items = append(items, v)
	}
	return items, rows.Err()
}

// Serialize even the first two inserts, when there is no header row to lock yet.
func lockHeaders(ctx context.Context, tx *sql.Tx, uid int64) error {
	_, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('sources_invoice_headers:' || $1::text,0))`, uid)
	return err
}

func (h *Handler) saveHeader(c *gin.Context, uid int64) (any, error) {
	var v header
	if !decode(c, &v) || !v.normalize() {
		return nil, errInput
	}
	v.ID = 0
	if c.Request.Method == http.MethodPut {
		id, err := pathID(c)
		if err != nil {
			return nil, err
		}
		v.ID = id
	}
	ctx := c.Request.Context()
	err := h.write(ctx, func(tx *sql.Tx) error {
		if err := lockHeaders(ctx, tx, uid); err != nil {
			return err
		}
		var preferred int64
		if err := tx.QueryRowContext(ctx, `SELECT COALESCE(max(id),0) FROM sources_invoice_headers
            WHERE user_id=$1 AND is_default`, uid).Scan(&preferred); err != nil {
			return err
		}
		v.Default = v.Default || preferred == 0 || preferred == v.ID
		if v.Default && preferred != 0 && preferred != v.ID {
			if _, err := tx.ExecContext(ctx, `UPDATE sources_invoice_headers SET is_default=false
                WHERE user_id=$1 AND id=$2`, uid, preferred); err != nil {
				return err
			}
		}
		args := []any{uid, v.Kind, v.Name, v.Tax, v.Email, v.Address, v.Phone, v.Bank, v.Account, v.Default}
		if v.ID == 0 {
			return tx.QueryRowContext(ctx, `INSERT INTO sources_invoice_headers
                (user_id,kind,name,tax,email,address,phone,bank,account,is_default)
                VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) RETURNING id`, args...).Scan(&v.ID)
		}
		return tx.QueryRowContext(ctx, `UPDATE sources_invoice_headers SET
            kind=$2,name=$3,tax=$4,email=$5,address=$6,phone=$7,bank=$8,account=$9,is_default=$10
            WHERE user_id=$1 AND id=$11 RETURNING id`, append(args, v.ID)...).Scan(&v.ID)
	})
	return v, err
}

func (h *Handler) deleteHeader(c *gin.Context, uid int64) (any, error) {
	id, err := pathID(c)
	if err != nil {
		return nil, err
	}
	ctx := c.Request.Context()
	return nil, h.write(ctx, func(tx *sql.Tx) error {
		if err := lockHeaders(ctx, tx, uid); err != nil {
			return err
		}
		var preferred bool
		err := tx.QueryRowContext(ctx, `DELETE FROM sources_invoice_headers WHERE user_id=$1 AND id=$2
            RETURNING is_default`, uid, id).Scan(&preferred)
		if err != nil || !preferred {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE sources_invoice_headers SET is_default=true
            WHERE id=(SELECT min(id) FROM sources_invoice_headers WHERE user_id=$1)`, uid)
		return err
	})
}
