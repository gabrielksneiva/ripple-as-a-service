package webhook

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"hash"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"ripple-as-a-service/internal/domain"
)

const testWebhookSecret = "0123456789abcdef0123456789abcdef"

var testTransactionEvent = domain.TransactionEvent{
	EventID:     "evt-1",
	TxHash:      "ABC",
	Account:     "rSender",
	Destination: "rDestination",
	AmountDrops: "1000",
	Direction:   "outgoing",
	LedgerIndex: 10,
	Validated:   true,
}

func TestSenderSignsWebhook(t *testing.T) {
	var body []byte
	var signature string
	var timestamp string
	var eventID string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ = io.ReadAll(r.Body)
		signature = r.Header.Get("X-RAAS-Signature")
		timestamp = r.Header.Get("X-RAAS-Timestamp")
		eventID = r.Header.Get("X-RAAS-Event-ID")
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	now := time.Date(2026, 6, 16, 12, 0, 0, 0, time.UTC)
	sender := Sender{URL: server.URL, Secret: testWebhookSecret, Now: func() time.Time { return now }}
	if err := sender.Send(context.Background(), testTransactionEvent, "evt-1"); err != nil {
		t.Fatalf("send webhook: %v", err)
	}

	mac := hmac.New(sha256.New, []byte(testWebhookSecret))
	writeHMACPart(t, mac, timestamp)
	writeHMACPart(t, mac, ".")
	writeHMACPart(t, mac, eventID)
	writeHMACPart(t, mac, ".")
	if _, err := mac.Write(body); err != nil {
		t.Fatalf("write hmac body: %v", err)
	}
	want := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	if signature != want {
		t.Fatalf("signature got %q want %q", signature, want)
	}
}

func writeHMACPart(t *testing.T, mac hash.Hash, value string) {
	t.Helper()
	if _, err := mac.Write([]byte(value)); err != nil {
		t.Fatalf("write hmac part: %v", err)
	}
}

func TestSenderRetriesServerErrors(t *testing.T) {
	attempts := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		attempts++
		if attempts == 1 {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	sender := Sender{URL: server.URL, Secret: testWebhookSecret, Retries: 2}
	if err := sender.Send(context.Background(), testTransactionEvent, "evt-1"); err != nil {
		t.Fatalf("send webhook: %v", err)
	}
	if attempts != 2 {
		t.Fatalf("attempts got %d want 2", attempts)
	}
}

func TestSenderDoesNotRetryClientErrors(t *testing.T) {
	attempts := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		attempts++
		http.Error(w, "bad request", http.StatusBadRequest)
	}))
	defer server.Close()

	sender := Sender{URL: server.URL, Secret: testWebhookSecret, Retries: 3}
	err := sender.Send(context.Background(), testTransactionEvent, "evt-1")
	if err == nil {
		t.Fatalf("expected non-retryable 4xx error")
	}
	if got, want := err.Error(), "webhook returned non-retryable status 400"; got != want {
		t.Fatalf("error got %q want %q", got, want)
	}
	if attempts != 1 {
		t.Fatalf("attempts got %d want 1", attempts)
	}
}

func TestSenderRequiresSecretBeforeNetworkCall(t *testing.T) {
	err := Sender{
		URL:    "http://127.0.0.1:1/webhook",
		Secret: "",
	}.Send(context.Background(), testTransactionEvent, "evt-1")
	if err == nil {
		t.Fatalf("expected missing secret error")
	}
	if got, want := err.Error(), "webhook secret is required"; got != want {
		t.Fatalf("error got %q want %q", got, want)
	}
}

func TestSenderRejectsWeakSecretBeforeNetworkCall(t *testing.T) {
	for _, secret := range []string{"secret", "change-this-local-webhook-secret", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"} {
		t.Run(secret, func(t *testing.T) {
			err := Sender{
				URL:    "http://127.0.0.1:1/webhook",
				Secret: secret,
			}.Send(context.Background(), testTransactionEvent, "evt-1")
			if err == nil {
				t.Fatalf("expected weak secret error")
			}
			if got, want := err.Error(), "webhook secret is too weak"; got != want {
				t.Fatalf("error got %q want %q", got, want)
			}
		})
	}
}

func TestSenderRequiresURL(t *testing.T) {
	err := Sender{Secret: testWebhookSecret}.Send(context.Background(), testTransactionEvent, "evt-1")
	if err == nil {
		t.Fatalf("expected missing URL error")
	}
	if got, want := err.Error(), "webhook URL is required"; got != want {
		t.Fatalf("error got %q want %q", got, want)
	}
}

