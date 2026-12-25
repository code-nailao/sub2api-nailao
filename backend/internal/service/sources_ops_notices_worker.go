package service

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"math/big"
	"slices"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"
)

type noticeRouteKey struct {
	subject, metric, unit string
	channelID             int64
}

type noticeRoute struct {
	key         noticeRouteKey
	observation noticeObservation
	channel     NoticeChannel
	rule        NoticeRule
	failureRule NoticeRule
	destination string
	primaryPin  string
	nativeEmail bool
}

type noticeEpisode struct {
	fingerprint         string
	sampleAt, failureAt *time.Time
	failureNotifiedAt   *time.Time
	episode             string
	active              bool
	healthy             int
}

type noticePlan struct {
	config NoticeConfig
	routes map[noticeRouteKey]noticeRoute
}

func (s *AccountOperationsService) noticePlan(ctx context.Context, cfg NoticeConfig, now time.Time) (noticePlan, error) {
	plan := noticePlan{config: cfg, routes: make(map[noticeRouteKey]noticeRoute)}
	if !cfg.Enabled || cfg.EnabledAt == nil {
		return plan, nil
	}
	channels, err := s.enabledNoticeChannels(ctx)
	if err != nil || len(channels) == 0 {
		return plan, err
	}
	index, metrics, err := s.enabledNoticeRules(ctx, channels)
	if err != nil || len(metrics) == 0 {
		return plan, err
	}
	observations, err := s.noticeObservations(ctx, index, metrics, cfg, now)
	if err != nil {
		return plan, err
	}
	for _, obs := range observations {
		if obs.fingerprint == "" {
			continue
		}
		for id, route := range noticeObservationRoutes(obs, index.forObservation(obs), channels) {
			plan.routes[noticeRouteKey{obs.key, obs.metric, obs.unit, id}] = route
		}
	}
	if s.settings != nil && s.settings.settingRepo != nil {
		raw, err := s.settings.settingRepo.GetValue(ctx, SettingKeyAccountQuotaNotifyEmails)
		if err != nil && !errors.Is(err, ErrSettingNotFound) {
			return plan, ErrNoticeUnavailable
		}
		defaults := filterVerifiedEmails(ParseNotifyEmails(raw))
		for key, route := range plan.routes {
			route.nativeEmail = noticeLegacyCovered(route, defaults)
			plan.routes[key] = route
		}
	} else {
		for key, route := range plan.routes {
			route.nativeEmail = noticeLegacyCovered(route, nil)
			plan.routes[key] = route
		}
	}
	return plan, nil
}

type noticeChannelRoute struct {
	channel     NoticeChannel
	destination string
	primaryPin  string
}

