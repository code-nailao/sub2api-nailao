package repository

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

const ingressRejectUpsertChunkSize = 500

func (r *opsRepository) BatchUpsertIngressRejects(ctx context.Context, items []*service.OpsIngressRejectAggregate) error {
	if r == nil || r.db == nil || len(items) == 0 {
		return nil
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	for start := 0; start < len(items); start += ingressRejectUpsertChunkSize {
		end := start + ingressRejectUpsertChunkSize
		if end > len(items) {
			end = len(items)
		}
		valid := make([]*service.OpsIngressRejectAggregate, 0, end-start)
		for _, item := range items[start:end] {
			if item != nil && item.RequestCount > 0 {
				valid = append(valid, item)
			}
		}
		if len(valid) == 0 {
			continue
		}

		var query strings.Builder
		_, _ = query.WriteString(`INSERT INTO ops_ingress_reject_aggregates
  (bucket_start, reject_reason, route_family, protocol, client_ip, user_id, api_key_id, request_count, first_seen, last_seen,
   first_sample, last_sample)
VALUES `)
		args := make([]any, 0, len(valid)*12)
		for i, item := range valid {
			if i > 0 {
				_ = query.WriteByte(',')
			}
			base := len(args)
			fmt.Fprintf(&query, "($%d,$%d,$%d,$%d,$%d,$%d,$%d,$%d,$%d,$%d,$%d::jsonb,$%d::jsonb)",
				base+1, base+2, base+3, base+4, base+5, base+6, base+7, base+8, base+9, base+10, base+11, base+12)
			var userID, apiKeyID int64
			if item.UserID != nil {
				userID = *item.UserID
			}
			if item.APIKeyID != nil {
				apiKeyID = *item.APIKeyID
			}
			firstSample, err := encodeIngressRejectSample(item.FirstSample)
			if err != nil {
				return err
			}
			lastSample, err := encodeIngressRejectSample(item.LastSample)
			if err != nil {
				return err
			}
			args = append(args, item.BucketStart.UTC(), item.RejectReason, item.RouteFamily, item.Protocol,
				item.ClientIP, userID, apiKeyID, item.RequestCount, item.FirstSeen.UTC(), item.LastSeen.UTC(),
				firstSample, lastSample)
		}
		_, _ = query.WriteString(`
ON CONFLICT (bucket_start, reject_reason, route_family, protocol, client_ip, user_id, api_key_id)
DO UPDATE SET request_count = ops_ingress_reject_aggregates.request_count + EXCLUDED.request_count,
              first_seen = LEAST(ops_ingress_reject_aggregates.first_seen, EXCLUDED.first_seen),
              last_seen = GREATEST(ops_ingress_reject_aggregates.last_seen, EXCLUDED.last_seen),
              first_sample = CASE
                WHEN EXCLUDED.first_seen < ops_ingress_reject_aggregates.first_seen THEN EXCLUDED.first_sample
                WHEN EXCLUDED.first_seen = ops_ingress_reject_aggregates.first_seen
                  THEN COALESCE(ops_ingress_reject_aggregates.first_sample, EXCLUDED.first_sample)
                ELSE ops_ingress_reject_aggregates.first_sample END,
              last_sample = CASE
                WHEN EXCLUDED.last_seen > ops_ingress_reject_aggregates.last_seen THEN EXCLUDED.last_sample
                WHEN EXCLUDED.last_seen = ops_ingress_reject_aggregates.last_seen
                  THEN COALESCE(ops_ingress_reject_aggregates.last_sample, EXCLUDED.last_sample)
                ELSE ops_ingress_reject_aggregates.last_sample END,
              updated_at = NOW()`)
		if _, err := tx.ExecContext(ctx, query.String(), args...); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func encodeIngressRejectSample(sample *service.OpsIngressRejectSample) (any, error) {
	if sample == nil {
		return nil, nil
	}
	encoded, err := json.Marshal(sample)
	return string(encoded), err
}

func (r *opsRepository) SummarizeGatewayCapacityRejects(ctx context.Context, start, end time.Time) (*service.OpsCapacityRejectSummary, error) {
	result := &service.OpsCapacityRejectSummary{StartTime: start.UTC(), EndTime: end.UTC()}
	// Use only the existing (reject_reason, bucket_start) index and the short
	// minute range selected by the service. Do not read or join detailed logs.
	const query = `SELECT
  COALESCE(SUM(request_count) FILTER (WHERE reject_reason = $1), 0),
  COALESCE(SUM(request_count) FILTER (WHERE reject_reason = $2), 0),
  COALESCE(SUM(request_count) FILTER (WHERE bucket_start = $5), 0)
FROM ops_ingress_reject_aggregates
WHERE reject_reason IN ($1, $2) AND bucket_start >= $3 AND bucket_start < $4`
	err := r.db.QueryRowContext(ctx, query, service.IngressRejectGatewayQueueFull, service.IngressRejectGatewayConcurrencyLimit,
		result.StartTime, result.EndTime, result.EndTime.Add(-time.Minute)).Scan(
		&result.QueueFullCount, &result.ConcurrencyLimitCount, &result.LastMinuteCount)
	if err != nil {
		return nil, err
	}
	return result, nil
}

func (r *opsRepository) ListIngressRejects(ctx context.Context, filter *service.OpsIngressRejectFilter) (*service.OpsIngressRejectList, error) {
	if r == nil || r.db == nil {
		return nil, fmt.Errorf("nil ops repository")
	}
	if filter == nil {
		filter = &service.OpsIngressRejectFilter{}
	}
	page, pageSize := filter.Page, filter.PageSize
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 50
	}
	if pageSize > 200 {
		pageSize = 200
	}

	clauses := []string{"1=1"}
	args := make([]any, 0)
	add := func(expr string, value any) {
		args = append(args, value)
		clauses = append(clauses, fmt.Sprintf(expr, len(args)))
	}
	if filter.StartTime != nil {
		add("bucket_start >= $%d", filter.StartTime.UTC())
	}
	if filter.EndTime != nil {
		add("bucket_start < $%d", filter.EndTime.UTC())
	}
	if value := strings.TrimSpace(filter.RejectReason); value != "" {
		add("reject_reason = $%d", value)
	}
	if value := strings.TrimSpace(filter.RouteFamily); value != "" {
		add("route_family = $%d", value)
	}
	if value := strings.TrimSpace(filter.Protocol); value != "" {
		add("protocol = $%d", value)
	}
	if value := strings.TrimSpace(filter.ClientIP); value != "" {
		add("client_ip = $%d::inet", value)
	}
	if filter.UserID != nil {
		add("user_id = $%d", *filter.UserID)
	}
	if filter.APIKeyID != nil {
		add("api_key_id = $%d", *filter.APIKeyID)
	}
	where := "WHERE " + strings.Join(clauses, " AND ")

	var total int
	if err := r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM ops_ingress_reject_aggregates "+where, args...).Scan(&total); err != nil {
		return nil, err
	}
	args = append(args, pageSize, (page-1)*pageSize)
	query := fmt.Sprintf(`SELECT id,bucket_start,reject_reason,route_family,protocol,host(client_ip),user_id,api_key_id,request_count,first_seen,last_seen,
       first_sample, last_sample
FROM ops_ingress_reject_aggregates %s ORDER BY bucket_start DESC,id DESC LIMIT $%d OFFSET $%d`, where, len(args)-1, len(args))
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	result := &service.OpsIngressRejectList{
		Items: make([]*service.OpsIngressRejectAggregate, 0, pageSize), Total: total, Page: page, PageSize: pageSize,
	}
	for rows.Next() {
		item := &service.OpsIngressRejectAggregate{}
		var userID, apiKeyID int64
		var firstSample, lastSample []byte
		if err := rows.Scan(&item.ID, &item.BucketStart, &item.RejectReason, &item.RouteFamily, &item.Protocol,
			&item.ClientIP, &userID, &apiKeyID, &item.RequestCount, &item.FirstSeen, &item.LastSeen,
			&firstSample, &lastSample); err != nil {
			return nil, err
		}
		if len(firstSample) > 0 {
			if err := json.Unmarshal(firstSample, &item.FirstSample); err != nil {
				return nil, err
			}
		}
		if len(lastSample) > 0 {
			if err := json.Unmarshal(lastSample, &item.LastSample); err != nil {
				return nil, err
			}
		}
		if userID > 0 {
			item.UserID = &userID
		}
		if apiKeyID > 0 {
			item.APIKeyID = &apiKeyID
		}
		result.Items = append(result.Items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return result, nil
}
