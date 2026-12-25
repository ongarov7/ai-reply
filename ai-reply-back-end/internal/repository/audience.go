package repository

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/aireply/ai-reply-back-end/internal/domain"
	"github.com/aireply/ai-reply-back-end/internal/traits"
)

// AudienceQuery — push алушыларын таңдау шарттары.
//
// Everything a campaign can target is expressed here as SQL over
// installations, users, subscriptions, plans and today's usage. Values always
// travel as bind arguments; the only text concatenated into the query is this
// file's own fixed fragments, chosen by validated enum values — never a field
// name or an expression from a request.
type AudienceQuery struct {
	RequireExternalWebTopup bool
	Filter                  domain.AudienceFilter
	// Recipients — Filter.UserIDs plus the accounts Filter.Emails resolved to.
	// Used only when the filter names people: an empty list then matches nobody.
	Recipients []string
	Category   string
	Now        time.Time
	// Today — the usage_daily date (YYYY-MM-DD) in the app timezone.
	Today string
	// DefaultPlanID — the plan of an account without a usable subscription.
	DefaultPlanID string
	// QuotaLowPercent — the "near exhaustion" share of the daily limit.
	QuotaLowPercent int
	// Platforms — platforms push can reach now; with none nothing is reachable.
	Platforms []string
	// StaleAfter — installations not seen for this long are not reachable
	// (FCM drops tokens unused for 270 days).
	StaleAfter time.Duration
	// UserID — only this account's installations (per-user notifications).
	UserID string
	// InstallationIDs is a server-only target restriction. Nil means all;
	// an empty non-nil slice means no recipients, never an account broadcast.
	InstallationIDs []string
}

// supportedLanguages — SQL тізімі: 'kk','ru','en','uz' (domain.Locales тұрақты мәндерінен).
var supportedLanguages = func() string {
	quoted := make([]string, len(domain.Locales))
	for i, l := range domain.Locales {
		quoted[i] = "'" + l + "'"
	}
	return strings.Join(quoted, ",")
}()

// resolvedLanguage — бір орнатуға жіберілетін хабарламаның тілі: қолданушы таңдаған
// тіл → құрылғы тілі → тіркелгі тілі → en.
var resolvedLanguage = `(CASE
	WHEN u.preferred_language IN (` + supportedLanguages + `) THEN u.preferred_language
	WHEN i.locale IN (` + supportedLanguages + `) THEN i.locale
	WHEN u.locale IN (` + supportedLanguages + `) THEN u.locale
	ELSE 'en' END)`

// Filter each device before choosing one account language for a campaign.
// Without an explicit preference the latest eligible device wins. Both
// preview and fan-out must use the same choice, even for bilingual accounts.
var campaignLanguage = `FIRST_VALUE(` + resolvedLanguage + `) OVER (
    PARTITION BY i.user_id ORDER BY i.last_seen_at DESC, i.id)`

// usableSubscription — жазылым қазір жарамды (subscriptions s, бір аргумент: now).
const usableSubscription = `s.status IN ('active','trial') AND (s.expires_at IS NULL OR s.expires_at > ?)`

// demoSubscription — тариф сынақ мерзімімен не demo провайдерінің төлемімен алынған.
const demoSubscription = `(s.status = 'trial' OR (s.source = 'payment' AND (
	SELECT pay.provider FROM payments pay
	WHERE pay.user_id = s.user_id AND pay.plan_id = s.plan_id AND pay.status = 'succeeded'
	ORDER BY pay.updated_at DESC LIMIT 1) = 'demo'))`

// paidSubscription — ақылы тарифтің жарамды жазылымы бар (бір аргумент: now).
func paidSubscription(extra string) string {
	return `EXISTS (SELECT 1 FROM subscriptions s JOIN plans p ON p.id = s.plan_id
		WHERE s.user_id = u.id AND p.is_free = 0 AND ` + usableSubscription + extra + `)`
}

// paidEver — ақылы тариф бір кезде болған.
const paidEver = `EXISTS (SELECT 1 FROM subscriptions s JOIN plans p ON p.id = s.plan_id
	WHERE s.user_id = u.id AND p.is_free = 0 AND s.status IN ('active','trial','expired','cancelled'))`