func TestSenderFailsAfterRetryableStatuses(t *testing.T) {
	attempts := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		attempts++
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer server.Close()

	sender := Sender{URL: server.URL, Secret: testWebhookSecret, Retries: 1}
	err := sender.Send(context.Background(), testTransactionEvent, "evt-1")
	if err == nil {
		t.Fatalf("expected delivery failure")
	}
	if got, want := err.Error(), "webhook delivery failed: webhook returned status 502"; got != want {
		t.Fatalf("error got %q want %q", got, want)
	}
	if attempts != 1 {
		t.Fatalf("attempts got %d want 1", attempts)
	}
}

func TestSenderReturnsClientErrors(t *testing.T) {
	wantErr := errors.New("local client error")
	client := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return nil, wantErr
	})}

	err := Sender{Client: client, URL: "http://127.0.0.1/webhook", Secret: testWebhookSecret, Retries: 1}.Send(context.Background(), testTransactionEvent, "evt-1")
	if err == nil {
		t.Fatalf("expected client error")
	}
	if !strings.Contains(err.Error(), wantErr.Error()) {
		t.Fatalf("error got %v want to contain %v", err, wantErr)
	}
}

func TestSenderRejectsUnsafeWebhookURLs(t *testing.T) {
	tests := []struct {
		name    string
		url     string
		wantErr string
	}{
		{name: "scheme", url: "ftp://example.com/webhook", wantErr: "webhook URL scheme must be http or https"},
		{name: "link local IPv4", url: "http://169.254.169.254/latest/meta-data", wantErr: `webhook URL host "169.254.169.254" is blocked`},
		{name: "link local IPv6", url: "http://[fe80::1]/webhook", wantErr: `webhook URL host "fe80::1" is blocked`},
		{name: "metadata hostname", url: "http://metadata.google.internal/computeMetadata/v1", wantErr: `webhook URL host "metadata.google.internal" is blocked`},
		{name: "userinfo", url: "https://user:pass@example.com/webhook", wantErr: "webhook URL must not include user info"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
				t.Fatal("network call should not be attempted")
				return nil, nil
			})}
			err := Sender{Client: client, URL: tt.url, Secret: testWebhookSecret}.Send(context.Background(), testTransactionEvent, "evt-1")
			if err == nil {
				t.Fatalf("expected URL validation error")
			}
			if got := err.Error(); got != tt.wantErr {
				t.Fatalf("error got %q want %q", got, tt.wantErr)
			}
		})
	}
}

func TestSenderDoesNotFollowRedirectsByDefault(t *testing.T) {
	attempts := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		http.Redirect(w, r, "/next", http.StatusFound)
	}))
	defer server.Close()

	err := Sender{URL: server.URL, Secret: testWebhookSecret, Retries: 1}.Send(context.Background(), testTransactionEvent, "evt-1")
	if err == nil {
		t.Fatalf("expected redirect status failure")
	}
	if got, want := err.Error(), "webhook delivery failed: webhook returned status 302"; got != want {
		t.Fatalf("error got %q want %q", got, want)
	}
	if attempts != 1 {
		t.Fatalf("attempts got %d want 1", attempts)
	}
}

func TestSenderFollowsConfiguredSafeRedirects(t *testing.T) {
	attempts := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		if r.URL.Path == "/" {
			http.Redirect(w, r, "/next", http.StatusTemporaryRedirect)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	err := Sender{URL: server.URL, Secret: testWebhookSecret, Retries: 1, MaxRedirects: 1}.Send(context.Background(), testTransactionEvent, "evt-1")
	if err != nil {
		t.Fatalf("send webhook: %v", err)
	}
	if attempts != 2 {
		t.Fatalf("attempts got %d want 2", attempts)
	}
}

func TestSenderDrainsAndClosesResponseBody(t *testing.T) {
	body := &trackingReadCloser{Reader: strings.NewReader("retryable response body")}
	client := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusBadGateway,
			Body:       body,
			Header:     make(http.Header),
		}, nil
	})}

	err := Sender{Client: client, URL: "http://127.0.0.1/webhook", Secret: testWebhookSecret, Retries: 1}.Send(context.Background(), testTransactionEvent, "evt-1")
	if err == nil {
		t.Fatalf("expected delivery failure")
	}
	if !body.closed {
		t.Fatalf("expected response body to be closed")
	}
	if body.Len() != 0 {
		t.Fatalf("expected response body to be drained, remaining=%d", body.Len())
	}
}

