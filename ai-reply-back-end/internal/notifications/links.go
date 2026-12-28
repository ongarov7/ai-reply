package notifications

import (
	"net/url"
	"regexp"
	"strings"

	"github.com/aireply/ai-reply-back-end/internal/domain"
)

const informationHost = "ai-reply.kz"

var informationPath = regexp.MustCompile(`^(/sandbox)?/(app|offer|terms|privacy|support|account/delete|giveaway)$`)

// ValidateLink is deliberately a closed grammar. Match the raw authority,
// path and query too: URL decoders can disagree on escapes and empty fields.
func ValidateLink(raw string, hosts []string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	invalid := domain.InvalidField("link", "use a supported screen or an information page")
	if len(raw) > MaxLinkLength || strings.IndexFunc(raw, func(r rune) bool { return r < 33 || r > 126 }) >= 0 || strings.ContainsAny(raw, "%#\\") {
		return "", invalid
	}
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.ForceQuery || u.Opaque != "" || u.RawPath != "" {
		return "", invalid
	}
	switch strings.ToLower(u.Scheme) {
	case "aireply":
		screen := strings.ToLower(u.Host)
		if oneOf(screen, domain.LinkScreens) && (u.Path == "" || u.Path == "/") && u.RawQuery == "" {
			return "aireply://" + screen, nil
		}
	case "https":
		if !strings.EqualFold(u.Host, informationHost) || !informationPath.MatchString(u.Path) ||
			!oneOf(u.RawQuery, []string{"", "lang=ru", "lang=kk", "lang=en", "lang=uz"}) {
			return "", invalid
		}
		for _, allowed := range hosts {
			if strings.EqualFold(strings.TrimSpace(allowed), informationHost) {
				u.Scheme, u.Host = "https", informationHost
				return u.String(), nil
			}
		}
	}
	return "", invalid
}

func (s *Service) validateLink(raw string) (string, error) {
	link, err := ValidateLink(raw, s.cfg.LinkHosts)
	if err == nil && strings.HasPrefix(link, "https://") && s.sandbox != strings.HasPrefix(link, "https://"+informationHost+"/sandbox/") {
		return "", domain.InvalidField("link", "wrong environment")
	}
	return link, err
}

// A giveaway destination, rules button or banner requires the additional
// consent even when the editor did not select the giveaway audience.
func giveawayContent(c domain.Campaign) bool {
	return strings.Contains(c.Link, "/giveaway") || c.Data["button"] == "rules" || c.Data["marketing_image"] != ""
}

// Recheck persisted drafts, schedules and queues from older admin clients.
// Only server-authored reminder templates may bypass marketing opt-in.
func (s *Service) checkStoredCampaign(c domain.Campaign) error {
	if _, err := s.validateLink(c.Link); err != nil {
		return err
	}
	if !domain.ValidNotificationButton(c.Data["button"], c.Link) {
		return domain.InvalidField("button", "incompatible with destination")
	}
	if _, ok := c.Data["conversation_id"]; ok {
		return domain.InvalidField("data.conversation_id", "reserved for support replies")
	}
	if domain.IsReminderType(c.NotificationType) && c.Category == domain.CategorySystem &&
		!c.Audience.Giveaway && c.Link == ReminderLink(c.NotificationType) && len(c.Data) == 0 {
		return nil
	}
	if c.Category != domain.CategoryMarketing || c.NotificationType != domain.TypeCampaign {
		return domain.InvalidField("category", "custom campaigns require marketing consent")
	}
	if !c.Audience.Giveaway && giveawayContent(c) {
		return domain.InvalidField("audience.giveaway", "giveaway consent required")
	}
	return nil
}
