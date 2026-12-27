package backup

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

const (
	testBackupChat      = "-123456"
	testBackupToken     = "123456:fake-secret-for-telegram-backup-tests"
	privateChatResponse = `{"ok":true,"result":{"id":-123456,"type":"group"}}`
)

func localBot(t *testing.T, handler http.HandlerFunc) *telegram {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	bot := newTelegram(Config{BotToken: testBackupToken, ChatID: testBackupChat})
	bot.base = server.URL + "/"
	bot.fileBase = server.URL + "/download/"
	return bot
}

func TestTelegramRefusesUnsafeDestinationsBeforeUpload(t *testing.T) {
	for _, tc := range []struct{ name, result string }{
		{"wrong group", `{"id":-123457,"type":"group"}`},
		{"private user", `{"id":-123456,"type":"private"}`},
		{"public channel", `{"id":-123456,"type":"channel","username":"public"}`},
		{"public supergroup", `{"id":-123456,"type":"supergroup","active_usernames":["public"]}`},
		{"linked channel", `{"id":-123456,"type":"channel","linked_chat_id":-777777}`},
		{"auto-deletion", `{"id":-123456,"type":"group","message_auto_delete_time":86400}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bot := localBot(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/getChat" {
					t.Errorf("attempted upload to unsafe destination: %s", r.URL.Path)
					w.WriteHeader(http.StatusForbidden)
					return
				}
				fmt.Fprintf(w, `{"ok":true,"result":%s}`, tc.result)
			})
			if _, err := bot.send(t.Context(), strings.NewReader("db"), "copy.db", "test", 2); err == nil {
				t.Fatal("accepted unsafe chat")
			}
		})
	}
}

func TestTelegramRequiresDocumentConfirmation(t *testing.T) {
	for _, tc := range []struct {
		name string
		code int
		body string
	}{
		{"redirect", 302, "private-response"},
		{"temporary redirect", 307, "private-response"},
		{"forbidden", 403, "private-response"},
		{"bot error", 200, `{"ok":false,"description":"private-response"}`},
		{"invalid JSON", 200, "private-response"},
		{"missing document", 200, `{"ok":true,"result":{"chat":{"id":-123456}}}`},
		{"wrong recipient", 200, `{"ok":true,"result":{"chat":{"id":-777777},"document":{"file_id":"private-response","file_size":2}}}`},
		{"wrong size", 200, `{"ok":true,"result":{"chat":{"id":-123456},"document":{"file_id":"private-response","file_size":1}}}`},
		{"missing file ID", 200, `{"ok":true,"result":{"chat":{"id":-123456},"document":{"file_size":2}}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bot := localBot(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/getChat":
					io.WriteString(w, privateChatResponse)
				case "/sendDocument":
					w.Header().Set("Location", "/unexpected")
					w.WriteHeader(tc.code)
					io.WriteString(w, tc.body)
				default:
					t.Error("unexpected request after Telegram redirect")
					w.WriteHeader(http.StatusForbidden)
				}
			})
			_, err := bot.send(t.Context(), strings.NewReader("db"), "copy.db", "test", 2)
			if err == nil || !strings.Contains(err.Error(), "document 1 of 1") {
				t.Fatalf("expected document rejection, got %v", err)
			}
			for _, value := range []string{"private-response", testBackupToken, testBackupChat} {
				if strings.Contains(err.Error(), value) {
					t.Fatal("Telegram error exposed sensitive details")
				}
			}
		})
	}
}

func TestTelegramRedactsURLOnRequestFailure(t *testing.T) {
	bot := newTelegram(Config{BotToken: testBackupToken, ChatID: testBackupChat})
	// The invalid escape forces request construction to fail before any network I/O.
	bot.base = "http://127.0.0.1/%invalid/" + testBackupToken + "/"
	if err := bot.checkChat(t.Context()); err == nil || strings.Contains(err.Error(), testBackupToken) {
		t.Fatal("request error was not redacted")
	}
}

func TestTelegramMultipartRestoresExactBytes(t *testing.T) {
	data := []byte("SQLite format 3\x00\x00\xff\r\n")
	for _, size := range []int64{7, 10, int64(len(data))} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			parts := (int64(len(data)) + size - 1) / size
			var mu sync.Mutex
			var received bytes.Buffer
			var checks, uploads int64
			bot := localBot(t, func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				defer mu.Unlock()
				if r.Method != http.MethodPost || r.FormValue("chat_id") != testBackupChat {
					t.Error("wrong Telegram method or destination")
				}
				switch r.URL.Path {
				case "/getChat":
					checks++
					io.WriteString(w, privateChatResponse)
				case "/sendDocument":
					uploads++
					if checks != uploads {
						t.Error("missing privacy check before upload")
					}
					f, header, err := r.FormFile("document")
					if err != nil {
						t.Error(err)
						w.WriteHeader(http.StatusBadRequest)
						return
					}
					defer f.Close()
					wantName, wantCaption := "copy.db", "test"
					if parts > 1 {
						wantName += fmt.Sprintf(".part%05d", uploads)
						wantCaption += fmt.Sprintf("\nЧасть %d из %d", uploads, parts)
					}
					if header.Filename != wantName || !strings.HasPrefix(r.FormValue("caption"), wantCaption) || r.FormValue("disable_notification") != "true" {
						t.Error("incorrect Telegram document metadata")
					}
					n, err := io.Copy(&received, f)
					if err != nil || n > size || n == 0 {
						t.Errorf("invalid part size %d or read error: %v", n, err)
					}
					fmt.Fprintf(w, `{"ok":true,"result":{"chat":{"id":-123456},"document":{"file_id":"fixture","file_size":%d}}}`, n)
				default:
					t.Error("unexpected Telegram method")
					w.WriteHeader(http.StatusNotFound)
				}
			})
			bot.partSize = size
			if _, err := bot.send(t.Context(), bytes.NewReader(data), "copy.db", "test", int64(len(data))); err != nil {
				t.Fatal(err)
			}
			mu.Lock()
			defer mu.Unlock()
			if uploads != parts || !bytes.Equal(received.Bytes(), data) {
				t.Fatalf("cannot restore %d bytes from %d of %d parts", len(data), uploads, parts)
			}
		})
	}
}

func TestTelegramRetriesTheSameDocumentAfterRateLimit(t *testing.T) {
	var mu sync.Mutex
	var uploads int
	bot := localBot(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/getChat" {
			io.WriteString(w, privateChatResponse)
			return
		}
		f, _, err := r.FormFile("document")
		if err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		defer f.Close()
		raw, err := io.ReadAll(f)
		if err != nil || string(raw) != "snapshot" {
			t.Error("attempt did not contain the whole document")
		}
		mu.Lock()
		defer mu.Unlock()
		uploads++
		if uploads == 1 {
			w.WriteHeader(http.StatusTooManyRequests)
			io.WriteString(w, `{"ok":false,"parameters":{"retry_after":1}}`)
			return
		}
		io.WriteString(w, `{"ok":true,"result":{"chat":{"id":-123456},"document":{"file_id":"resent","file_size":8}}}`)
	})
	id, err := bot.send(t.Context(), strings.NewReader("snapshot"), "db.sqlite3", "test", 8)
	mu.Lock()
	defer mu.Unlock()
	if err != nil || id != "resent" || uploads != 2 {
		t.Fatalf("attempts %d: %v", uploads, err)
	}
}
