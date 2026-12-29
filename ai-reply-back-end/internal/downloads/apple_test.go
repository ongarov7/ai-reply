package downloads

import (
	"bytes"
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
	"io"
	"math/big"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"
)

func appleTestKey(t *testing.T, curve elliptic.Curve) string {
	t.Helper()
	key, err := ecdsa.GenerateKey(curve, rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: raw}))
}

func appleGzip(t *testing.T, s string) []byte {
	t.Helper()
	var data bytes.Buffer
	gz := gzip.NewWriter(&data)
	if _, err := io.WriteString(gz, s); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return data.Bytes()
}

type appleTransport func(*http.Request) (*http.Response, error)

func (f appleTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

const appleHeader = "\uFEFFApple Identifier\tDevice\tProduct Type Identifier\tUnits\tBegin Date\tEnd Date\tCountry Code\r\n"

func TestAppleFetch(t *testing.T) {
	private := strings.ReplaceAll(appleTestKey(t, elliptic.P256()), "\n", `\n`)
	a, err := NewApple("issuer", "key", private, "98765", "123")
	if err != nil {
		t.Fatal(err)
	}
	var calls int
	a.client.Transport = appleTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		q := req.URL.Query()
		if req.Method != "GET" || req.URL.Scheme != "https" || req.URL.Host != "api.appstoreconnect.apple.com" ||
			req.URL.Path != "/v1/salesReports" || req.Header.Get("Accept") != "application/a-gzip" ||
			q.Get("filter[reportType]") != "SALES" || q.Get("filter[reportSubType]") != "SUMMARY" ||
			q.Get("filter[frequency]") != "DAILY" || q.Get("filter[version]") != "1_0" || q.Get("filter[vendorNumber]") != "98765" {
			t.Fatal("unexpected report request")
		}
		checkAppleToken(t, req.Header.Get("Authorization"), &a.key.PublicKey, req.URL.RequestURI())
		status := http.StatusOK
		var body []byte
		switch q.Get("filter[reportDate]") {
		case "2026-12-03":
			status = http.StatusNotFound // Missing report must not appear as zero.
		case "2026-12-02":
			body = appleGzip(t, appleHeader+"123\tiPhone\t7F\t16\t12/02/2026\t12/02/2026\tKZ\n")
		case "2026-12-01":
			report := appleHeader
			for _, fields := range []string{
				"123\tiPhone\t1\t6", "123\tiPad\t1T\t2.00", "123\tiPhone\t1F\t1", "123\tiPod touch\t1F\t1",
				"123\tiPhone\t1F\t-2", "123\tiPhone\t3F\t8", "123\tiPhone\t7F\t1", "123\tiPhone\tIA1\t4",
				"124\tiPhone\t1\t7", "123\tDesktop\t1F\t8", "123\tApple Vision\t1\t4", "123\tiPhone\tF1\t3",
			} {
				report += fields + "\t12/01/2026\t12/01/2026\tKZ\r\n"
			}
			body = appleGzip(t, report)
		case "2026-11-30":
			status, body = http.StatusTooManyRequests, []byte("sensitive details")
		default:
			t.Fatal("should stop on rate limit")
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(bytes.NewReader(body))}, nil
	})
	end := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	got, err := a.Fetch(t.Context(), end.AddDate(0, 0, -4), end)
	want := map[string]int64{"2026-12-01": 10, "2026-12-02": 0}
	if err == nil || err.Error() != "app store: HTTP 429" || calls != 4 || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, %v after %d requests", got, err, calls)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := a.Fetch(ctx, end, end); !errors.Is(err, context.Canceled) || calls != 4 {
		t.Fatal("canceled fetch must not make requests")
	}
	if _, err := a.Fetch(t.Context(), end.AddDate(0, 0, -31), end); err == nil || calls != 4 {
		t.Fatal("expected bounded batch")
	}
}

func checkAppleToken(t *testing.T, auth string, pub *ecdsa.PublicKey, uri string) {
	t.Helper()
	parts := strings.Split(strings.TrimPrefix(auth, "Bearer "), ".")
	if len(parts) != 3 || !strings.HasPrefix(auth, "Bearer ") {
		t.Fatal("invalid bearer token")
	}
	decode := base64.RawURLEncoding.DecodeString
	header, _ := decode(parts[0])
	claims, _ := decode(parts[1])
	sig, _ := decode(parts[2])
	var h map[string]string
	var c struct {
		Iss, Aud string
		Iat, Exp int64
		Scope    []string
	}
	if json.Unmarshal(header, &h) != nil || h["alg"] != "ES256" || h["kid"] != "key" || h["typ"] != "JWT" ||
		json.Unmarshal(claims, &c) != nil || c.Iss != "issuer" || c.Aud != "appstoreconnect-v1" ||
		c.Exp <= time.Now().Unix() || c.Exp-c.Iat > 1200 || len(c.Scope) != 1 || c.Scope[0] != "GET "+uri {
		t.Fatal("invalid token claims")
	}
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if len(sig) != 64 || !ecdsa.Verify(pub, sum[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])) {
		t.Fatal("invalid token signature")
	}
}

func TestAppleRejectsInvalidReportsAndKeys(t *testing.T) {
	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	row := "123\tiPhone\t1\t2\t12/01/2026\t12/01/2026\tKZ\n"
	valid := appleGzip(t, appleHeader+row)
	for name, raw := range map[string][]byte{
		"empty":      appleGzip(t, appleHeader),
		"wrong date": appleGzip(t, appleHeader+strings.Replace(row, "12/01", "11/30", 1)),
		"bad units":  appleGzip(t, appleHeader+row+strings.Replace(row, "\t2\t", "\t2.3\t", 1)),
		"bad column": appleGzip(t, strings.Replace(appleHeader, "Device", "Something", 1)+row),
		"non-gzip":   []byte("unavailable"),
		"truncated":  valid[:len(valid)-3],
	} {
		if count, err := appleUnits(bytes.NewReader(raw), day, "123"); err == nil || count != 0 {
			t.Errorf("%s: accepted incomplete data (%d)", name, count)
		}
	}
	for _, key := range []string{"very-secret", appleTestKey(t, elliptic.P384())} {
		if _, err := NewApple("iss", "key", key, "98765", "123"); err == nil || strings.Contains(err.Error(), key) {
			t.Error("invalid private key should fail safely")
		}
	}
	if _, err := NewApple("iss", "key", appleTestKey(t, elliptic.P256()), "98765", "com.example.app"); err == nil {
		t.Error("must use numeric Apple ID")
	}
}