func TestValidatingTransportRejectsUnsafeRequestURL(t *testing.T) {
	called := false
	transport := validatingTransport{base: roundTripFunc(func(*http.Request) (*http.Response, error) {
		called = true
		return nil, nil
	})}
	req := httptest.NewRequest(http.MethodGet, "http://169.254.169.254/latest/meta-data", nil)

	resp, err := transport.RoundTrip(req)
	if err == nil {
		t.Fatalf("expected blocked URL error")
	}
	if resp != nil {
		t.Fatalf("response got %#v want nil", resp)
	}
	if called {
		t.Fatalf("base transport should not be called for blocked URL")
	}
}

func TestRedirectPolicyRejectsUnsafeAndExcessiveRedirects(t *testing.T) {
	policy := redirectPolicy(1)
	req := httptest.NewRequest(http.MethodGet, "http://169.254.169.254/latest/meta-data", nil)
	if err := policy(req, nil); err == nil || !strings.Contains(err.Error(), "blocked") {
		t.Fatalf("expected unsafe redirect error, got %v", err)
	}

	safeReq := httptest.NewRequest(http.MethodGet, "https://example.com/webhook", nil)
	if err := policy(safeReq, []*http.Request{safeReq, safeReq}); err == nil || !strings.Contains(err.Error(), "redirect limit") {
		t.Fatalf("expected redirect limit error, got %v", err)
	}

	noRedirects := redirectPolicy(0)
	if err := noRedirects(safeReq, nil); !errors.Is(err, http.ErrUseLastResponse) {
		t.Fatalf("expected ErrUseLastResponse, got %v", err)
	}
}

func TestWebhookURLValidationRejectsMalformedURLs(t *testing.T) {
	tests := []struct {
		name string
		url  *url.URL
		want string
	}{
		{name: "nil", url: nil, want: "webhook URL is required"},
		{name: "missing host", url: &url.URL{Scheme: "https"}, want: "webhook URL host is required"},
		{name: "bad scheme", url: &url.URL{Scheme: "ftp", Host: "example.com"}, want: "webhook URL scheme must be http or https"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateWebhookURL(tt.url)
			if err == nil || err.Error() != tt.want {
				t.Fatalf("expected %q, got %v", tt.want, err)
			}
		})
	}
}

func TestWebhookBlockedHosts(t *testing.T) {
	blocked := []string{
		"metadata",
		"metadata.google.internal.",
		"[fe80::1%eth0]",
		"::ffff:169.254.169.254",
		"224.0.0.1",
		"fd00:ec2::254",
		"100.100.100.200",
	}
	for _, host := range blocked {
		t.Run(host, func(t *testing.T) {
			if !isBlockedWebhookHost(host) {
				t.Fatalf("expected host %q to be blocked", host)
			}
		})
	}
	if isBlockedWebhookHost("example.com") {
		t.Fatalf("example.com should not be blocked by host parser")
	}
}

func TestDrainAndCloseHandlesNilBody(t *testing.T) {
	drainAndClose(nil)
}

func TestVerifierAcceptsValidSignatureWithinWindow(t *testing.T) {
	body := []byte(`{"tx_hash":"ABC"}`)
	now := time.Date(2026, 6, 16, 12, 0, 0, 0, time.UTC)
	timestamp := now.Add(-1 * time.Minute).Format(time.RFC3339)
	signature := "sha256=" + sign(testWebhookSecret, timestamp, "evt-1", body)

	verifier := Verifier{
		Secret:    testWebhookSecret,
		Now:       func() time.Time { return now },
		Tolerance: 2 * time.Minute,
	}
	if err := verifier.Verify(timestamp, "evt-1", signature, body); err != nil {
		t.Fatalf("verify webhook: %v", err)
	}
}

func TestVerifierAcceptsValidHTTPRequest(t *testing.T) {
	body := []byte(`{"tx_hash":"ABC"}`)
	now := time.Date(2026, 6, 16, 12, 0, 0, 0, time.UTC)
	timestamp := now.Format(time.RFC3339)
	signature := "sha256=" + sign(testWebhookSecret, timestamp, "evt-1", body)
	req := httptest.NewRequest(http.MethodPost, "/webhook", strings.NewReader(string(body)))
	req.Header.Set("X-RAAS-Timestamp", timestamp)
	req.Header.Set("X-RAAS-Event-ID", "evt-1")
	req.Header.Set("X-RAAS-Signature", signature)

	verifier := Verifier{Secret: testWebhookSecret, Now: func() time.Time { return now }}
	if err := verifier.VerifyRequest(req, body); err != nil {
		t.Fatalf("verify request: %v", err)
	}
}

