package downloads

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/aireply/ai-reply-back-end/internal/googleauth"
)

// Play reads the monthly installs reports. Daily User Installs is a
// user-level metric, not device installs or a guarantee of first-time users.
// https://support.google.com/googleplay/android-developer/answer/6135870
type Play struct {
	bucket string
	pkg    string
	tokens *googleauth.TokenSource
	client *http.Client
}

var (
	playBucket    = regexp.MustCompile(`^(?:gs://)?(pubsite_prod_(?:rev_)?[0-9]+)(?:/stats(?:/installs)?)?/?$`)
	playPackage   = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*(\.[A-Za-z][A-Za-z0-9_]*)+$`)
	playCountry   = regexp.MustCompile(`^[A-Z]{2}$`)
	errPlayAccess = errors.New("report access denied")
)

func NewPlay(bucket, packageName, clientEmail, privateKey string) (*Play, error) {
	match := playBucket.FindStringSubmatch(strings.TrimSpace(bucket))
	packageName = strings.TrimSpace(packageName)
	if match == nil || !playPackage.MatchString(packageName) {
		return nil, errors.New("play reports: invalid bucket or package name")
	}
	key, err := googleauth.ParseRSAKey(privateKey)
	if err != nil {
		return nil, err
	}
	client := &http.Client{
		Timeout:       15 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	tokens, err := googleauth.New(googleauth.Config{
		ClientEmail: strings.TrimSpace(clientEmail), Key: key,
		Scope: "https://www.googleapis.com/auth/devstorage.read_only", HTTPClient: client,
	})
	if err != nil {
		return nil, err
	}
	return &Play{bucket: match[1], pkg: packageName, tokens: tokens, client: client}, nil
}

// Fetch uses UTC dates as labels for the store's reporting days (Pacific
// time). A missing report or row is unknown, distinct from a reported zero.
func (p *Play) Fetch(ctx context.Context, from, through time.Time) (map[string]int64, error) {
	from, through = from.UTC().Truncate(24*time.Hour), through.UTC().Truncate(24*time.Hour)
	if from.IsZero() || from.After(through) {
		return nil, errors.New("play reports: invalid date range")
	}
	token, err := p.tokens.Token(ctx)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("play reports: authentication failed")
	}
	out := make(map[string]int64)
	first, last := from.Format(time.DateOnly), through.Format(time.DateOnly)
	var failure error
	// Start with the newest month so a slow backfill doesn't block recent data.
	firstMonth := from.AddDate(0, 0, 1-from.Day())
	lastMonth := through.AddDate(0, 0, 1-through.Day())
	for month := lastMonth; !month.Before(firstMonth); month = month.AddDate(0, -1, 0) {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		rows, err := p.month(ctx, token, month, "overview")
		if err == nil && rows == nil {
			// Some buckets only expose breakdowns. Use a single dimension
			// for the entire month, never add a breakdown to an overview.
			rows, err = p.month(ctx, token, month, "country")
		}
		if err != nil {
			if ctx.Err() != nil {
				return out, ctx.Err()
			}
			failure = fmt.Errorf("play reports: %s: %w", month.Format("2006-01"), err)
			if errors.Is(err, errPlayAccess) {
				break
			}
			continue
		}
		for day, installs := range rows {
			if day >= first && day <= last {
				out[day] = installs
			}
		}
	}
	return out, failure
}

func (p *Play) month(ctx context.Context, token string, month time.Time, dimension string) (map[string]int64, error) {
	object := "stats/installs/installs_" + p.pkg + "_" + month.Format("200601") + "_" + dimension + ".csv"
	endpoint := "https://storage.googleapis.com/storage/v1/b/" + p.bucket + "/o/" + url.PathEscape(object) + "?alt=media"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, errors.New("invalid request")
	}
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := p.client.Do(req)
	if err != nil {
		return nil, errors.New("download failed")
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotFound {
		// Play may take several days to publish the first file of a month.
		return nil, nil
	}
	if res.StatusCode == http.StatusUnauthorized {
		p.tokens.Forget()
	}
	if res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden {
		return nil, fmt.Errorf("%w (HTTP %d)", errPlayAccess, res.StatusCode)
	}
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download returned HTTP %d", res.StatusCode)
	}
	limit := 256 << 10 // The overview has at most 31 daily rows.
	if dimension == "country" {
		limit = 4 << 20
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, int64(limit)+1))
	if err != nil || len(raw) > limit {
		return nil, errors.New("could not read monthly report")
	}
	return parsePlayInstalls(raw, p.pkg, month, dimension == "country")
}

func parsePlayInstalls(raw []byte, pkg string, month time.Time, byCountry bool) (map[string]int64, error) {
	data, err := playCSV(raw)
	if err != nil {
		return nil, err
	}
	reader := csv.NewReader(bytes.NewReader(data))
	header, err := reader.Read()
	if err != nil {
		return nil, errors.New("invalid CSV header")
	}
	fields := make(map[string]int, len(header))
	for i, name := range header {
		name = strings.ToLower(strings.TrimSpace(name))
		if _, duplicate := fields[name]; duplicate {
			return nil, errors.New("duplicate CSV column")
		}
		fields[name] = i
	}
	date, hasDate := fields["date"]
	name, hasName := fields["package name"]
	count, hasCount := fields["daily user installs"]
	country, hasCountry := fields["country"]
	if !hasDate || !hasName || !hasCount || byCountry != hasCountry {
		return nil, errors.New("missing required CSV columns")
	}

	days := make(map[string]int64)
	seen := make(map[string]bool)
	for {
		row, err := reader.Read()
		if err == io.EOF {
			return days, nil
		}
		if err != nil || strings.TrimSpace(row[name]) != pkg {
			return nil, errors.New("invalid CSV row or package")
		}
		day := strings.TrimSpace(row[date])
		d, err := time.Parse(time.DateOnly, day)
		if err != nil || d.Year() != month.Year() || d.Month() != month.Month() {
			return nil, errors.New("invalid report date")
		}
		key := day
		if byCountry {
			code := strings.ToUpper(strings.TrimSpace(row[country]))
			if !playCountry.MatchString(code) {
				return nil, errors.New("invalid country breakdown")
			}
			key += code
		}
		n, err := strconv.ParseUint(strings.TrimSpace(row[count]), 10, 32)
		if err != nil || seen[key] {
			return nil, errors.New("invalid or duplicate daily user installs")
		}
		seen[key] = true
		days[day] += int64(n)
	}
}

// GCS exports use UTF-16. Also accept UTF-8, with or without a BOM.
func playCSV(raw []byte) ([]byte, error) {
	var order binary.ByteOrder
	switch {
	case bytes.HasPrefix(raw, []byte{0xff, 0xfe}):
		order, raw = binary.LittleEndian, raw[2:]
	case bytes.HasPrefix(raw, []byte{0xfe, 0xff}):
		order, raw = binary.BigEndian, raw[2:]
	case len(raw) >= 2 && raw[1] == 0:
		order = binary.LittleEndian
	case len(raw) >= 2 && raw[0] == 0:
		order = binary.BigEndian
	default:
		if !utf8.Valid(raw) {
			return nil, errors.New("invalid UTF-8")
		}
		return bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf")), nil
	}
	if len(raw)%2 != 0 {
		return nil, errors.New("truncated UTF-16")
	}
	units := make([]uint16, len(raw)/2)
	for i := range units {
		units[i] = order.Uint16(raw[2*i:])
	}
	return []byte(string(utf16.Decode(units))), nil
}
