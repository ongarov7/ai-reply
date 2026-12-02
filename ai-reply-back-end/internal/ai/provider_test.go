package ai

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/aireply/ai-reply-back-end/config"
	"github.com/aireply/ai-reply-back-end/internal/domain"
)

// fakeResponses — Responses API-дің бір жауабы; келген сұраныс денесін сақтайды.
func fakeResponses(t *testing.T, reply string) (*httptest.Server, map[string]any) {
	t.Helper()
	got := map[string]any{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		clear(got)
		if err := json.Unmarshal(body, &got); err != nil {
			t.Errorf("request body: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, reply)
	}))
	t.Cleanup(server.Close)
	return server, got
}

func openAIFor(server *httptest.Server, temperature *float64) *OpenAI {
	return NewOpenAI(config.OpenAI{APIKey: "sk-test", Model: "test-model", BaseURL: server.URL,
		MaxOutputTokens: 180, Timeout: 5 * time.Second, Temperature: temperature})
}

const completeReply = `{"model":"test-model","status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"Да, смогу."}]}],"usage":{"input_tokens":10,"output_tokens":3}}`

func TestOpenAITemperatureIsOptional(t *testing.T) {
	server, got := fakeResponses(t, completeReply)
	warm := 0.7
	if _, err := openAIFor(server, &warm).Generate(context.Background(), Prompt{Developer: "d", User: "u"}); err != nil {
		t.Fatal(err)
	}
	if got["temperature"] != 0.7 || got["store"] != false {
		t.Fatalf("payload = %v", got)
	}

	if _, err := openAIFor(server, nil).Generate(context.Background(), Prompt{Developer: "d", User: "u"}); err != nil {
		t.Fatal(err)
	}
	if _, present := got["temperature"]; present {
		t.Fatalf("temperature must be omitted for models that reject it: %v", got)
	}
}

func TestOpenAILunaReasoningForShortWriting(t *testing.T) {
	tests := []struct {
		name      string
		model     string
		version   string
		reasoning bool
	}{
		{"reply", "gpt-6-luna", PromptVersionReply, true},
		{"reply with context", "gpt-6-luna", PromptVersionReply + PromptSuffixAccountContext + "+mac_context_v1", true},
		{"compose", "gpt-6-luna", PromptVersionCompose, true},
		{"polish", "gpt-6-luna", PromptVersionPolish, true},
		{"screenshot text", "gpt-6-luna", PromptVersionScreenshot, false},
		{"screenshot image", "gpt-6-luna", PromptVersionScreenshotImage, false},
		{"repair", "gpt-6-luna", PromptVersionRepair, false},
		{"other model", "gpt-4o-mini", PromptVersionReply, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server, got := fakeResponses(t, completeReply)
			client := openAIFor(server, nil)
			client.cfg.Model = tt.model
			if _, err := client.Generate(context.Background(), Prompt{Developer: "d", User: "u", Version: tt.version, MaxOutputTokens: 160}); err != nil {
				t.Fatal(err)
			}
			raw, present := got["reasoning"]
			if present != tt.reasoning {
				t.Fatalf("reasoning present = %v, want %v", present, tt.reasoning)
			}
			if tt.reasoning {
				if args, ok := raw.(map[string]any); !ok || args["effort"] != "none" {
					t.Fatalf("reasoning = %#v, want effort none", raw)
				}
			}
			if got["max_output_tokens"] != float64(160) {
				t.Fatalf("max_output_tokens = %v, want 160", got["max_output_tokens"])
			}
		})
	}
}

func TestOpenAITrimsAnIncompleteReply(t *testing.T) {
	server, _ := fakeResponses(t, `{"model":"test-model","status":"incomplete","output":[{"type":"message","content":[{"type":"output_text","text":"Спасибо за вопрос! Доставка занимает два дня. Если нужно, могу уточнить у кур"}]}],"usage":{"input_tokens":10,"output_tokens":20}}`)
	completion, err := openAIFor(server, nil).Generate(context.Background(), Prompt{Developer: "d", User: "u"})
	if err != nil {
		t.Fatal(err)
	}
	if !completion.Truncated || completion.Text != "Спасибо за вопрос! Доставка занимает два дня." {
		t.Fatalf("completion = %+v", completion)
	}

	whole, _ := fakeResponses(t, completeReply)
	if c, _ := openAIFor(whole, nil).Generate(context.Background(), Prompt{Developer: "d", User: "u"}); c.Truncated || c.Text != "Да, смогу." {
		t.Fatalf("a complete reply is left alone: %+v", c)
	}
}

func TestOpenAIClassifiesEmptyRepliesAndPreservesUsage(t *testing.T) {
	tests := []struct {
		name      string
		fields    string
		reason    emptyCompletionReason
		truncated bool
	}{
		{"blank text", `"status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":" \n\t "}]}]`, emptyReasonNoText, false},
		{"reasoning exhausted the budget", `"status":"incomplete","incomplete_details":{"reason":"max_output_tokens"},"output":[{"type":"reasoning"}]`, emptyReasonMaxOutputTokens, true},
		{"content filter", `"status":"incomplete","incomplete_details":{"reason":"content_filter"},"output":[]`, emptyReasonContentFilter, true},
		{"refusal", `"status":"completed","output":[{"type":"message","content":[{"type":"refusal","refusal":"private provider message"}]}]`, emptyReasonRefusal, false},
		{"unknown reason", `"status":"incomplete","incomplete_details":{"reason":"private provider message"}`, emptyReasonNoText, true},
	}
	const usage = `"model":"reported-model","usage":{"input_tokens":17,"output_tokens":8,"input_tokens_details":{"cached_tokens":2},"output_tokens_details":{"reasoning_tokens":7}}`
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server, _ := fakeResponses(t, `{`+tt.fields+`,`+usage+`}`)
			completion, err := openAIFor(server, nil).Generate(context.Background(), Prompt{Developer: "d", User: "u"})
			var empty *emptyCompletionError
			if !errors.Is(err, domain.ErrEmptyCompletion) || !errors.As(err, &empty) || empty.reason != tt.reason {
				t.Fatalf("error = %v, want empty reason %s", err, tt.reason)
			}
			if want := "empty completion: " + string(tt.reason); err.Error() != want {
				t.Fatalf("error = %q, want %q", err, want)
			}
			if completion.Text != "" || completion.Model != "reported-model" || completion.Truncated != tt.truncated ||
				completion.InputTokens != 17 || completion.OutputTokens != 8 || completion.CachedTokens != 2 || completion.ReasoningTokens != 7 {
				t.Fatalf("completion = %+v", completion)
			}
		})
	}
}