// currentPlan — тіркелгінің қазіргі тарифі: жарамды жазылымы, болмаса әдепкі тегін тариф
// (екі аргумент: now, default plan id).
const currentPlan = `COALESCE((SELECT s.plan_id FROM subscriptions s
	WHERE s.user_id = u.id AND ` + usableSubscription + `
	ORDER BY CASE s.status WHEN 'active' THEN 0 ELSE 1 END, s.created_at DESC LIMIT 1), ?)`

// Shared by previews, recipient snapshots and each push attempt. Accepting
// the participation rules is independent of opting into giveaway messages.
const giveawayPushAllowed = `EXISTS (SELECT 1 FROM marketing_page WHERE id=1 AND published=1)
	AND EXISTS (SELECT 1 FROM giveaway_push_consents g WHERE g.user_id=u.id AND g.opted_in=1)`

// matchClause — сүзгі шарттары (қол жетімділікке қарамай).
//
// Only installations attached to an active, ordinary account: anonymous
// devices, the simulator account and legacy install tokens are never part of
// an audience.
func matchClause(q AudienceQuery) (string, []any) {
	f := q.Filter
	now := ms(q.Now)
	where := []string{"u.status = 'active'", "u.deleted_at IS NULL", "u.kind = 'account'"}
	args := []any{}
	if f.Giveaway {
		if q.Category != domain.CategoryMarketing {
			return "0 = 1", nil
		}
		where = append(where, giveawayPushAllowed)
	}
	if q.RequireExternalWebTopup {
		// Keep this in the creation transaction, so an unsupported token cannot
		// consume a once-only event before a compatible installation registers.
		where = append(where, "i.platform = 'ios'", "i.app_version_num >= 1002000", "length(i.app_build) BETWEEN 1 AND 9", "i.app_build NOT GLOB '*[^0-9]*'", "CAST(i.app_build AS INTEGER) >= 14")
	}

	if q.UserID != "" {
		where = append(where, "u.id = ?")
		args = append(args, q.UserID)
	}
	if q.InstallationIDs != nil {
		if len(q.InstallationIDs) == 0 {
			where = append(where, "0 = 1")
		} else {
			where = append(where, "i.id IN ("+placeholders(len(q.InstallationIDs))+")")
			for _, id := range q.InstallationIDs {
				args = append(args, id)
			}
		}
	}
	if len(f.Platforms) > 0 {
		where = append(where, "i.platform IN ("+placeholders(len(f.Platforms))+")")
		for _, p := range f.Platforms {
			args = append(args, p)
		}
	}
	// The legacy paid/free segments only cover the subscriptions table.
	// Pro also includes active App Store, Play and BCC entitlements.
	if f.Pro != "" {
		clause := `(EXISTS (SELECT 1 FROM subscriptions s JOIN plans p ON p.id=s.plan_id
     WHERE s.user_id=u.id AND s.status IN ('active','trial') AND (s.expires_at IS NULL OR s.expires_at>=?)
     AND p.is_free=0 AND p.entitlement_kind='unlimited')
    OR EXISTS (SELECT 1 FROM apple_subscriptions a JOIN plans p ON p.id=a.plan_id
     WHERE a.user_id=u.id AND a.revoked_at IS NULL AND a.expires_at>? AND p.is_free=0 AND p.entitlement_kind='unlimited')
    OR EXISTS (SELECT 1 FROM google_subscriptions g JOIN plans p ON p.id=g.plan_id
     WHERE g.user_id=u.id AND g.revoked_at IS NULL AND g.superseded_by='' AND g.state IN (?,?,?)
     AND (g.expires_at>? OR (g.auto_renew=1 AND g.state<>? AND g.read_at<g.expires_at AND g.expires_at>?))
     AND p.is_free=0 AND p.entitlement_kind='unlimited')
    OR EXISTS (SELECT 1 FROM bcc_subscription_periods period JOIN bcc_subscriptions b ON b.id=period.subscription_id
     WHERE b.user_id=u.id AND period.revoked_at IS NULL AND period.starts_at<=? AND period.expires_at>?
     AND json_extract(b.snapshot_json,'$.unlimited')=1))`
		if f.Pro == "without" {
			clause = "NOT " + clause
		}
		where = append(where, clause)
		args = append(args, now, now, domain.GoogleSubActive, domain.GoogleSubGrace, domain.GoogleSubCanceled, now, domain.GoogleSubCanceled, ms(q.Now.Add(-googleRenewalBridge)), now, now)
	}
	switch f.Segment {
	case domain.SegmentFree:
		where = append(where, "NOT "+paidSubscription(""))
		args = append(args, now)
	case domain.SegmentPaid:
		where = append(where, paidSubscription(" AND NOT "+demoSubscription))
		args = append(args, now)
	case domain.SegmentDemo:
		where = append(where, paidSubscription(" AND "+demoSubscription))
		args = append(args, now)
	}
	switch f.Subscription {
	case domain.SubscriptionFilterActive:
		where = append(where, paidSubscription(""))
		args = append(args, now)
	case domain.SubscriptionFilterExpired:
		where = append(where, paidEver, "NOT "+paidSubscription(""))
		args = append(args, now)
	}
	if len(f.PlanIDs) > 0 {
		where = append(where, currentPlan+" IN ("+placeholders(len(f.PlanIDs))+")")
		args = append(args, now, q.DefaultPlanID)
		for _, id := range f.PlanIDs {
			args = append(args, id)
		}
	}
	if len(f.Languages) > 0 {
		where = append(where, resolvedLanguage+" IN ("+placeholders(len(f.Languages))+")")
		for _, l := range f.Languages {
			args = append(args, l)
		}
	}
	if f.Quota != "" {
		clause, quotaArgs := quotaClause(q)
		where = append(where, clause)
		args = append(args, quotaArgs...)
	}
	if f.Diagnostics != "" {
		// The same fixed fragment as the admin diagnostics list (only validated filter names reach here).
		where = append(where, `EXISTS (SELECT 1 FROM installation_diagnostics d WHERE d.installation_id = i.id AND `+
			diagnosticsFilterClause(f.Diagnostics)+`)`)
	}
	if f.Specific() {
		if len(q.Recipients) == 0 {
			where = append(where, "0 = 1")
		} else {
			where = append(where, "u.id IN ("+placeholders(len(q.Recipients))+")")
			for _, id := range q.Recipients {
				args = append(args, id)
			}
		}
	}
	return strings.Join(where, " AND "), args
}

