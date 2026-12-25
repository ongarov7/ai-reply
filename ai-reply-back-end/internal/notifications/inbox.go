package notifications

import (
	"context"
	"encoding/base64"
	"strings"

	"github.com/aireply/ai-reply-back-end/internal/domain"
)

// A removed destination, including an old URL which is no longer allowed,
// leaves a readable message without an action.
func (s *Service) filterInboxLink(item *domain.InboxItem) {
	if item.Link == nil {
		item.Button = ""
		return
	}
	link, err := s.validateLink(*item.Link)
	if err != nil || link == "" {
		item.Link = nil
		item.Button = ""
		return
	}
	item.Link = &link
	if !domain.ValidNotificationButton(item.Button, link) {
		item.Button = ""
	}
}

func (s *Service) Inbox(ctx context.Context, userID, cursor string, limit int) (domain.InboxPage, error) {
	var page domain.InboxPage
	if limit < 1 || limit > 100 {
		return page, domain.InvalidField("limit", "1-100")
	}
	before := ""
	if cursor != "" {
		if len(cursor) > 128 {
			return page, domain.InvalidField("cursor", "invalid")
		}
		raw, err := base64.RawURLEncoding.Strict().DecodeString(cursor)
		if err != nil || len(raw) < 2 || raw[0] != 1 || strings.ContainsAny(cursor, "\r\n") {
			return page, domain.InvalidField("cursor", "invalid")
		}
		before = string(raw[1:])
	}
	items, count, err := s.repo.Inbox(ctx, userID, before, limit+1)
	if err != nil {
		return page, err
	}
	if len(items) > limit {
		next := base64.RawURLEncoding.EncodeToString([]byte("\x01" + items[limit-1].ID))
		page.NextCursor = &next
		items = items[:limit]
	}
	for index := range items {
		s.filterInboxLink(&items[index])
	}
	page.Items, page.UnreadCount = items, count
	return page, nil
}

func (s *Service) InboxItem(ctx context.Context, userID, id string) (domain.InboxItem, error) {
	item, err := s.repo.InboxItem(ctx, userID, id)
	if err == nil {
		s.filterInboxLink(&item)
	}
	return item, err
}

func (s *Service) ReadInbox(ctx context.Context, userID, id string, through bool) (int, error) {
	if through && strings.TrimSpace(id) == "" {
		return 0, domain.InvalidField("through_id", "required")
	}
	return s.repo.ReadInbox(ctx, userID, id, through, s.clock.Now())
}
