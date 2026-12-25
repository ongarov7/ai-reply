package domain

import "strings"

// ValidNotificationButton binds the displayed action to the notification's
// one destination. ValidateLink separately enforces the environment, allowed
// routes and query. A button never supplies a second URL or triggers a purchase.
func ValidNotificationButton(button, link string) bool {
	switch button {
	case "":
		return true
	case "open", "details":
		return link != ""
	case "pro", "subscribe":
		return link == "aireply://purchase"
	case "rules":
		path, _, _ := strings.Cut(link, "?")
		return path == "https://ai-reply.kz/giveaway" || path == "https://ai-reply.kz/sandbox/giveaway"
	default:
		return false
	}
}
