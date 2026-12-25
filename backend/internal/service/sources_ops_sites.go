package service

import (
	"context"
	"database/sql"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"golang.org/x/net/idna"
)

const (
	sourcesOpsSitePageLimit   = 50
	sourcesOpsSiteMaxPages    = 100_000
	sourcesOpsSiteSearchLimit = 160
)

var (
	ErrSourcesOpsSiteInvalid     = infraerrors.BadRequest("site_invalid", "Invalid site data")
	ErrSourcesOpsSiteOrigin      = infraerrors.BadRequest("site_origin_invalid", "Enter a valid site origin without a path or credentials")
	ErrSourcesOpsSiteNotFound    = infraerrors.NotFound("site_not_found", "Site item not found")
	ErrSourcesOpsSiteVersion     = infraerrors.New(http.StatusConflict, "site_revision_changed", "Site data changed. Reload and try again")
	ErrSourcesOpsSiteExists      = infraerrors.New(http.StatusConflict, "site_origin_exists", "This origin is already registered")
	ErrSourcesOpsSiteAssetOwned  = infraerrors.New(http.StatusConflict, "site_asset_owned", "This asset is assigned to another site")
	ErrSourcesOpsSiteArchived    = infraerrors.New(http.StatusConflict, "site_archived", "Restore this site before adding assets")
	ErrSourcesOpsSiteUnavailable = infraerrors.ServiceUnavailable("site_unavailable", "Site data is temporarily unavailable")

	sourcesOpsSiteDNSLabel  = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	sourcesOpsSiteWalletKey = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9:_-]{0,95}$`)
)

type SourcesOpsSiteFields struct {
	Name     string `json:"name"`
	Origin   string `json:"origin"`
	Category string `json:"category"`
	Notes    string `json:"notes"`
}

type SourcesOpsSite struct {
	ID int64 `json:"id,omitempty"`
	SourcesOpsSiteFields
	State     string     `json:"state"`
	Revision  int64      `json:"revision,omitempty"`
	UpdatedAt *time.Time `json:"updated_at,omitempty"`
}

type SourcesOpsSitePatch struct {
	SourcesOpsSiteFields
	State    string `json:"state"`
	Revision int64  `json:"revision"`
}

type SourcesOpsSiteAssetKey struct {
	Kind string `json:"kind"`
	Key  string `json:"key"`
}

type SourcesOpsSiteLinkChange struct {
	SourcesOpsSiteAssetKey
	Linked   *bool `json:"linked"`
	Revision int64 `json:"revision"`
}

type SourcesOpsSitePage[T any] struct {
	Items    []T `json:"items"`
	Total    int `json:"total"`
	Page     int `json:"page"`
	PageSize int `json:"page_size"`
}

type SourcesOpsSitePagination struct {
	Page int
	Size int
}

func (p SourcesOpsSitePagination) valid() bool {
	return p.Page >= 1 && p.Page <= sourcesOpsSiteMaxPages && p.Size >= 1 && p.Size <= sourcesOpsSitePageLimit
}

func (p SourcesOpsSitePagination) offset() int {
	return (p.Page - 1) * p.Size
}

func sourcesOpsSitePage[T any](items []T, p SourcesOpsSitePagination) SourcesOpsSitePage[T] {
	start := min(len(items), p.offset())
	end := min(len(items), start+p.Size)
	return SourcesOpsSitePage[T]{
		Items: append(make([]T, 0, end-start), items[start:end]...), Total: len(items), Page: p.Page, PageSize: p.Size,
	}
}

func sourcesOpsSitePersistedPage[T any](items []T, total int, p SourcesOpsSitePagination) SourcesOpsSitePage[T] {
	return SourcesOpsSitePage[T]{Items: items, Total: total, Page: p.Page, PageSize: p.Size}
}

func sourcesOpsSiteText(raw string, limit int, required, multiline bool) (string, bool) {
	if !utf8.ValidString(raw) {
		return "", false
	}
	for _, ch := range raw {
		allowedSpace := multiline && (ch == '\n' || ch == '\r' || ch == '\t')
		if unicode.IsControl(ch) && !allowedSpace {
			return "", false
		}
	}
	value := strings.TrimSpace(raw)
	return value, (!required || value != "") && utf8.RuneCountInString(value) <= limit
}

// Canonicalize a complete origin without performing DNS resolution. The wallet
// contract also accepts /v1, which is relevant when deriving an origin from it.
func normalizeSourcesOpsSiteOrigin(raw string, walletURL bool) (string, error) {
	if len(raw) > 2048 || strings.ContainsAny(raw, "?#\\") {
		return "", ErrSourcesOpsSiteOrigin
	}
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.User != nil || parsed.Opaque != "" || parsed.RawPath != "" ||
		strings.HasSuffix(parsed.Host, ":") {
		return "", ErrSourcesOpsSiteOrigin
	}
	switch parsed.Path {
	case "", "/":
	case "/v1", "/v1/":
		if !walletURL {
			return "", ErrSourcesOpsSiteOrigin
		}
	default:
		return "", ErrSourcesOpsSiteOrigin
	}

	host := strings.ToLower(parsed.Hostname())
	var authority string
	if ip, ipErr := netip.ParseAddr(host); ipErr == nil {
		if !publicWalletIP(ip) {
			return "", ErrSourcesOpsSiteOrigin
		}
		host, authority = ip.String(), ip.String()
		if ip.Is6() {
			authority = "[" + host + "]"
		}
	} else {
		host, err = idna.Lookup.ToASCII(host)
		labels := strings.Split(host, ".")
		tld := labels[len(labels)-1]
		// Browsers parse a numeric trailing label as a possible IPv4 address.
		if err != nil || len(host) > 253 || len(labels) < 2 || tld == "" || tld[0] < 'a' || tld[0] > 'z' ||
			tld == "localhost" || tld == "local" || tld == "internal" || tld == "home" ||
			host == "home.arpa" || strings.HasSuffix(host, ".home.arpa") {
			return "", ErrSourcesOpsSiteOrigin
		}
		for _, label := range labels {
			if !sourcesOpsSiteDNSLabel.MatchString(label) {
				return "", ErrSourcesOpsSiteOrigin
			}
		}
		authority = host
	}
	scheme := strings.ToLower(parsed.Scheme)
	if port := parsed.Port(); port != "" {
		n, err := strconv.ParseUint(port, 10, 16)
		if err != nil || n == 0 {
			return "", ErrSourcesOpsSiteOrigin
		}
		defaultPort := scheme == "https" && n == 443 || scheme == "http" && n == 80
		if !defaultPort {
			authority = net.JoinHostPort(host, strconv.FormatUint(n, 10))
		}
	}
	normalized, err := NormalizeAccountWalletURL(scheme + "://" + authority)
	if err != nil {
		return "", ErrSourcesOpsSiteOrigin
	}
	return normalized, nil
}

func normalizeSourcesOpsSiteFields(in SourcesOpsSiteFields) (SourcesOpsSiteFields, error) {
	origin, err := normalizeSourcesOpsSiteOrigin(in.Origin, false)
	if err != nil {
		return SourcesOpsSiteFields{}, err
	}
	name, nameOK := sourcesOpsSiteText(in.Name, 100, true, false)
	category, categoryOK := sourcesOpsSiteText(in.Category, 64, false, false)
	notes, notesOK := sourcesOpsSiteText(in.Notes, 2000, false, true)
	if !nameOK || !categoryOK || !notesOK {
		return SourcesOpsSiteFields{}, ErrSourcesOpsSiteInvalid
	}
	return SourcesOpsSiteFields{Name: name, Origin: origin, Category: category, Notes: notes}, nil
}

func (k SourcesOpsSiteAssetKey) valid() bool {
	if k.Kind == "wallet" {
		return sourcesOpsSiteWalletKey.MatchString(k.Key)
	}
	id, err := strconv.ParseInt(k.Key, 10, 64)
	return k.Kind == "account" && err == nil && id > 0 && strconv.FormatInt(id, 10) == k.Key
}

func (s *AccountOperationsService) sourcesOpsSitesDB() (*sql.DB, error) {
	if s == nil || s.db == nil {
		return nil, ErrSourcesOpsSiteUnavailable
	}
	return s.db, nil
}

const sourcesOpsSiteColumns = "id, origin, name, category, notes, state, revision, updated_at"

func scanSourcesOpsSite(row interface{ Scan(...any) error }) (SourcesOpsSite, error) {
	var site SourcesOpsSite
	err := row.Scan(&site.ID, &site.Origin, &site.Name, &site.Category, &site.Notes, &site.State, &site.Revision, &site.UpdatedAt)
	return site, err
}

func (s *AccountOperationsService) sourcesOpsSitesTransaction(ctx context.Context, run func(*sql.Tx) error) error {
	db, err := s.sourcesOpsSitesDB()
	if err != nil {
		return err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := run(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func sourcesOpsSiteActivity(ctx context.Context, tx *sql.Tx, siteID int64, action string) error {
	_, err := tx.ExecContext(ctx, "INSERT INTO sources_ops_site_activity (site_id, action) VALUES ($1, $2)", siteID, action)
	return err
}

func insertSourcesOpsSite(ctx context.Context, tx *sql.Tx, in SourcesOpsSiteFields) (SourcesOpsSite, error) {
	return scanSourcesOpsSite(tx.QueryRowContext(ctx, `
		INSERT INTO sources_ops_sites (origin, name, category, notes)
		VALUES ($1, $2, $3, $4) ON CONFLICT (origin) DO NOTHING
		RETURNING `+sourcesOpsSiteColumns, in.Origin, in.Name, in.Category, in.Notes))
}

func (s *AccountOperationsService) CreateSourcesOpsSite(ctx context.Context, input SourcesOpsSiteFields) (SourcesOpsSite, error) {
	in, err := normalizeSourcesOpsSiteFields(input)
	if err != nil {
		return SourcesOpsSite{}, err
	}
	var site SourcesOpsSite
	err = s.sourcesOpsSitesTransaction(ctx, func(tx *sql.Tx) error {
		var err error
		site, err = insertSourcesOpsSite(ctx, tx, in)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrSourcesOpsSiteExists
		}
		if err != nil {
			return err
		}
		return sourcesOpsSiteActivity(ctx, tx, site.ID, "site_created")
	})
	return site, err
}

func lockSourcesOpsSite(ctx context.Context, tx *sql.Tx, id int64) (SourcesOpsSite, error) {
	site, err := scanSourcesOpsSite(tx.QueryRowContext(ctx,
		"SELECT "+sourcesOpsSiteColumns+" FROM sources_ops_sites WHERE id = $1 FOR UPDATE", id))
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrSourcesOpsSiteNotFound
	}
	return site, err
}

func (s *AccountOperationsService) UpdateSourcesOpsSite(ctx context.Context, id int64, input SourcesOpsSitePatch) (SourcesOpsSite, error) {
	if id <= 0 || input.Revision <= 0 || (input.State != "active" && input.State != "archived") {
		return SourcesOpsSite{}, ErrSourcesOpsSiteInvalid
	}
	in, err := normalizeSourcesOpsSiteFields(input.SourcesOpsSiteFields)
	if err != nil {
		return SourcesOpsSite{}, err
	}
	var site SourcesOpsSite
	err = s.sourcesOpsSitesTransaction(ctx, func(tx *sql.Tx) error {
		current, err := lockSourcesOpsSite(ctx, tx, id)
		if err != nil {
			return err
		}
		if current.Revision != input.Revision {
			return ErrSourcesOpsSiteVersion
		}
		site = current
		if current.SourcesOpsSiteFields == in && current.State == input.State {
			return nil
		}
		site, err = scanSourcesOpsSite(tx.QueryRowContext(ctx, `
			UPDATE sources_ops_sites SET origin=$2, name=$3, category=$4, notes=$5, state=$6,
				revision=revision+1, updated_at=now() WHERE id=$1 RETURNING `+sourcesOpsSiteColumns,
			id, in.Origin, in.Name, in.Category, in.Notes, input.State))
		if sourcesOpsSiteUniqueViolation(err) {
			return ErrSourcesOpsSiteExists
		}
		if err != nil {
			return err
		}
		action := "site_updated"
		if current.State != site.State {
			action = "site_restored"
			if site.State == "archived" {
				action = "site_archived"
			}
		}
		return sourcesOpsSiteActivity(ctx, tx, id, action)
	})
	return site, err
}

func sourcesOpsSiteUniqueViolation(err error) bool {
	var state interface{ SQLState() string }
	return errors.As(err, &state) && state.SQLState() == "23505"
}

func (s *AccountOperationsService) ChangeSourcesOpsSiteLink(ctx context.Context, wallets *WalletOverviewService, id int64, in SourcesOpsSiteLinkChange) (SourcesOpsSite, error) {
	if id <= 0 || in.Revision <= 0 || in.Linked == nil || !in.valid() {
		return SourcesOpsSite{}, ErrSourcesOpsSiteInvalid
	}
	if *in.Linked {
		valid, err := s.sourcesOpsSiteAssetsExist(ctx, wallets, []SourcesOpsSiteAssetKey{in.SourcesOpsSiteAssetKey})
		if err != nil {
			return SourcesOpsSite{}, err
		}
		if !valid[in.SourcesOpsSiteAssetKey] {
			return SourcesOpsSite{}, ErrSourcesOpsSiteNotFound
		}
	}
	var site SourcesOpsSite
	err := s.sourcesOpsSitesTransaction(ctx, func(tx *sql.Tx) error {
		current, err := lockSourcesOpsSite(ctx, tx, id)
		if err != nil {
			return err
		}
		site = current
		if site.Revision != in.Revision {
			return ErrSourcesOpsSiteVersion
		}
		action := "asset_unlinked"
		var changed bool
		if *in.Linked {
			if site.State != "active" {
				return ErrSourcesOpsSiteArchived
			}
			action = "asset_linked"
			changed, err = attachSourcesOpsSiteAsset(ctx, tx, id, in.SourcesOpsSiteAssetKey)
		} else {
			var result sql.Result
			result, err = tx.ExecContext(ctx, `DELETE FROM sources_ops_site_assets WHERE site_id=$1 AND kind=$2 AND asset_key=$3`, id, in.Kind, in.Key)
			if err == nil {
				var affected int64
				affected, err = result.RowsAffected()
				changed = affected > 0
			}
		}
		if err != nil || !changed {
			return err
		}
		site, err = scanSourcesOpsSite(tx.QueryRowContext(ctx,
			"UPDATE sources_ops_sites SET revision=revision+1, updated_at=now() WHERE id=$1 RETURNING "+sourcesOpsSiteColumns, id))
		if err != nil {
			return err
		}
		return sourcesOpsSiteActivity(ctx, tx, id, action)
	})
	return site, err
}

func attachSourcesOpsSiteAsset(ctx context.Context, tx *sql.Tx, id int64, key SourcesOpsSiteAssetKey) (bool, error) {
	var siteID int64
	err := tx.QueryRowContext(ctx, `INSERT INTO sources_ops_site_assets (site_id, kind, asset_key) VALUES ($1,$2,$3)
		ON CONFLICT (kind, asset_key) DO NOTHING RETURNING site_id`, id, key.Kind, key.Key).Scan(&siteID)
	if !errors.Is(err, sql.ErrNoRows) {
		return err == nil, err
	}
	err = tx.QueryRowContext(ctx, "SELECT site_id FROM sources_ops_site_assets WHERE kind=$1 AND asset_key=$2", key.Kind, key.Key).Scan(&siteID)
	if errors.Is(err, sql.ErrNoRows) || err == nil && siteID != id {
		return false, ErrSourcesOpsSiteAssetOwned
	}
	return false, err
}