// quotaClause — бүгінгі қалдық: has_remaining (шектен көп), near_exhaustion
// (0 < қалдық ≤ шек), exhausted (қалдық жоқ). Шек = max(1, ceil(лимит × % / 100)).
//
// The remaining count is the combined one, as in the automatic quota notices:
// what is left of the plan today plus an active pass, the welcome bonus and
// credits. Someone whose plan is used up but who still has bonus replies is
// not "exhausted".
func quotaClause(q AudienceQuery) (string, []any) {
	// Base in the subscriptions table was assigned by hand and keeps its daily
	// allowance, as in subscriptions.Entitlement; a bought Base has only credits.
	limit := `COALESCE((SELECT CASE WHEN p.code = 'base_monthly' AND p.entitlement_kind = 'monthly'
		THEN (SELECT CAST(value AS INTEGER) FROM system_settings WHERE key = 'apple_base_legacy_daily_units')
		ELSE p.daily_message_limit END FROM plans p WHERE p.id = ` + currentPlan + `), 0)`
	limitArgs := []any{ms(q.Now), q.DefaultPlanID}
	used := `COALESCE((SELECT ud.used FROM usage_daily ud WHERE ud.user_id = u.id AND ud.usage_date = ?), 0)`
	extra := `COALESCE((SELECT SUM(g.units_remaining) FROM credit_grants g
		WHERE g.user_id = u.id AND g.status = 'active' AND g.units_remaining > 0
		  AND g.starts_at <= ? AND (g.expires_at IS NULL OR g.expires_at > ?)), 0)`
	remaining := "(MAX(" + limit + " - " + used + ", 0) + " + extra + ")"
	remainingArgs := append(append([]any{}, limitArgs...), q.Today, ms(q.Now), ms(q.Now))
	threshold := "MAX(1, (" + limit + " * ? + 99) / 100)"
	thresholdArgs := append(append([]any{}, limitArgs...), q.QuotaLowPercent)

	switch q.Filter.Quota {
	case domain.QuotaExhausted:
		return remaining + " <= 0", remainingArgs
	case domain.QuotaNearExhausted:
		args := append(append(append([]any{}, remainingArgs...), remainingArgs...), thresholdArgs...)
		return remaining + " > 0 AND " + remaining + " <= " + threshold, args
	default: // domain.QuotaHasRemaining
		return remaining + " > " + threshold, append(append([]any{}, remainingArgs...), thresholdArgs...)
	}
}