func (s *AccountOperationsService) enabledNoticeChannels(ctx context.Context) (map[int64]noticeChannelRoute, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+noticeChannelColumns+` FROM sources_ops_notice_channels WHERE enabled ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make(map[int64]noticeChannelRoute)
	for rows.Next() {
		channel, err := readNoticeChannel(rows)
		if err != nil {
			return nil, err
		}
		out[channel.ID] = noticeChannelRoute{channel: channel}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Close the SQL cursor before resolving native user data through its repo.
	_ = rows.Close()
	for id, row := range out {
		switch row.channel.Kind {
		case "primary_email":
			if destination, err := s.noticePrimaryEmail(ctx); err == nil && s.encryptor != nil {
				row.destination = destination
				row.primaryPin, _ = s.encryptor.Encrypt(destination)
			}
		case "email":
			destination, _, err := s.decryptNoticeChannel(row.channel)
			if err == nil {
				row.destination = destination
			}
		}
		out[id] = row
	}
	return out, nil
}

func (s *AccountOperationsService) enabledNoticeRules(ctx context.Context, channels map[int64]noticeChannelRoute) (noticeRuleIndex, map[string]bool, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+noticeRuleColumns+` FROM sources_ops_notice_rules r
		WHERE r.enabled AND ((r.scope='account' AND EXISTS (SELECT 1 FROM accounts a WHERE a.id=r.target_id AND a.deleted_at IS NULL))
			OR (r.scope='group' AND EXISTS (SELECT 1 FROM groups g WHERE g.id=r.target_id AND g.deleted_at IS NULL)))`)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = rows.Close() }()
	index := noticeRuleIndex{"account": {}, "group": {}}
	metrics := make(map[string]bool)
	for rows.Next() {
		r, err := readNoticeRule(rows, false)
		if err != nil {
			return nil, nil, err
		}
		if !slices.ContainsFunc(r.ChannelIDs, func(id int64) bool { return channels[id].channel.ID == id }) {
			continue
		}
		metrics[r.Metric] = true
		index[r.Scope][r.TargetID] = append(index[r.Scope][r.TargetID], r)
	}
	return index, metrics, rows.Err()
}

func noticeRuleTakesPriority(candidate, current NoticeRule) bool {
	if current.ID == 0 {
		return true
	}
	if candidate.Scope != current.Scope {
		return candidate.Scope == "account"
	}
	a, validA := new(big.Rat).SetString(candidate.Threshold)
	b, validB := new(big.Rat).SetString(current.Threshold)
	if validA && validB && a.Cmp(b) != 0 {
		if candidate.Metric == noticeWallet {
			return a.Cmp(b) > 0
		}
		return a.Cmp(b) < 0
	}
	return candidate.ID < current.ID
}

func noticeObservationRoutes(obs noticeObservation, rules []NoticeRule, channels map[int64]noticeChannelRoute) map[int64]noticeRoute {
	out := make(map[int64]noticeRoute)
	destinations := make(map[string]int64)
	for _, r := range rules {
		if r.Metric != obs.metric || r.Unit != obs.unit {
			continue
		}
		for _, id := range r.ChannelIDs {
			info, ok := channels[id]
			if !ok {
				continue
			}
			if info.destination != "" {
				winner, exists := destinations[info.destination]
				if exists {
					id = min(id, winner)
					loser := info.channel.ID
					if loser < winner {
						loser = winner
					}
					if losingRoute, ok := out[loser]; id != loser && ok {
						winningRoute := out[id]
						if noticeRuleTakesPriority(losingRoute.rule, winningRoute.rule) {
							winningRoute.rule = losingRoute.rule
						}
						if losingRoute.failureRule.ID > 0 && noticeRuleTakesPriority(losingRoute.failureRule, winningRoute.failureRule) {
							winningRoute.failureRule = losingRoute.failureRule
						}
						out[id] = winningRoute
						delete(out, loser)
					}
				}
				destinations[info.destination] = id
				info = channels[id]
			}
			route := out[id]
			route.key = noticeRouteKey{obs.key, obs.metric, obs.unit, id}
			route.observation, route.channel = obs, info.channel
			route.destination, route.primaryPin = info.destination, info.primaryPin
			if noticeRuleTakesPriority(r, route.rule) {
				route.rule = r
			}
			if r.NotifyFailure && noticeRuleTakesPriority(r, route.failureRule) {
				route.failureRule = r
			}
			out[id] = route
		}
	}
	return out
}

func noticeLegacyCovered(route noticeRoute, defaults []string) bool {
	wallet := route.observation.wallet
	if wallet == nil || route.destination == "" || !wallet.Alert.Enabled || wallet.Alert.Unit != route.rule.Unit {
		return false
	}
	original, ok := new(big.Rat).SetString(wallet.Alert.Threshold)
	threshold, valid := new(big.Rat).SetString(route.rule.Threshold)
	if !ok || !valid || original.Cmp(threshold) != 0 {
		return false
	}
	recipients := walletRecipients(wallet.Alert, defaults)
	for i, recipient := range recipients {
		recipients[i], _ = noticeEmail(recipient)
	}
	return slices.Contains(recipients, route.destination)
}

func (r noticeRoute) fingerprint() string {
	// Source provenance, effective unit and the write-only routing endpoint.
	sum := sha256.Sum256([]byte(r.observation.fingerprint + "\x00" + r.channel.destinationCipher))
	return hex.EncodeToString(sum[:])
}

// JSON observations can carry nanoseconds, while the episode and delivery
// timestamps persist only microseconds. Compare identities at that precision,
// but always check freshness against the original timestamp.
func laterNoticeTime(t time.Time, old *time.Time) bool {
	return !t.IsZero() && (old == nil || t.Truncate(time.Microsecond).After(old.Truncate(time.Microsecond)))
}

func advanceNoticeEpisode(previous noticeEpisode, route noticeRoute, now time.Time) (noticeEpisode, string, bool) {
	state := previous
	obs := route.observation
	fingerprint := route.fingerprint()
	if state.fingerprint != fingerprint {
		if state.sampleAt != nil && !laterNoticeTime(obs.sampledAt, state.sampleAt) &&
			!laterNoticeTime(obs.failedAt, state.sampleAt) {
			return previous, "", false
		}
		state = noticeEpisode{fingerprint: fingerprint}
	}
	newFailure := route.failureRule.ID > 0 && noticeFresh(obs.failedAt, now) &&
		!obs.failedAt.Before(route.failureRule.UpdatedAt) && !obs.failedAt.Before(route.channel.UpdatedAt) &&
		laterNoticeTime(obs.failedAt, state.failureAt)
	if newFailure {
		state.failureAt = &obs.failedAt
		if !laterNoticeTime(obs.sampledAt, &obs.failedAt) && laterNoticeTime(obs.failedAt, state.sampleAt) {
			state.healthy = 0
			canSend := !state.active || state.failureNotifiedAt != nil &&
				now.Sub(*state.failureNotifiedAt) >= time.Duration(route.failureRule.Cooldown)*time.Minute
			if canSend {
				if !state.active {
					state.active, state.episode = true, uuid.NewString()
				}
				state.failureNotifiedAt = &now
				return state, "failure", true
			}
		}
	}
	if !noticeFresh(obs.sampledAt, now) || !laterNoticeTime(obs.sampledAt, state.sampleAt) ||
		!laterNoticeTime(obs.sampledAt, state.failureAt) {
		if !noticeFresh(obs.sampledAt, now) && state.healthy > 0 {
			state.healthy = 0
			return state, "", true
		}
		return state, "", newFailure
	}
	sample := obs.sampledAt.Truncate(time.Microsecond)
	if state.sampleAt != nil && sample.Sub(*state.sampleAt) > noticeSampleAge {
		state.healthy = 0
	}
	state.sampleAt = &sample
	if obs.breached(route.rule) {
		state.healthy = 0
		if !state.active {
			state.active, state.episode = true, uuid.NewString()
			state.failureNotifiedAt = nil
			return state, "alert", true
		}
		return state, "", true
	}
	if state.active {
		state.healthy++
		if state.healthy >= 2 {
			state.active, state.healthy = false, 0
			if route.rule.NotifyRecovery {
				return state, "recovery", true
			}
		}
	}
	return state, "", true
}

func noticeEpisodeStates(ctx context.Context, tx *sql.Tx, enabledAt time.Time) (map[noticeRouteKey]noticeEpisode, error) {
	rows, err := tx.QueryContext(ctx, `SELECT subject_key,metric,unit,channel_id,fingerprint,sample_at,failure_at,
		failure_notified_at,coalesce(episode::text,''),active,healthy
		FROM sources_ops_notice_episodes WHERE enabled_at=$1`, enabledAt)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	states := make(map[noticeRouteKey]noticeEpisode)
	for rows.Next() {
		var key noticeRouteKey
		var state noticeEpisode
		if err := rows.Scan(&key.subject, &key.metric, &key.unit, &key.channelID, &state.fingerprint, &state.sampleAt,
			&state.failureAt, &state.failureNotifiedAt, &state.episode, &state.active, &state.healthy); err != nil {
			return nil, err
		}
		states[key] = state
	}
	return states, rows.Err()
}

func saveNoticeEpisode(ctx context.Context, tx *sql.Tx, route noticeRoute, state noticeEpisode, enabledAt, now time.Time) error {
	key := route.key
	_, err := tx.ExecContext(ctx, `INSERT INTO sources_ops_notice_episodes
		(subject_key,metric,unit,channel_id,fingerprint,enabled_at,sample_at,failure_at,failure_notified_at,episode,active,healthy,updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,NULLIF($10,'')::uuid,$11,$12,$13)
		ON CONFLICT (subject_key,metric,unit,channel_id) DO UPDATE SET fingerprint=EXCLUDED.fingerprint,
			enabled_at=EXCLUDED.enabled_at,sample_at=EXCLUDED.sample_at,failure_at=EXCLUDED.failure_at,
			failure_notified_at=EXCLUDED.failure_notified_at,episode=EXCLUDED.episode,
			active=EXCLUDED.active,healthy=EXCLUDED.healthy,updated_at=EXCLUDED.updated_at`,
		key.subject, key.metric, key.unit, key.channelID, state.fingerprint, enabledAt, state.sampleAt,
		state.failureAt, state.failureNotifiedAt, state.episode, state.active, state.healthy, now)
	return err
}

func queueNoticeEpisode(ctx context.Context, tx *sql.Tx, route noticeRoute, state noticeEpisode, event string, now time.Time) error {
	rule := route.rule
	observedAt, value := state.sampleAt, route.observation.value
	if event == "failure" {
		rule, observedAt, value = route.failureRule, state.failureAt, ""
		var exists bool
		cutoff := now.Add(-time.Duration(rule.Cooldown) * time.Minute)
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM sources_ops_notice_records
			WHERE event='failure' AND channel_id=$1 AND metric=$2 AND created_at>=$3 AND status<>'cancelled'
			AND (subject_key=$4 OR ($5='group' AND scope=$5 AND target_id=$6)))`,
			route.channel.ID, route.key.metric, cutoff, route.key.subject, rule.Scope, rule.TargetID).Scan(&exists); err != nil || exists {
			return err
		}
	}
	if event == "recovery" {
		var opened bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM sources_ops_notice_records
			WHERE episode=$1 AND channel_id=$2 AND event IN ('alert','failure') AND status IN ('sent','uncertain'))`,
			state.episode, route.channel.ID).Scan(&opened); err != nil || !opened {
			return err
		}
	}
	status, code := "pending", ""
	if route.nativeEmail && event == "alert" {
		status, code = "cancelled", "native_wallet_email"
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO sources_ops_notice_records
		(event,status,channel_id,channel_revision,rule_id,rule_revision,scope,target_id,subject_key,account_ids,
		 metric,unit,observed_value,observed_at,episode,primary_email_cipher,result_code,next_attempt_at,created_at,updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,NULLIF($12,''),NULLIF($13,''),$14,$15,
			NULLIF($16,''),NULLIF($17,''),$18,$18,$18)`,
		event, status, route.channel.ID, route.channel.Revision, rule.ID, rule.Revision, rule.Scope, rule.TargetID,
		route.key.subject, pq.Array(route.observation.accountIDs), route.key.metric, route.key.unit, value,
		observedAt, state.episode, route.primaryPin, code, now)
	return err
}

