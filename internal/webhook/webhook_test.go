package webhook

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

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
	sender := Sender{URL: server.URL, Secret: "secret", Now: func() time.Time { return now }}
	if err := sender.Send(context.Background(), map[string]string{"tx_hash": "ABC"}, "evt-1"); err != nil {
		t.Fatalf("send webhook: %v", err)
	}

	mac := hmac.New(sha256.New, []byte("secret"))
	fmt.Fprintf(mac, "%s.%s.%s", timestamp, eventID, body)
	want := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	if signature != want {
		t.Fatalf("signature got %q want %q", signature, want)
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

	sender := Sender{URL: server.URL, Secret: "secret", Retries: 2}
	if err := sender.Send(context.Background(), map[string]string{"tx_hash": "ABC"}, "evt-1"); err != nil {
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

	sender := Sender{URL: server.URL, Secret: "secret", Retries: 3}
	err := sender.Send(context.Background(), map[string]string{"tx_hash": "ABC"}, "evt-1")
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
	}.Send(context.Background(), map[string]string{"tx_hash": "ABC"}, "evt-1")
	if err == nil {
		t.Fatalf("expected missing secret error")
	}
	if got, want := err.Error(), "webhook secret is required"; got != want {
		t.Fatalf("error got %q want %q", got, want)
	}
}

func TestSenderRequiresURL(t *testing.T) {
	err := Sender{Secret: "secret"}.Send(context.Background(), map[string]string{"tx_hash": "ABC"}, "evt-1")
	if err == nil {
		t.Fatalf("expected missing URL error")
	}
	if got, want := err.Error(), "webhook URL is required"; got != want {
		t.Fatalf("error got %q want %q", got, want)
	}
}

func TestSenderRejectsUnmarshalableEvent(t *testing.T) {
	event := map[string]any{"bad": make(chan struct{})}
	err := Sender{URL: "http://127.0.0.1:1/webhook", Secret: "secret"}.Send(context.Background(), event, "evt-1")
	if err == nil {
		t.Fatalf("expected marshal error")
	}
	if got := err.Error(); !strings.HasPrefix(got, "marshal webhook event") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestSenderFailsAfterRetryableStatuses(t *testing.T) {
	attempts := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		attempts++
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer server.Close()

	sender := Sender{URL: server.URL, Secret: "secret", Retries: 1}
	err := sender.Send(context.Background(), map[string]string{"tx_hash": "ABC"}, "evt-1")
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

	err := Sender{Client: client, URL: "http://127.0.0.1/webhook", Secret: "secret", Retries: 1}.Send(context.Background(), map[string]string{"tx_hash": "ABC"}, "evt-1")
	if err == nil {
		t.Fatalf("expected client error")
	}
	if !strings.Contains(err.Error(), wantErr.Error()) {
		t.Fatalf("error got %v want to contain %v", err, wantErr)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (fn roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return fn(req)
}