// reachableClause — хабарламаны шынымен жеткізуге болатын орнатулар.
//
// A live token, the in-app switch on, OS permission that shows alerts, a
// configured provider, seen recently enough, and — unless the category is
// security — the account has not switched this category off. Marketing is
// opt-in: only accounts that switched it on are reached.
// reachCheck is shared by dispatch eligibility and the explanation of exclusions.
type reachCheck struct {
	clause string
	args   []any
	reason string
}

func reachChecks(q AudienceQuery) []reachCheck {
	checks := []reachCheck{
		{"i.push_status = 'active'", nil, "token_inactive"},
		{"i.push_token_sealed IS NOT NULL AND i.push_token_sealed <> ''", nil, "missing_token"},
		{"i.notifications_enabled = 1", nil, "disabled_in_app"},
		{"i.push_permission IN ('authorized','provisional','ephemeral','unknown')", nil, "permission_denied"},
	}
	if len(q.Platforms) == 0 {
		checks = append(checks, reachCheck{"0 = 1", nil, "provider_unavailable"})
	} else {
		args := make([]any, len(q.Platforms))
		for i, p := range q.Platforms {
			args[i] = p
		}
		checks = append(checks, reachCheck{"i.platform IN (" + placeholders(len(q.Platforms)) + ")", args, "provider_unavailable"})
	}
	if q.StaleAfter > 0 {
		checks = append(checks, reachCheck{"i.last_seen_at >= ?", []any{ms(q.Now.Add(-q.StaleAfter))}, "stale_device"})
	}
	switch {
	case domain.CategoryOptIn(q.Category):
		checks = append(checks, reachCheck{`EXISTS (SELECT 1 FROM notification_preferences np
   WHERE np.user_id = i.user_id AND np.category = ? AND np.enabled = 1)`, []any{q.Category}, "category_not_opted_in"})
	case domain.CategoryOptional(q.Category):
		checks = append(checks, reachCheck{`NOT EXISTS (SELECT 1 FROM notification_preferences np
   WHERE np.user_id = i.user_id AND np.category = ? AND np.enabled = 0)`, []any{q.Category}, "category_disabled"})
	}
	return checks
}

func reachableClause(q AudienceQuery) (string, []any) {
	var where []string
	var args []any
	for _, c := range reachChecks(q) {
		where = append(where, c.clause)
		args = append(args, c.args...)
	}
	return strings.Join(where, " AND "), args
}

// eligible — сүзгі + қол жетімділік: жаппай жіберу мен алдын ала санау бір шартты қолданады.
func eligible(q AudienceQuery) (string, []any) {
	match, matchArgs := matchClause(q)
	reach, reachArgs := reachableClause(q)
	return match + " AND " + reach, append(matchArgs, reachArgs...)
}

const audienceFrom = ` FROM app_installations i JOIN users u ON u.id = i.user_id WHERE `

// LanguageReach — бір тілде хабарлама алатындар.
type LanguageReach struct {
	Users   int `json:"users"`
	Devices int `json:"devices"`
}