func TestVerifierRejectsDuplicateEventWhenReplayCacheIsEnabled(t *testing.T) {
	body := []byte(`{"tx_hash":"ABC"}`)
	now := time.Date(2026, 6, 16, 12, 0, 0, 0, time.UTC)
	timestamp := now.Format(time.RFC3339)
	signature := "sha256=" + sign(testWebhookSecret, timestamp, "evt-1", body)
	verifier := Verifier{
		Secret:      testWebhookSecret,
		Now:         func() time.Time { return now },
		ReplayCache: NewReplayCache(),
	}

	if err := verifier.Verify(timestamp, "evt-1", signature, body); err != nil {
		t.Fatalf("first verify: %v", err)
	}
	err := verifier.Verify(timestamp, "evt-1", signature, body)
	if err == nil || err.Error() != "webhook event replay detected" {
		t.Fatalf("expected replay error, got %v", err)
	}
}

func TestVerifierRejectsNilRequest(t *testing.T) {
	err := Verifier{Secret: testWebhookSecret}.VerifyRequest(nil, nil)
	if err == nil || err.Error() != "webhook request is required" {
		t.Fatalf("expected nil request error, got %v", err)
	}
}

func TestVerifierRejectsReplayOutsideWindow(t *testing.T) {
	body := []byte(`{"tx_hash":"ABC"}`)
	now := time.Date(2026, 6, 16, 12, 0, 0, 0, time.UTC)
	timestamp := now.Add(-10 * time.Minute).Format(time.RFC3339)
	signature := "sha256=" + sign(testWebhookSecret, timestamp, "evt-1", body)

	err := Verifier{
		Secret:    testWebhookSecret,
		Now:       func() time.Time { return now },
		Tolerance: 2 * time.Minute,
	}.Verify(timestamp, "evt-1", signature, body)
	if err == nil {
		t.Fatalf("expected replay window error")
	}
	if got, want := err.Error(), "webhook timestamp is outside the allowed window"; got != want {
		t.Fatalf("error got %q want %q", got, want)
	}
}

func TestVerifierRejectsSignatureMismatch(t *testing.T) {
	body := []byte(`{"tx_hash":"ABC"}`)
	now := time.Date(2026, 6, 16, 12, 0, 0, 0, time.UTC)
	timestamp := now.Format(time.RFC3339)
	signature := "sha256=" + sign(testWebhookSecret, timestamp, "evt-1", []byte(`{"tx_hash":"DEF"}`))

	err := Verifier{
		Secret: testWebhookSecret,
		Now:    func() time.Time { return now },
	}.Verify(timestamp, "evt-1", signature, body)
	if err == nil {
		t.Fatalf("expected signature mismatch")
	}
	if got, want := err.Error(), "webhook signature mismatch"; got != want {
		t.Fatalf("error got %q want %q", got, want)
	}
}

func TestVerifierRejectsMalformedInputs(t *testing.T) {
	now := time.Date(2026, 6, 16, 12, 0, 0, 0, time.UTC)
	body := []byte(`{"tx_hash":"ABC"}`)
	timestamp := now.Format(time.RFC3339)
	validSignature := "sha256=" + sign(testWebhookSecret, timestamp, "evt-1", body)

	tests := []struct {
		name      string
		timestamp string
		eventID   string
		signature string
		want      string
	}{
		{name: "missing timestamp", eventID: "evt-1", signature: validSignature, want: "webhook timestamp is required"},
		{name: "missing event", timestamp: timestamp, signature: validSignature, want: "webhook event ID is required"},
		{name: "missing signature", timestamp: timestamp, eventID: "evt-1", want: "webhook signature is required"},
		{name: "bad timestamp", timestamp: "not-time", eventID: "evt-1", signature: validSignature, want: "parse webhook timestamp"},
		{name: "bad prefix", timestamp: timestamp, eventID: "evt-1", signature: "md5=abcd", want: "webhook signature must use sha256"},
		{name: "bad hex", timestamp: timestamp, eventID: "evt-1", signature: "sha256=zz", want: "decode webhook signature"},
		{name: "bad length", timestamp: timestamp, eventID: "evt-1", signature: "sha256=abcd", want: "webhook signature has invalid length"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := Verifier{
				Secret: testWebhookSecret,
				Now:    func() time.Time { return now },
			}.Verify(tt.timestamp, tt.eventID, tt.signature, body)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("expected error containing %q, got %v", tt.want, err)
			}
		})
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (fn roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return fn(req)
}

type trackingReadCloser struct {
	*strings.Reader
	closed bool
}

func (r *trackingReadCloser) Close() error {
	r.closed = true
	return nil
}
