package webhook

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"syscall"
	"time"

	"ripple-as-a-service/internal/domain"
)

const (
	defaultHTTPTimeout     = 10 * time.Second
	defaultRetries         = 3
	defaultSignatureWindow = 5 * time.Minute
	maxResponseDrainBytes  = 1 << 20
	minWebhookSecretLength = 32
	signatureHeaderPrefix  = "sha256="
)

type Sender struct {
	Client       *http.Client
	URL          string
	Secret       string
	Now          func() time.Time
	Retries      int
	MaxRedirects int
}

type transactionEventPayload struct {
	EventID     string `json:"event_id"`
	TxHash      string `json:"tx_hash"`
	Account     string `json:"account"`
	Destination string `json:"destination,omitempty"`
	AmountDrops string `json:"amount_drops,omitempty"`
	Direction   string `json:"direction"`
	LedgerIndex uint64 `json:"ledger_index"`
	Validated   bool   `json:"validated"`
}

func (s Sender) Send(ctx context.Context, event domain.TransactionEvent, eventID string) error {
	targetURL, err := parseWebhookURL(s.URL)
	if err != nil {
		return err
	}
	if err := validateWebhookSecret(s.Secret); err != nil {
		return err
	}
	client := s.httpClient()
	now := s.Now
	if now == nil {
		now = time.Now
	}
	retries := s.Retries
	if retries <= 0 {
		retries = defaultRetries
	}
	body, err := json.Marshal(transactionEventPayload{
		EventID:     event.EventID,
		TxHash:      event.TxHash,
		Account:     event.Account,
		Destination: event.Destination,
		AmountDrops: event.AmountDrops,
		Direction:   event.Direction,
		LedgerIndex: event.LedgerIndex,
		Validated:   event.Validated,
	})
	if err != nil {
		return fmt.Errorf("marshal webhook event: %w", err)
	}
	var lastErr error
	for attempt := 0; attempt < retries; attempt++ {
		if attempt > 0 {
			timer := time.NewTimer(time.Duration(attempt) * time.Second)
			select {
			case <-ctx.Done():
				timer.Stop()
				return ctx.Err()
			case <-timer.C:
			}
		}
		timestamp := now().UTC().Format(time.RFC3339)
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL.String(), bytes.NewReader(body))
		if err != nil {
			return fmt.Errorf("create webhook request: %w", err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-RAAS-Event-ID", eventID)
		req.Header.Set("X-RAAS-Timestamp", timestamp)
		req.Header.Set("X-RAAS-Signature", signatureHeaderPrefix+sign(s.Secret, timestamp, eventID, body))
		resp, err := client.Do(req)
		if err != nil {
			if resp != nil {
				drainAndClose(resp.Body)
			}
			lastErr = err
			continue
		}
		drainAndClose(resp.Body)
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			return nil
		}
		if resp.StatusCode >= 400 && resp.StatusCode < 500 {
			return fmt.Errorf("webhook returned non-retryable status %d", resp.StatusCode)
		}
		lastErr = fmt.Errorf("webhook returned status %d", resp.StatusCode)
	}
	return fmt.Errorf("webhook delivery failed: %w", lastErr)
}

func (s Sender) httpClient() *http.Client {
	base := s.Client
	if base == nil {
		base = &http.Client{Timeout: defaultHTTPTimeout}
	}
	client := *base
	if client.Timeout == 0 {
		client.Timeout = defaultHTTPTimeout
	}
	transport := client.Transport
	if transport == nil {
		transport = secureDefaultTransport()
	}
	client.Transport = validatingTransport{base: transport}
	client.CheckRedirect = redirectPolicy(s.MaxRedirects)
	return &client
}

func redirectPolicy(maxRedirects int) func(*http.Request, []*http.Request) error {
	return func(req *http.Request, via []*http.Request) error {
		if err := validateWebhookURL(req.URL); err != nil {
			return err
		}
		if maxRedirects <= 0 {
			return http.ErrUseLastResponse
		}
		if len(via) > maxRedirects {
			return fmt.Errorf("webhook redirect limit exceeded")
		}
		return nil
	}
}

type validatingTransport struct {
	base http.RoundTripper
}

func (t validatingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if err := validateWebhookURL(req.URL); err != nil {
		return nil, err
	}
	return t.base.RoundTrip(req)
}

func secureDefaultTransport() http.RoundTripper {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	dialer := &net.Dialer{
		Timeout:   defaultHTTPTimeout,
		KeepAlive: 30 * time.Second,
		ControlContext: func(_ context.Context, _, address string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				host = address
			}
			addr, err := netip.ParseAddr(strings.Trim(host, "[]"))
			if err == nil && isBlockedWebhookAddr(addr) {
				return fmt.Errorf("webhook target address %q is blocked", addr.String())
			}
			return nil
		},
	}
	transport.DialContext = dialer.DialContext
	return transport
}

func parseWebhookURL(rawURL string) (*url.URL, error) {
	if rawURL == "" {
		return nil, errors.New("webhook URL is required")
	}
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return nil, fmt.Errorf("parse webhook URL: %w", err)
	}
	if err := validateWebhookURL(parsed); err != nil {
		return nil, err
	}
	return parsed, nil
}

