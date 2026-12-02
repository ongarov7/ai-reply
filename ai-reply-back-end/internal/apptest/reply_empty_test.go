package apptest

import (
	"context"
	"net/http"
	"testing"

	"github.com/aireply/ai-reply-back-end/internal/ai"
	"github.com/aireply/ai-reply-back-end/internal/domain"
)

func TestReplyEmptyProviderResponseRetryAccounting(t *testing.T) {
	for _, tc := range []struct {
		name        string
		reply       string
		providerErr error
		status      int
		used        int
		eventStatus string
		errorCode   string
	}{
		{"successful retry", "Иә, бүгін келемін!", nil, http.StatusOK, 1, "success", ""},
		{"empty retry", "", domain.ErrEmptyCompletion, http.StatusBadGateway, 0, "error", "AI_EMPTY_RESPONSE"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			session := h.signIn("empty-reply@example.com")
			h.provider.generations = []fakeGeneration{
				{ai.Completion{Model: "test-model", InputTokens: 10, OutputTokens: 3}, domain.ErrEmptyCompletion},
				{ai.Completion{Model: "test-model", Text: tc.reply, InputTokens: 15, OutputTokens: 8}, tc.providerErr},
			}

			res := h.generate(session.access, "Сәлем! Бүгін келесің бе?")
			if res.status != tc.status || res.str("reply") != tc.reply || res.errorCode() != tc.errorCode || h.provider.calls != 2 {
				t.Fatalf("reply: status %d, body %s, provider calls %d", res.status, res.raw, h.provider.calls)
			}
			var used, in, out int
			err := h.db.Reader().QueryRow(`SELECT used, input_tokens, output_tokens FROM usage_daily WHERE user_id = ?`, session.userID).Scan(&used, &in, &out)
			if err != nil || used != tc.used || in != 25 || out != 11 {
				t.Fatalf("daily usage: used=%d, input=%d, output=%d, err=%v", used, in, out, err)
			}
			events, err := h.store.UserEvents(context.Background(), session.userID, 10)
			if err != nil || len(events) != 1 {
				t.Fatalf("expected one event, got %+v, err=%v", events, err)
			}
			event := events[0]
			if event.Status != tc.eventStatus || event.ErrorCode != tc.errorCode || event.InputTokens != 25 || event.OutputTokens != 11 {
				t.Fatalf("unexpected usage event: %+v", event)
			}
		})
	}
}
