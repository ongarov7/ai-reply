package downloads

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"maps"
	"net/http"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/aireply/ai-reply-back-end/internal/googleauth"
)

const playHeader = "Date,Package Name,Daily Device Installs,Daily User Installs,Total User Installs\r\n"

func TestPlayOverviewOnlyReadsDailyUserInstalls(t *testing.T) {
	report := playHeader + "2026-02-01,kz.test,50,0,100\r\n2026-02-03,kz.test,60,7,107\r\n"
	cases := [][]byte{[]byte(report), []byte("\ufeff" + report)}
	for _, order := range []binary.AppendByteOrder{binary.LittleEndian, binary.BigEndian} {
		var raw []byte
		for _, unit := range utf16.Encode([]rune("\ufeff" + report)) {
			raw = order.AppendUint16(raw, unit)
		}
		cases = append(cases, raw, raw[2:])
	}
	for i, data := range cases {
		got, err := parsePlayInstalls(data, "kz.test", time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC), false)
		if err != nil || !maps.Equal(got, map[string]int64{"2026-02-01": 0, "2026-02-03": 7}) {
			t.Errorf("encoding %d: %#v %v", i, got, err)
		}
	}
}

func TestPlayInvalidReportsDoNotPublishPartialDays(t *testing.T) {
	first := playHeader + "2026-02-01,kz.test,10,3,5\n"
	for _, data := range []string{
		"\xff\xfe\x00", "\xffinvalid", "", "Date,Package Name,Daily Device Installs\n",
		"Date,Package Name,Daily User Installs,Daily User Installs\n",
		first + "2026-02-01,kz.test,10,3,5\n",
		first + "2026-02-02,kz.other,10,3,5\n",
		first + "2026-03-01,kz.test,10,3,5\n",
		first + "2026-02-29,kz.test,10,3,5\n",
		first + "2026-02-02,kz.test,10,-1,5\n",
		first + "2026-02-02,kz.test,10,,5\n",
		first + "2026-02-02\n",
	} {
		got, err := parsePlayInstalls([]byte(data), "kz.test", time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC), false)
		if err == nil || got != nil {
			t.Errorf("accepted bad CSV %q: %v", data, got)
		}
	}
}

type playTransport func(*http.Request) (*http.Response, error)

func (f playTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func playReply(code int, body string) (*http.Response, error) {
	res := &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body))}
	if code == http.StatusTemporaryRedirect {
		res.Header = http.Header{"Location": {"https://other.invalid/secret"}}
	}
	return res, nil
}

func TestPlayFetch(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	privateKey := string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}))
	if _, err := NewPlay("gs://pubsite_prod_123/stats/installs/", "kz.test", "reports@test.invalid", privateKey); err != nil {
		t.Fatal(err)
	}
	const bucket = "gs://pubsite_prod_rev_123/stats/installs/"
	const email = "reports@test.invalid"
	for _, opts := range [][3]string{
		{bucket, "kz.test", "secret"},
		{bucket + "../secret", "kz.test", privateKey},
		{bucket, "../secret", privateKey},
	} {
		if _, err := NewPlay(opts[0], opts[1], email, opts[2]); err == nil || strings.Contains(err.Error(), "secret") {
			t.Fatal("invalid config accepted or echoed")
		}
	}
	p, err := NewPlay(bucket, "kz.test", email, privateKey)
	if err != nil {
		t.Fatal(err)
	}
	authCalls, objects := 0, 0
	redirectAuth := false
	code, body := 404, "secret response"
	countryCode, countryBody := 404, "secret response"
	p.client.Transport = playTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() == googleauth.TokenURL {
			authCalls++
			if redirectAuth {
				return playReply(307, "")
			}
			parts := strings.Split(r.FormValue("assertion"), ".")
			if len(parts) != 3 {
				t.Fatal("missing assertion")
			}
			claims, err := base64.RawURLEncoding.DecodeString(parts[1])
			var payload struct{ Scope string }
			if err != nil || json.Unmarshal(claims, &payload) != nil || payload.Scope != "https://www.googleapis.com/auth/devstorage.read_only" {
				t.Fatal("expected read-only storage scope")
			}
			return playReply(200, `{"access_token":"secret-token"}`)
		}
		objects++
		if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer secret-token" {
			t.Fatal("expected authenticated GET")
		}
		const prefix = "https://storage.googleapis.com/storage/v1/b/pubsite_prod_rev_123/o/stats%2Finstalls%2Finstalls_kz.test_"
		switch r.URL.String() {
		case prefix + "202612_overview.csv?alt=media":
			return playReply(200, playHeader+"2026-12-29,kz.test,20,1,9\n2026-12-31,kz.test,20,6,9\n")
		case prefix + "202701_overview.csv?alt=media":
			return playReply(code, body)
		case prefix + "202701_country.csv?alt=media":
			return playReply(countryCode, countryBody)
		default:
			t.Fatalf("unexpected URL %s", r.URL)
			return nil, nil
		}
	})
	from := time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)
	through := from.AddDate(0, 0, 1)
	dec := map[string]int64{"2026-12-31": 6}
	if got, err := p.Fetch(t.Context(), from, through); err != nil || !maps.Equal(got, dec) || objects != 3 {
		t.Fatalf("unpublished month: %v %v requests %d", got, err, objects)
	}
	countryCode, countryBody = 200, "Date,Package Name,Country,Daily User Installs\n2027-01-01,kz.test,KZ,1\n2027-01-01,kz.test,US,3\n"
	if got, err := p.Fetch(t.Context(), from, through); err != nil || !maps.Equal(got, map[string]int64{"2026-12-31": 6, "2027-01-01": 4}) {
		t.Fatalf("country fallback: %v %v", got, err)
	}
	countryBody += "2027-01-01,kz.test,kz,1\n"
	if got, err := p.Fetch(t.Context(), from, through); err == nil || !maps.Equal(got, dec) {
		t.Fatalf("duplicate country: %v %v", got, err)
	}
	code, body = 200, "Daily User Installs,Date,Package Name\n8,2027-01-01,kz.test\n10,2027-01-02,kz.test\n"
	if got, err := p.Fetch(t.Context(), from, through); err != nil || !maps.Equal(got, map[string]int64{"2026-12-31": 6, "2027-01-01": 8}) {
		t.Fatalf("date filtering: %v %v", got, err)
	}
	for _, code = range []int{200, 307, 503} {
		body = playHeader + "2027-01-01,kz.test,7,1,8\n" + strings.Repeat("\n", 256<<10)
		if code == 503 {
			body = "secret"
		}
		if got, err := p.Fetch(t.Context(), from, through); err == nil || strings.Contains(err.Error(), "secret") || !maps.Equal(got, dec) {
			t.Fatalf("partial results: %v %v", got, err)
		}
	}
	code = 401
	if got, err := p.Fetch(t.Context(), from, through); !errors.Is(err, errPlayAccess) || len(got) != 0 || authCalls != 1 {
		t.Fatalf("denied: %v %v auth calls %d", got, err, authCalls)
	}
	redirectAuth = true
	if _, err := p.Fetch(t.Context(), from, through); err == nil || strings.Contains(err.Error(), "secret") || authCalls != 2 {
		t.Fatalf("auth redirect: %v auth calls %d", err, authCalls)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := p.Fetch(ctx, from, through); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation: %v", err)
	}
}