func validateWebhookURL(target *url.URL) error {
	if target == nil {
		return errors.New("webhook URL is required")
	}
	scheme := strings.ToLower(target.Scheme)
	if scheme != "http" && scheme != "https" {
		return errors.New("webhook URL scheme must be http or https")
	}
	if target.Host == "" || target.Hostname() == "" {
		return errors.New("webhook URL host is required")
	}
	if target.User != nil {
		return errors.New("webhook URL must not include user info")
	}
	if isBlockedWebhookHost(target.Hostname()) {
		return fmt.Errorf("webhook URL host %q is blocked", target.Hostname())
	}
	return nil
}

func isBlockedWebhookHost(host string) bool {
	normalized := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
	normalized = strings.Trim(normalized, "[]")
	if zoneIndex := strings.LastIndex(normalized, "%"); zoneIndex >= 0 {
		normalized = normalized[:zoneIndex]
	}
	switch normalized {
	case "metadata", "metadata.google.internal":
		return true
	}
	addr, err := netip.ParseAddr(normalized)
	if err != nil {
		return false
	}
	return isBlockedWebhookAddr(addr)
}

func isBlockedWebhookAddr(addr netip.Addr) bool {
	if addr.Is4In6() {
		addr = addr.Unmap()
	}
	if addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() {
		return true
	}
	switch addr.String() {
	case "100.100.100.200", "fd00:ec2::254":
		return true
	default:
		return false
	}
}

func validateWebhookSecret(secret string) error {
	if secret == "" {
		return errors.New("webhook secret is required")
	}
	normalized := strings.ToLower(strings.TrimSpace(secret))
	switch normalized {
	case "secret", "webhook-secret", "changeme", "change-me", "change-this-local-webhook-secret", "default", "password":
		return errors.New("webhook secret is too weak")
	}
	if len(secret) < minWebhookSecretLength {
		return errors.New("webhook secret is too weak")
	}
	if strings.Count(secret, secret[:1]) == len(secret) {
		return errors.New("webhook secret is too weak")
	}
	return nil
}

func drainAndClose(body io.ReadCloser) {
	if body == nil {
		return
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(body, maxResponseDrainBytes))
	_ = body.Close()
}

type Verifier struct {
	Secret      string
	Now         func() time.Time
	Tolerance   time.Duration
	ReplayCache *ReplayCache
}

func (v Verifier) VerifyRequest(r *http.Request, body []byte) error {
	if r == nil {
		return errors.New("webhook request is required")
	}
	return v.Verify(
		r.Header.Get("X-RAAS-Timestamp"),
		r.Header.Get("X-RAAS-Event-ID"),
		r.Header.Get("X-RAAS-Signature"),
		body,
	)
}

func (v Verifier) Verify(timestamp, eventID, signature string, body []byte) error {
	if err := validateWebhookSecret(v.Secret); err != nil {
		return err
	}
	if timestamp == "" {
		return errors.New("webhook timestamp is required")
	}
	if eventID == "" {
		return errors.New("webhook event ID is required")
	}
	if signature == "" {
		return errors.New("webhook signature is required")
	}
	signedAt, err := time.Parse(time.RFC3339, timestamp)
	if err != nil {
		return fmt.Errorf("parse webhook timestamp: %w", err)
	}
	now := v.Now
	if now == nil {
		now = time.Now
	}
	tolerance := v.Tolerance
	if tolerance <= 0 {
		tolerance = defaultSignatureWindow
	}
	delta := now().UTC().Sub(signedAt.UTC())
	if delta < 0 {
		delta = -delta
	}
	if delta > tolerance {
		return errors.New("webhook timestamp is outside the allowed window")
	}
	got, err := parseSignature(signature)
	if err != nil {
		return err
	}
	want := signBytes(v.Secret, timestamp, eventID, body)
	if !hmac.Equal(got, want) {
		return errors.New("webhook signature mismatch")
	}
	if v.ReplayCache != nil && !v.ReplayCache.MarkIfNew(eventID, signedAt.UTC(), tolerance) {
		return errors.New("webhook event replay detected")
	}
	return nil
}

type ReplayCache struct {
	mu     sync.Mutex
	events map[string]time.Time
}

func NewReplayCache() *ReplayCache {
	return &ReplayCache{events: make(map[string]time.Time)}
}

func (c *ReplayCache) MarkIfNew(eventID string, signedAt time.Time, tolerance time.Duration) bool {
	if c == nil {
		return true
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.events == nil {
		c.events = make(map[string]time.Time)
	}
	threshold := signedAt.Add(-tolerance)
	for id, seenAt := range c.events {
		if seenAt.Before(threshold) {
			delete(c.events, id)
		}
	}
	if _, ok := c.events[eventID]; ok {
		return false
	}
	c.events[eventID] = signedAt
	return true
}

func parseSignature(signature string) ([]byte, error) {
	if !strings.HasPrefix(signature, signatureHeaderPrefix) {
		return nil, errors.New("webhook signature must use sha256")
	}
	decoded, err := hex.DecodeString(strings.TrimPrefix(signature, signatureHeaderPrefix))
	if err != nil {
		return nil, fmt.Errorf("decode webhook signature: %w", err)
	}
	if len(decoded) != sha256.Size {
		return nil, errors.New("webhook signature has invalid length")
	}
	return decoded, nil
}

func sign(secret, timestamp, eventID string, body []byte) string {
	return hex.EncodeToString(signBytes(secret, timestamp, eventID, body))
}

func signBytes(secret, timestamp, eventID string, body []byte) []byte {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(timestamp))
	mac.Write([]byte("."))
	mac.Write([]byte(eventID))
	mac.Write([]byte("."))
	mac.Write(body)
	return mac.Sum(nil)
}