// AudiencePreview — алушылар саны (ешнәрсе жіберілмейді).
type AudiencePreview struct {
	MatchedUsers   int                       `json:"matched_users"`   // matching accounts, including those with no installation
	MatchedDevices int                       `json:"matched_devices"` // match the filters, reachable or not
	Devices        int                       `json:"devices"`         // will receive the push
	Users          int                       `json:"users"`           // distinct accounts among Devices
	Android        int                       `json:"android"`
	IOS            int                       `json:"ios"`
	ByLanguage     map[string]LanguageReach  `json:"by_language"`
	ByPlatform     map[string]*PlatformReach `json:"by_platform"`
	Exclusions     map[string]LanguageReach  `json:"exclusions"`
	Records        []AudienceRecipient       `json:"records"`
	EmptyReason    string                    `json:"empty_reason,omitempty"`
	// Unresolved — e-mails from the filter that belong to no account.
	Unresolved []string `json:"unresolved"`
}

// PlatformReach explains a platform's count without changing audience eligibility.
// Matching counts include only accounts/devices selected by the campaign filters,
// just like the overall preview; anonymous installations remain excluded.
type PlatformReach struct {
	MatchedUsers   int                      `json:"matched_users"`
	MatchedDevices int                      `json:"matched_devices"`
	Users          int                      `json:"users"`
	Devices        int                      `json:"devices"`
	Exclusions     map[string]LanguageReach `json:"exclusions"`
}

// AudienceRecipient exposes internal references and a masked fingerprint, never a client installation ID or token.
type AudienceRecipient struct {
	UserID   string `json:"user_id"`
	User     string `json:"user"`
	DeviceID string `json:"device_id"`
	Platform string `json:"platform"`
	Locale   string `json:"locale"`
	Push     string `json:"push"`
}

