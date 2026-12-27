package backup

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type telegram struct {
	base, fileBase, chatID string
	client                 *http.Client
	partSize               int64
}

func newTelegram(cfg Config) *telegram {
	return &telegram{
		base:     "https://api.telegram.org/bot" + cfg.BotToken + "/",
		fileBase: "https://api.telegram.org/file/bot" + cfg.BotToken + "/",
		chatID:   cfg.ChatID,
		client: &http.Client{
			Timeout:       4 * time.Minute,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		// Leave room below the Bot API's 50 MB upload limit.
		partSize: 49_000_000,
	}
}

func (b *telegram) checkChat(ctx context.Context) error {
	var chat struct {
		ID              int64
		Type, Username  string
		ActiveUsernames []string `json:"active_usernames"`
		LinkedChatID    int64    `json:"linked_chat_id"`
		AutoDelete      int      `json:"message_auto_delete_time"`
	}
	form := url.Values{"chat_id": {b.chatID}}.Encode()
	if err := b.post(ctx, "getChat", "application/x-www-form-urlencoded", int64(len(form)),
		func() io.Reader { return strings.NewReader(form) }, &chat); err != nil {
		return err
	}
	if strconv.FormatInt(chat.ID, 10) != b.chatID || chat.ID >= 0 ||
		(chat.Type != "group" && chat.Type != "supergroup" && chat.Type != "channel") ||
		chat.Username != "" || len(chat.ActiveUsernames) != 0 || chat.LinkedChatID != 0 {
		return errors.New("backup destination must be the configured private group or channel without linked chats")
	}
	if chat.AutoDelete != 0 {
		return errors.New("backup destination has message auto-deletion enabled")
	}
	return nil
}

func (b *telegram) send(ctx context.Context, file io.ReaderAt, name, caption string, size int64) (string, error) {
	var fileID string
	parts := (size + b.partSize - 1) / b.partSize
	for i := int64(0); i < parts; i++ {
		if err := b.checkChat(ctx); err != nil {
			return "", err
		}
		filename, text := name, caption
		if parts > 1 {
			filename += fmt.Sprintf(".part%05d", i+1)
			text += fmt.Sprintf("\nЧасть %d из %d · для восстановления нужны все части", i+1, parts)
		}
		offset := i * b.partSize
		n := min(size-offset, b.partSize)
		var err error
		fileID, err = b.document(ctx, file, offset, n, filename, text)
		if err != nil {
			return "", fmt.Errorf("document %d of %d: %w", i+1, parts, err)
		}
	}
	if parts > 1 {
		return "", nil
	}
	return fileID, nil
}

func (b *telegram) document(ctx context.Context, file io.ReaderAt, offset, size int64, name, caption string) (string, error) {
	// Buffer only the multipart envelope. Each attempt streams the same range
	// from the verified file, including when Telegram asks us to retry.
	var envelope bytes.Buffer
	m := multipart.NewWriter(&envelope)
	for key, value := range map[string]string{"chat_id": b.chatID, "caption": caption, "disable_notification": "true"} {
		if err := m.WriteField(key, value); err != nil {
			return "", err
		}
	}
	if _, err := m.CreateFormFile("document", name); err != nil {
		return "", err
	}
	split := envelope.Len()
	if err := m.Close(); err != nil {
		return "", err
	}
	body := func() io.Reader {
		return io.MultiReader(bytes.NewReader(envelope.Bytes()[:split]),
			io.NewSectionReader(file, offset, size), bytes.NewReader(envelope.Bytes()[split:]))
	}
	var msg struct {
		Chat     struct{ ID int64 }
		Document struct {
			FileID   string `json:"file_id"`
			FileSize int64  `json:"file_size"`
		}
	}
	if err := b.post(ctx, "sendDocument", m.FormDataContentType(), int64(envelope.Len())+size, body, &msg); err != nil {
		return "", err
	}
	if strconv.FormatInt(msg.Chat.ID, 10) != b.chatID || msg.Document.FileID == "" || msg.Document.FileSize != size {
		return "", errors.New("Telegram did not confirm the expected document and destination")
	}
	return msg.Document.FileID, nil
}

// Never expose a request URL (it contains the token), response body or chat data in logs.
func (b *telegram) post(ctx context.Context, method, contentType string, length int64, body func() io.Reader, result any) error {
	for attempt := 1; ; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, b.base+method, body())
		if err != nil {
			return errors.New("cannot construct Telegram request")
		}
		req.Header.Set("Content-Type", contentType)
		req.ContentLength = length
		resp, err := b.client.Do(req)
		delay := time.Duration(attempt) * 3 * time.Second
		if err != nil {
			err = fmt.Errorf("Telegram %s request failed", method)
		} else {
			var reply struct {
				OK         bool
				Result     json.RawMessage
				Parameters struct {
					RetryAfter int `json:"retry_after"`
				}
			}
			decodeErr := json.NewDecoder(io.LimitReader(resp.Body, 128<<10)).Decode(&reply)
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				if decodeErr != nil || !reply.OK || json.Unmarshal(reply.Result, result) != nil {
					return fmt.Errorf("Telegram %s response did not confirm success", method)
				}
				return nil
			}
			err = fmt.Errorf("Telegram %s failed (HTTP %d)", method, resp.StatusCode)
			if resp.StatusCode == http.StatusTooManyRequests {
				delay = max(delay, time.Duration(reply.Parameters.RetryAfter)*time.Second)
			} else if resp.StatusCode < 500 {
				return err
			}
		}
		if attempt >= 3 {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(delay):
		}
	}
}

// verify reads the uploaded file back into a hash without saving another copy.
func (b *telegram) verify(ctx context.Context, id string, size int64, digest []byte) error {
	var file struct {
		Path string `json:"file_path"`
	}
	form := url.Values{"file_id": {id}}.Encode()
	if err := b.post(ctx, "getFile", "application/x-www-form-urlencoded", int64(len(form)),
		func() io.Reader { return strings.NewReader(form) }, &file); err != nil {
		return err
	}
	if file.Path == "" {
		return errors.New("Telegram did not provide a file path")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, b.fileBase+file.Path, nil)
	if err != nil {
		return errors.New("invalid Telegram download request")
	}
	resp, err := b.client.Do(req)
	if err != nil {
		return errors.New("Telegram download failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("Telegram download failed (HTTP %d)", resp.StatusCode)
	}
	hash := sha256.New()
	n, err := io.Copy(hash, io.LimitReader(resp.Body, size+1))
	if err != nil || n != size || !bytes.Equal(hash.Sum(nil), digest) {
		return errors.New("download does not match the verified SQLite snapshot")
	}
	return nil
}
