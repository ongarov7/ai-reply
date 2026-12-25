// Package marketing stores website copy separately from notification campaigns.
// Only a published page is public. Uploaded media have opaque, immutable URLs.
package marketing

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/aireply/ai-reply-back-end/internal/database"
	"github.com/aireply/ai-reply-back-end/internal/domain"
	"github.com/aireply/ai-reply-back-end/internal/traits"
)

type Service struct{ db *database.DB }

func New(db *database.DB) *Service { return &Service{db: db} }

const DefaultImage = "/static/giveaway.jpg"

type Page struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	ButtonText  string `json:"button_text"`
	ImageURL    string `json:"image_url"`
	VideoURL    string `json:"video_url"`
	Published   bool   `json:"published"`
	Revision    int    `json:"revision"`
}

func (s *Service) Page(ctx context.Context) (Page, error) {
	var p Page
	err := s.db.Reader().QueryRowContext(ctx, `SELECT title,description,button_text,image_url,video_url,published,revision FROM marketing_page WHERE id=1`).Scan(&p.Title, &p.Description, &p.ButtonText, &p.ImageURL, &p.VideoURL, &p.Published, &p.Revision)
	if errors.Is(err, sql.ErrNoRows) {
		return Page{Title: "Дарим 1 000 000 ₸ пользователям Reply AI Pro", Description: "Каждую неделю определяем обладателя денежного подарка в размере 100 000 ₸.", ButtonText: "Установить Reply AI", ImageURL: DefaultImage}, nil
	}
	return p, err
}

func (s *Service) Save(ctx context.Context, p Page) error {
	p.Title, p.Description, p.ButtonText = strings.TrimSpace(p.Title), strings.TrimSpace(p.Description), strings.TrimSpace(p.ButtonText)
	if p.Title == "" || p.Description == "" || p.ButtonText == "" || utf8.RuneCountInString(p.Title) > 120 || utf8.RuneCountInString(p.Description) > 500 || utf8.RuneCountInString(p.ButtonText) > 40 {
		return domain.InvalidField("page", "text")
	}
	return s.db.Tx(ctx, func(tx *sql.Tx) error {
		var revision int
		if err := tx.QueryRowContext(ctx, "SELECT COALESCE(MAX(revision),0) FROM marketing_page").Scan(&revision); err != nil {
			return err
		}
		if revision != p.Revision {
			return domain.ErrConflict
		}
		for _, media := range []struct{ url, kind string }{{p.ImageURL, "image/"}, {p.VideoURL, "video/"}} {
			if media.kind == "image/" && media.url == DefaultImage || media.kind == "video/" && media.url == "" {
				continue
			}
			var mime string
			err := tx.QueryRowContext(ctx, "SELECT mime FROM marketing_media WHERE path=?", media.url).Scan(&mime)
			if errors.Is(err, sql.ErrNoRows) || err == nil && !strings.HasPrefix(mime, media.kind) {
				return domain.InvalidField("media", "invalid")
			}
			if err != nil {
				return err
			}
		}
		_, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO marketing_page(id,title,description,button_text,image_url,video_url,published,revision) VALUES(1,?,?,?,?,?,?,?)`, p.Title, p.Description, p.ButtonText, p.ImageURL, p.VideoURL, p.Published, revision+1)
		return err
	})
}

const MaxUpload = 12 << 20

func (s *Service) Upload(ctx context.Context, creator string, data []byte) (string, error) {
	mime := http.DetectContentType(data)
	ext := map[string]string{"image/png": ".png", "image/jpeg": ".jpg", "video/mp4": ".mp4"}[mime]
	if ext == "" || len(data) > MaxUpload {
		return "", domain.InvalidField("media", "format")
	}
	if mime != "video/mp4" {
		cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
		if err != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 8192 || cfg.Height > 8192 || cfg.Width*cfg.Height > 20000000 || len(data) > 5<<20 {
			return "", domain.InvalidField("media", "size")
		}
		if _, _, err = image.Decode(bytes.NewReader(data)); err != nil {
			return "", domain.InvalidField("media", "format")
		}
	}
	path := "/marketing/media/" + traits.RandomToken(16) + ext
	err := s.db.Tx(ctx, func(tx *sql.Tx) error {
		// Expire abandoned editor uploads. Keep the current page assets even when paused.
		_, err := tx.ExecContext(ctx, `DELETE FROM marketing_media WHERE created_at<? AND path NOT IN (SELECT image_url FROM marketing_page UNION SELECT video_url FROM marketing_page)`, time.Now().Add(-24*time.Hour).UnixMilli())
		if err != nil {
			return err
		}
		var size int64
		if err = tx.QueryRowContext(ctx, "SELECT COALESCE(SUM(length(content)),0) FROM marketing_media").Scan(&size); err != nil {
			return err
		}
		if size+int64(len(data)) > 100<<20 {
			return domain.ErrRateLimited
		}
		_, err = tx.ExecContext(ctx, "INSERT INTO marketing_media VALUES(?,?,?,?,?)", path, mime, data, time.Now().UnixMilli(), creator)
		return err
	})
	return path, err
}

func (s *Service) Media(ctx context.Context, path string, private bool) ([]byte, string, error) {
	var data []byte
	var mime string
	err := s.db.Reader().QueryRowContext(ctx, `SELECT content,mime FROM marketing_media WHERE path=? AND (? OR EXISTS (SELECT 1 FROM marketing_page WHERE published=1 AND (image_url=path OR video_url=path)))`, path, private).Scan(&data, &mime)
	return data, mime, err
}