// PreviewAudience uses one read transaction so totals and the limited sample see the same database snapshot.
func (s *Store) PreviewAudience(ctx context.Context, q AudienceQuery) (AudiencePreview, error) {
	out := AudiencePreview{ByLanguage: map[string]LanguageReach{}, Exclusions: map[string]LanguageReach{},
		ByPlatform: map[string]*PlatformReach{
			domain.PlatformAndroid: {Exclusions: map[string]LanguageReach{}},
			domain.PlatformIOS:     {Exclusions: map[string]LanguageReach{}},
		},
		Records: []AudienceRecipient{}, Unresolved: []string{}}
	android, ios := out.ByPlatform[domain.PlatformAndroid], out.ByPlatform[domain.PlatformIOS]
	for _, l := range domain.Locales {
		out.ByLanguage[l] = LanguageReach{}
	}
	tx, err := s.db.Reader().BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	// LEFT JOIN counts matching accounts which have not registered any device yet.
	matchFrom := ` FROM users u LEFT JOIN app_installations i ON i.user_id = u.id WHERE `
	match, matchArgs := matchClause(q)
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(i.id), COUNT(DISTINCT u.id),
  COUNT(CASE WHEN i.platform = 'android' THEN i.id END),
  COUNT(DISTINCT CASE WHEN i.platform = 'android' THEN u.id END),
  COUNT(CASE WHEN i.platform = 'ios' THEN i.id END),
  COUNT(DISTINCT CASE WHEN i.platform = 'ios' THEN u.id END)`+matchFrom+match, matchArgs...).
		Scan(&out.MatchedDevices, &out.MatchedUsers, &android.MatchedDevices, &android.MatchedUsers,
			&ios.MatchedDevices, &ios.MatchedUsers); err != nil {
		return out, err
	}
	where, args := eligible(q)
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*), COUNT(DISTINCT i.user_id),
  COALESCE(SUM(CASE WHEN i.platform = 'android' THEN 1 ELSE 0 END), 0),
  COALESCE(SUM(CASE WHEN i.platform = 'ios' THEN 1 ELSE 0 END), 0),
  COUNT(DISTINCT CASE WHEN i.platform = 'android' THEN i.user_id END),
  COUNT(DISTINCT CASE WHEN i.platform = 'ios' THEN i.user_id END)`+audienceFrom+where, args...).
		Scan(&out.Devices, &out.Users, &out.Android, &out.IOS, &android.Users, &ios.Users); err != nil {
		return out, err
	}
	android.Devices, ios.Devices = out.Android, out.IOS
	rows, err := tx.QueryContext(ctx, `SELECT language, COUNT(*), COUNT(DISTINCT user_id)
        FROM (SELECT i.user_id, `+campaignLanguage+` AS language`+
		audienceFrom+where+`) GROUP BY language`, args...)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var language string
		var reach LanguageReach
		if err := rows.Scan(&language, &reach.Devices, &reach.Users); err != nil {
			rows.Close()
			return out, err
		}
		out.ByLanguage[language] = reach
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return out, err
	}
	// Each matched device gets its first failed eligibility check. A user with multiple
	// devices may occur in several reason groups; reason counts must not be added as unique users.
	reason := `CASE WHEN i.id IS NULL THEN 'no_devices'`
	var reasonArgs []any
	for _, check := range reachChecks(q) {
		reason += ` WHEN NOT (` + check.clause + `) THEN '` + check.reason + `'`
		reasonArgs = append(reasonArgs, check.args...)
	}
	reason += ` ELSE '' END`
	// Keep the overall distinct-user count separate from the per-platform counts:
	// an account with both iOS and Android must not be counted twice in a reason.
	rows, err = tx.QueryContext(ctx, `WITH excluded AS (
  SELECT `+reason+` AS reason, i.id AS device_id, u.id AS user_id, i.platform`+matchFrom+match+`)
  SELECT reason, '' AS platform, COUNT(device_id), COUNT(DISTINCT user_id)
  FROM excluded WHERE reason <> '' GROUP BY reason
  UNION ALL
  SELECT reason, platform, COUNT(device_id), COUNT(DISTINCT user_id)
  FROM excluded WHERE reason <> '' AND platform IN ('android', 'ios') GROUP BY reason, platform`,
		append(reasonArgs, matchArgs...)...)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var code, platform string
		var reach LanguageReach
		if err := rows.Scan(&code, &platform, &reach.Devices, &reach.Users); err != nil {
			rows.Close()
			return out, err
		}
		if platform == "" {
			out.Exclusions[code] = reach
		} else {
			out.ByPlatform[platform].Exclusions[code] = reach
		}
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return out, err
	}
	rows, err = tx.QueryContext(ctx, `SELECT u.id, COALESCE(NULLIF(u.email, ''), u.phone, ''), i.id,
  i.platform, `+campaignLanguage+`, i.push_provider, COALESCE(i.push_token_hash, '')`+
		audienceFrom+where+` ORDER BY i.last_seen_at DESC, i.id LIMIT 20`, args...)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var rec AudienceRecipient
		var provider, hash, identifier string
		if err := rows.Scan(&rec.UserID, &identifier, &rec.DeviceID, &rec.Platform, &rec.Locale, &provider, &hash); err != nil {
			rows.Close()
			return out, err
		}
		rec.User = traits.MaskIdentifier(identifier)
		rec.Push = domain.TokenFingerprint(provider, hash)
		out.Records = append(out.Records, rec)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return out, err
	}
	if out.Devices == 0 {
		switch {
		case out.MatchedUsers == 0:
			out.EmptyReason = "no_matching_users"
		case out.MatchedDevices == 0:
			out.EmptyReason = "no_devices"
		default:
			out.EmptyReason = "no_eligible_devices"
		}
	}
	return out, tx.Commit()
}

// ResolveAccountEmails — поштадан тіркелгіге (тек кәдімгі тіркелгілер). Табылмағаны бөлек.
func (s *Store) ResolveAccountEmails(ctx context.Context, emails []string) (ids, unresolved []string, err error) {
	if len(emails) == 0 {
		return nil, nil, nil
	}
	args := make([]any, len(emails))
	for i, e := range emails {
		args[i] = e
	}
	rows, err := s.db.Reader().QueryContext(ctx, `
		SELECT id, email FROM users
		WHERE email IN (`+placeholders(len(emails))+`) AND deleted_at IS NULL AND kind = 'account'`, args...)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	found := map[string]bool{}
	for rows.Next() {
		var id, email string
		if err := rows.Scan(&id, &email); err != nil {
			return nil, nil, err
		}
		found[email] = true
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	for _, e := range emails {
		if !found[e] {
			unresolved = append(unresolved, e)
		}
	}
	return ids, unresolved, nil
}

func placeholders(n int) string {
	if n <= 0 {
		return ""
	}
	return strings.TrimSuffix(strings.Repeat("?,", n), ",")
}
