package adminapi

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/aireply/ai-reply-back-end/internal/middleware"
)

func TestAdminFailureDistinguishesClientCancellation(t *testing.T) {
	dbError := errors.New("database unavailable")
	queryCanceled := fmt.Errorf("read dashboard: %w", context.Canceled)
	for _, tc := range []struct {
		name       string
		requestErr error
		queryErr   error
		status     int
	}{
		{"client disconnect", context.Canceled, queryCanceled, 499},
		{"internal cancellation", nil, queryCanceled, http.StatusInternalServerError},
		{"database failure after disconnect", context.Canceled, dbError, http.StatusInternalServerError},
		{"request deadline", context.DeadlineExceeded, context.DeadlineExceeded, http.StatusInternalServerError},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var logs bytes.Buffer
			log := slog.New(slog.NewJSONHandler(&logs, nil))
			s := &Server{log: log}
			handler := middleware.Chain(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				s.fail(w, r, tc.queryErr)
			}), middleware.RequestID, middleware.Logging(log))
			req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/dashboard", nil)
			req.Header.Set("X-Request-ID", "admin-failure-test")
			if tc.requestErr == context.Canceled {
				ctx, cancel := context.WithCancel(req.Context())
				cancel()
				req = req.WithContext(ctx)
			} else if tc.requestErr == context.DeadlineExceeded {
				ctx, cancel := context.WithDeadline(req.Context(), time.Now().Add(-time.Second))
				defer cancel()
				req = req.WithContext(ctx)
			}

			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != tc.status {
				t.Fatalf("status = %d, want %d", rec.Code, tc.status)
			}
			out := logs.String()
			if !strings.Contains(out, fmt.Sprintf(`"status":%d`, tc.status)) ||
				!strings.Contains(out, `"request_id":"admin-failure-test"`) {
				t.Fatalf("missing access log: %s", out)
			}
			if tc.status == statusClientClosedRequest {
				if rec.Body.Len() != 0 || strings.Contains(out, `"level":"ERROR"`) {
					t.Fatalf("client disconnect emitted an error: response %q, log %s", rec.Body, out)
				}
			} else if !strings.Contains(rec.Body.String(), "INTERNAL_ERROR") ||
				!strings.Contains(out, `"msg":"admin api failed"`) ||
				!strings.Contains(out, `"msg":"api request failed"`) {
				t.Fatalf("missing server error: response %q, log %s", rec.Body, out)
			}
		})
	}
}