func (s *AccountOperationsService) observeNotices(ctx context.Context, plan noticePlan, now time.Time) error {
	if len(plan.routes) == 0 {
		return nil
	}
	return s.withNoticeConfig(ctx, func(tx *sql.Tx, actual NoticeConfig) error {
		if actual.Revision != plan.config.Revision || !actual.Enabled || actual.EnabledAt == nil {
			return nil
		}
		states, err := noticeEpisodeStates(ctx, tx, *actual.EnabledAt)
		if err != nil {
			return err
		}
		keys := make([]noticeRouteKey, 0, len(plan.routes))
		for key := range plan.routes {
			keys = append(keys, key)
		}
		sort.Slice(keys, func(i, j int) bool {
			a, b := keys[i], keys[j]
			if a.subject != b.subject {
				return a.subject < b.subject
			}
			if a.metric != b.metric {
				return a.metric < b.metric
			}
			if a.unit != b.unit {
				return a.unit < b.unit
			}
			return a.channelID < b.channelID
		})
		for _, key := range keys {
			route := plan.routes[key]
			state, event, changed := advanceNoticeEpisode(states[key], route, now)
			if !changed {
				continue
			}
			if err := saveNoticeEpisode(ctx, tx, route, state, *actual.EnabledAt, now); err != nil {
				return err
			}
			if event != "" {
				if err := queueNoticeEpisode(ctx, tx, route, state, event, now); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

type noticeClaim struct {
	record              NoticeRecord
	channel             NoticeChannel
	destination, secret string
}

func (s *AccountOperationsService) claimNotice(ctx context.Context, plan noticePlan, now time.Time) (noticeClaim, bool, error) {
	var claim noticeClaim
	var advanced bool
	err := s.withNoticeConfig(ctx, func(tx *sql.Tx, actual NoticeConfig) error {
		var channelRevision, ruleRevision int64
		var episode, primaryCipher string
		args := append(noticeRecordScan(&claim.record), &channelRevision, &ruleRevision, &episode, &primaryCipher)
		err := tx.QueryRowContext(ctx, `SELECT `+noticeRecordProjection+`,
			channel_revision,coalesce(rule_revision,0),coalesce(episode::text,''),coalesce(primary_email_cipher,'')
			FROM sources_ops_notice_records
			WHERE status IN ('pending','retry') AND next_attempt_at<=$1 AND ($2 OR event='test')
			ORDER BY (event='test') DESC,next_attempt_at,id LIMIT 1 FOR UPDATE`,
			now, plan.config.Enabled && actual.Revision == plan.config.Revision).Scan(args...)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		advanced = true
		r := &claim.record
		if r.Event == "test" && now.Sub(r.CreatedAt) > 15*time.Minute {
			return finishNoticeClaimBeforeSend(ctx, tx, r.ID, "cancelled", "test_expired", now)
		}
		channel, err := noticeChannel(ctx, tx, r.ChannelID)
		if errors.Is(err, ErrNoticeMissing) || err == nil && channel.Revision != channelRevision {
			return finishNoticeClaimBeforeSend(ctx, tx, r.ID, "cancelled", "configuration_changed", now)
		}
		if err != nil {
			return err
		}
		claim.channel = channel
		if r.Event != "test" {
			var reason string
			key := noticeRouteKey{r.SubjectKey, r.Metric, r.Unit, r.ChannelID}
			if plan.routes[key].key != key {
				reason = "configuration_changed"
			} else {
				reason, err = noticeStillCurrent(ctx, tx, plan.routes[key], *r, ruleRevision, episode, now)
				if err != nil {
					return err
				}
			}
			if reason != "" {
				return finishNoticeClaimBeforeSend(ctx, tx, r.ID, "cancelled", reason, now)
			}
		}
		if channel.Kind == "primary_email" {
			if primaryCipher == "" || s.encryptor == nil {
				return finishNoticeClaimBeforeSend(ctx, tx, r.ID, "failed", "mail_unavailable", now)
			}
			pinned, decryptErr := s.encryptor.Decrypt(primaryCipher)
			current, currentErr := s.noticePrimaryEmail(ctx)
			if decryptErr != nil || currentErr != nil || pinned != current {
				return finishNoticeClaimBeforeSend(ctx, tx, r.ID, "cancelled", "configuration_changed", now)
			}
			claim.destination = current
		} else {
			claim.destination, claim.secret, err = s.decryptNoticeChannel(channel)
			if err != nil {
				return finishNoticeClaimBeforeSend(ctx, tx, r.ID, "failed", "configuration_unavailable", now)
			}
		}
		// Commit before the network begins. An expired sending row can only be
		// marked uncertain, even if the process died before the actual write.
		_, err = tx.ExecContext(ctx, `UPDATE sources_ops_notice_records SET status='sending',attempts=attempts+1,
			lease_until=$2,updated_at=$3 WHERE id=$1`, r.ID, now.Add(noticeDeliveryLease), now)
		if err == nil {
			r.Attempts++
			r.Status = "sending"
		}
		return err
	})
	return claim, advanced, err
}

func finishNoticeClaimBeforeSend(ctx context.Context, tx *sql.Tx, id, status, reason string, now time.Time) error {
	_, err := tx.ExecContext(ctx, `UPDATE sources_ops_notice_records SET status=$2,result_code=$3,updated_at=$4,
		primary_email_cipher=NULL,next_attempt_at=NULL WHERE id=$1`, id, status, reason, now)
	return err
}

func noticeStillCurrent(ctx context.Context, tx *sql.Tx, route noticeRoute, r NoticeRecord, revision int64, episode string, now time.Time) (string, error) {
	rule := route.rule
	if r.Event == "failure" {
		rule = route.failureRule
	}
	if rule.ID != r.RuleID || rule.Revision != revision ||
		(r.Event == "alert" && route.nativeEmail) {
		return "configuration_changed", nil
	}
	var active bool
	var current string
	var fingerprint string
	err := tx.QueryRowContext(ctx, `SELECT active,coalesce(episode::text,''),fingerprint
		FROM sources_ops_notice_episodes WHERE subject_key=$1 AND metric=$2 AND unit=$3 AND channel_id=$4`,
		r.SubjectKey, r.Metric, r.Unit, r.ChannelID).Scan(&active, &current, &fingerprint)
	if errors.Is(err, sql.ErrNoRows) {
		return "signal_changed", nil
	}
	if err != nil {
		return "", err
	}
	if current != episode || fingerprint != route.fingerprint() || active == (r.Event == "recovery") {
		return "signal_changed", nil
	}
	obs := route.observation
	if r.Event == "failure" {
		if r.ObservedAt == nil || !noticeFresh(*r.ObservedAt, now) ||
			laterNoticeTime(obs.sampledAt, r.ObservedAt) && !obs.breached(rule) {
			return "signal_changed", nil
		}
	} else if !noticeFresh(obs.sampledAt, now) || obs.breached(rule) == (r.Event == "recovery") {
		return "signal_changed", nil
	}
	return "", nil
}

func (s *AccountOperationsService) finishNotice(ctx context.Context, claim noticeClaim, outcome noticeDeliveryResult, now time.Time) error {
	r := claim.record
	var next *time.Time
	if outcome.status == "retry" {
		if r.Event == "test" || r.Attempts >= 3 {
			outcome.status = "failed"
		} else {
			t := now.Add(outcome.retry)
			next = &t
		}
	}
	finalizeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	_, err := s.db.ExecContext(finalizeCtx, `UPDATE sources_ops_notice_records SET status=$3::varchar,result_code=$4,updated_at=$5,
		next_attempt_at=$6,lease_until=NULL,primary_email_cipher=CASE WHEN $3::varchar='retry' THEN primary_email_cipher ELSE NULL END
		WHERE id=$1 AND attempts=$2 AND status='sending'`, r.ID, r.Attempts, outcome.status, outcome.code, now, next)
	return err
}

func (s *AccountOperationsService) TickNotices(ctx context.Context) error {
	if s == nil || s.db == nil {
		return nil
	}
	err := s.tickNotices(ctx, time.Now, s.sendNotice)
	if err != nil {
		return ErrNoticeUnavailable
	}
	return nil
}

func (s *AccountOperationsService) tickNotices(ctx context.Context, clock func() time.Time, send noticeSender) error {
	now := clock().UTC()
	if _, err := s.db.ExecContext(ctx, `UPDATE sources_ops_notice_records SET status='uncertain',
		result_code='result_unknown',updated_at=$1,lease_until=NULL,primary_email_cipher=NULL
		WHERE status='sending' AND lease_until<=$1`, now); err != nil {
		return err
	}
	cfg, err := noticeConfig(ctx, s.db, false)
	if err != nil {
		return err
	}
	plan, observationErr := s.noticePlan(ctx, cfg, now)
	if observationErr == nil {
		observationErr = s.observeNotices(ctx, plan, now)
	}
	if observationErr != nil {
		// Explicit tests are independent of the current wallet or quota inputs.
		plan.config.Enabled = false
	}
	for i := 0; i < 12 && ctx.Err() == nil; i++ {
		claim, advanced, err := s.claimNotice(ctx, plan, clock().UTC())
		if err != nil {
			return err
		}
		if !advanced {
			break
		}
		if claim.record.Status == "sending" {
			result := send(ctx, claim.channel, claim.destination, claim.secret, claim.record)
			if err := s.finishNotice(ctx, claim, result, clock().UTC()); err != nil {
				return err
			}
		}
	}
	return observationErr
}
