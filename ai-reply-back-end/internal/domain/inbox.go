package domain

import "time"

// InboxItem contains only the public, recipient-specific snapshot. Internal
// source IDs, params, device addresses and delivery metadata are never exposed.
type InboxItem struct {
	ID        string     `json:"id"`
	Title     string     `json:"title"`
	Body      string     `json:"body"`
	Category  string     `json:"category"`
	Type      string     `json:"type"`
	Link      *string    `json:"link"`
	Button    string     `json:"button,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
	ReadAt    *time.Time `json:"read_at"`
}

type InboxPage struct {
	Items       []InboxItem `json:"items"`
	NextCursor  *string     `json:"next_cursor"`
	UnreadCount int         `json:"unread_count"`
}
