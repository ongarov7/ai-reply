package downloads

import (
	"bufio"
	"compress/gzip"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Apple reads daily Summary Sales reports with a dedicated App Store Connect
// team key (Sales and Reports). The vendor-wide report never leaves this reader.
// https://developer.apple.com/documentation/appstoreconnectapi/get-v1-salesreports
type Apple struct {
	issuerID, keyID, vendor, appID string
	key                            *ecdsa.PrivateKey
	client                         *http.Client
}

func NewApple(issuerID, keyID, privateKey, vendorNumber, appID string) (*Apple, error) {
	issuerID, keyID = strings.TrimSpace(issuerID), strings.TrimSpace(keyID)
	vendorNumber, appID = strings.TrimSpace(vendorNumber), strings.TrimSpace(appID)
	vendor, vendorErr := strconv.ParseUint(vendorNumber, 10, 64)
	id, idErr := strconv.ParseUint(appID, 10, 64)
	if issuerID == "" || keyID == "" || vendorErr != nil || vendor == 0 || idErr != nil || id == 0 {
		return nil, errors.New("app store: issuer ID, key ID, vendor number and numeric Apple ID required")
	}
	block, _ := pem.Decode([]byte(strings.ReplaceAll(strings.TrimSpace(privateKey), `\n`, "\n")))
	if block == nil {
		return nil, errors.New("app store: missing or invalid .p8 key")
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	key, ok := parsed.(*ecdsa.PrivateKey)
	if err != nil || !ok || key.Curve != elliptic.P256() {
		return nil, errors.New("app store: expected a P-256 App Store Connect key")
	}
	return &Apple{
		issuerID: issuerID, keyID: keyID, key: key, vendor: vendorNumber, appID: appID,
		client: &http.Client{
			Timeout:       15 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

func (a *Apple) token(now time.Time, uri string) (string, error) {
	header, _ := json.Marshal(map[string]string{"alg": "ES256", "typ": "JWT", "kid": a.keyID})
	claims, _ := json.Marshal(map[string]any{
		"iss": a.issuerID, "aud": "appstoreconnect-v1", "iat": now.Unix(),
		"exp": now.Add(10 * time.Minute).Unix(), "scope": []string{"GET " + uri},
	})
	encode := base64.RawURLEncoding.EncodeToString
	unsigned := encode(header) + "." + encode(claims)
	digest := sha256.Sum256([]byte(unsigned))
	r, s, err := ecdsa.Sign(rand.Reader, a.key, digest[:])
	if err != nil {
		return "", errors.New("app store: could not sign token")
	}
	var signature [64]byte
	r.FillBytes(signature[:32])
	s.FillBytes(signature[32:])
	return unsigned + "." + encode(signature[:]), nil
}

// Fetch interprets UTC date labels as Apple's original Pacific calendar days.
// Missing reports stay absent. On failure the caller can still persist complete
// dates already fetched, most recent first.
func (a *Apple) Fetch(ctx context.Context, from, through time.Time) (map[string]int64, error) {
	from, through = from.UTC().Truncate(24*time.Hour), through.UTC().Truncate(24*time.Hour)
	if from.IsZero() || through.Before(from) || through.Sub(from) >= 31*24*time.Hour {
		return nil, errors.New("app store: expected 1 to 31 daily reports")
	}
	result := make(map[string]int64)
	for day := through; !day.Before(from); day = day.AddDate(0, 0, -1) {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		count, available, err := a.daily(ctx, day)
		if err != nil {
			return result, err
		}
		if available {
			result[day.Format(time.DateOnly)] = count
		}
	}
	return result, nil
}

func (a *Apple) daily(ctx context.Context, day time.Time) (int64, bool, error) {
	query := url.Values{
		"filter[reportType]": {"SALES"}, "filter[reportSubType]": {"SUMMARY"},
		"filter[frequency]": {"DAILY"}, "filter[version]": {"1_0"},
		"filter[reportDate]": {day.Format(time.DateOnly)}, "filter[vendorNumber]": {a.vendor},
	}
	const endpoint = "https://api.appstoreconnect.apple.com/v1/salesReports"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint+"?"+query.Encode(), nil)
	if err != nil {
		return 0, false, errors.New("app store: invalid request")
	}
	// Apple checks filter parameters as part of the scope. Each token only
	// permits the exact vendor, date and report requested here.
	token, err := a.token(time.Now(), req.URL.RequestURI())
	if err != nil {
		return 0, false, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/a-gzip")
	req.Header.Set("Accept-Encoding", "identity")
	res, err := a.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return 0, false, ctx.Err()
		}
		return 0, false, errors.New("app store: report request failed")
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusNoContent, http.StatusNotFound:
		return 0, false, nil
	case http.StatusOK:
		count, err := appleUnits(res.Body, day, a.appID)
		return count, err == nil, err
	default:
		return 0, false, fmt.Errorf("app store: HTTP %d", res.StatusCode)
	}
}

var errAppleReport = errors.New("app store: invalid or incomplete daily report")

// appleUnits counts gross first-time iOS/iPadOS app units, excluding refunds,
// re-downloads, updates and in-app purchases. Validate the whole gzip stream
// before accepting any totals, even when the result is zero.
func appleUnits(body io.Reader, day time.Time, appID string) (int64, error) {
	compressed := &io.LimitedReader{R: body, N: 8<<20 + 1}
	gz, err := gzip.NewReader(compressed)
	if err != nil {
		return 0, errAppleReport
	}
	defer gz.Close()
	plain := &io.LimitedReader{R: gz, N: 32<<20 + 1}
	scanner := bufio.NewScanner(plain)
	if !scanner.Scan() {
		return 0, errAppleReport
	}
	header := strings.Split(strings.TrimPrefix(scanner.Text(), "\uFEFF"), "\t")
	cols := make(map[string]int, len(header))
	for i, field := range header {
		field = strings.TrimSpace(field)
		if _, duplicate := cols[field]; duplicate {
			return 0, errAppleReport
		}
		cols[field] = i
	}
	for _, name := range []string{"Begin Date", "End Date", "Apple Identifier", "Product Type Identifier", "Device", "Units"} {
		if _, ok := cols[name]; !ok {
			return 0, errAppleReport
		}
	}
	date := day.Format("01/02/2006")
	var total int64
	var seen bool
	for scanner.Scan() {
		if len(scanner.Bytes()) == 0 {
			continue
		}
		row := strings.Split(scanner.Text(), "\t")
		if len(row) != len(header) || row[cols["Begin Date"]] != date || row[cols["End Date"]] != date {
			return 0, errAppleReport
		}
		seen = true
		if row[cols["Apple Identifier"]] != appID {
			continue
		}
		switch row[cols["Product Type Identifier"]] {
		case "1", "1F", "1T":
		default:
			continue
		}
		switch row[cols["Device"]] {
		case "iPhone", "iPad", "iPod touch":
		default:
			continue
		}
		// Apple declares Units as DECIMAL(18,2), but app counts must be integral.
		whole, fraction, _ := strings.Cut(row[cols["Units"]], ".")
		n, err := strconv.ParseInt(whole, 10, 64)
		if err != nil || strings.Trim(fraction, "0") != "" || n > math.MaxInt64-total {
			return 0, errAppleReport
		}
		if n > 0 {
			total += n
		}
	}
	if !seen || scanner.Err() != nil || compressed.N == 0 || plain.N == 0 {
		return 0, errAppleReport
	}
	return total, nil
}
