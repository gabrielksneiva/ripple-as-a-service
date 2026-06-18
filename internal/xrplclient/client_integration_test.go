package xrplclient

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Peersyst/xrpl-go/pkg/crypto"
	"github.com/Peersyst/xrpl-go/xrpl/wallet"

	"ripple-as-a-service/internal/config"
	"ripple-as-a-service/internal/domain"
	"ripple-as-a-service/internal/xrplsigner"
)

const (
	integrationAccount = "r9cZA1mLK5R5Am25ArfXFmqgNwjZgnfk59"
	integrationPeer    = "rU6K7V3Po4snVhBBaU29sesqs2qTQJWDw1"
)

func buildSignSubmitTestXRP(t *testing.T, client *Client, source wallet.Wallet, destination, amountDrops string, wait bool) (domain.PaymentResult, error) {
	t.Helper()
	ctx := context.Background()
	unsigned, err := client.BuildXRPPayment(ctx, source.ClassicAddress.String(), destination, amountDrops)
	if err != nil {
		return domain.PaymentResult{}, err
	}
	signed, err := xrplsigner.NewLocalSigner().SignPayment(ctx, domain.WalletCredentials{
		Address: source.ClassicAddress.String(),
		Seed:    domain.SensitiveString(source.Seed),
	}, unsigned)
	if err != nil {
		return domain.PaymentResult{}, err
	}
	return client.SubmitSignedXRP(ctx, signed, wait)
}

func TestClientIntegrationBalanceDropsUsesAccountInfo(t *testing.T) {
	server := newFakeXRPLServer(t, []fakeXRPLCall{
		{
			method: "account_info",
			assert: func(t *testing.T, params map[string]any) {
				t.Helper()
				assertStringParam(t, params, "account", integrationAccount)
				assertStringParam(t, params, "ledger_index", "validated")
				assertBoolParam(t, params, "strict", true)
			},
			result: fmt.Sprintf(`{
				"account_data": {
					"Account": %q,
					"Balance": "123456789",
					"Flags": 0,
					"LedgerEntryType": "AccountRoot",
					"OwnerCount": 0,
					"PreviousTxnID": "1111111111111111111111111111111111111111111111111111111111111111",
					"PreviousTxnLgrSeq": 320,
					"Sequence": 7
				},
				"ledger_index": 321,
				"validated": true
			}`, integrationAccount),
		},
	})
	defer server.Close()

	client, err := New("testnet", server.URL, time.Second)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	got, err := client.BalanceDrops(context.Background(), integrationAccount)
	if err != nil {
		t.Fatalf("BalanceDrops() error = %v", err)
	}
	if got != "123456789" {
		t.Fatalf("BalanceDrops() = %q, want %q", got, "123456789")
	}
	server.assertDone()
}

func TestClientIntegrationAccountTransactionsParsesPaymentsAndMarker(t *testing.T) {
	const (
		outgoingHash = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
		incomingHash = "BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB"
	)

	server := newFakeXRPLServer(t, []fakeXRPLCall{
		{
			method: "account_tx",
			assert: func(t *testing.T, params map[string]any) {
				t.Helper()
				assertStringParam(t, params, "account", integrationAccount)
				assertNumberParam(t, params, "ledger_index_min", 10)
				assertNumberParam(t, params, "ledger_index_max", -1)
				assertBoolParam(t, params, "forward", true)
				assertNumberParam(t, params, "limit", 2)
				if _, ok := params["marker"]; ok {
					t.Fatalf("first account_tx request included unexpected marker: %#v", params["marker"])
				}
			},
			result: fmt.Sprintf(`{
				"account": %q,
				"ledger_index_min": 10,
				"ledger_index_max": 14,
				"limit": 2,
				"marker": {"ledger": 11, "seq": 1},
				"transactions": [
					{
						"hash": %q,
						"ledger_index": 11,
						"tx_json": {
						"Account": %q,
						"Amount": "1000000",
						"Destination": %q,
						"TransactionType": "Payment"
						},
						"meta": {"TransactionResult": "tesSUCCESS"},
						"validated": true
					},
					{
						"hash": "CCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCC",
						"ledger_index": 12,
						"tx_json": {
							"Account": %q,
							"Amount": "999",
							"Destination": %q,
							"TransactionType": "Payment"
						},
						"validated": false
					}
				],
				"validated": true
			}`, integrationAccount, outgoingHash, integrationAccount, integrationPeer, integrationPeer, integrationAccount),
		},
		{
			method: "account_tx",
			assert: func(t *testing.T, params map[string]any) {
				t.Helper()
				assertStringParam(t, params, "account", integrationAccount)
				assertNumberParam(t, params, "ledger_index_min", 10)
				assertNumberParam(t, params, "ledger_index_max", -1)
				assertBoolParam(t, params, "forward", true)
				assertNumberParam(t, params, "limit", 2)
				marker, ok := params["marker"].(map[string]any)
				if !ok {
					t.Fatalf("marker = %#v, want object", params["marker"])
				}
				assertNumberParam(t, marker, "ledger", 11)
				assertNumberParam(t, marker, "seq", 1)
			},
			result: fmt.Sprintf(`{
				"account": %q,
				"ledger_index_min": 10,
				"ledger_index_max": 14,
				"limit": 2,
				"transactions": [
					{
						"hash": %q,
						"ledger_index": 14,
						"tx_json": {
							"Account": %q,
							"Amount": "2250000",
							"Destination": %q,
							"TransactionType": "Payment"
						},
						"meta": {"TransactionResult": "tesSUCCESS"},
						"validated": true
					}
				],
				"validated": true
			}`, integrationAccount, incomingHash, integrationPeer, integrationAccount),
		},
	})
	defer server.Close()

	client, err := New("testnet", server.URL, time.Second)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	firstPage, maxLedger, marker, err := client.AccountTransactions(context.Background(), integrationAccount, 10, 2, nil)
	if err != nil {
		t.Fatalf("AccountTransactionsAddress(first page) error = %v", err)
	}
	if maxLedger != 11 {
		t.Fatalf("first page maxLedger = %d, want 11", maxLedger)
	}
	if marker == nil {
		t.Fatal("first page marker = nil, want next page marker")
	}
	assertDomainEvents(t, firstPage, []domain.TransactionEvent{
		{
			EventID:     "11:" + outgoingHash,
			TxHash:      outgoingHash,
			Account:     integrationAccount,
			Destination: integrationPeer,
			AmountDrops: "1000000",
			Direction:   "outgoing",
			LedgerIndex: 11,
			Validated:   true,
		},
	})

	secondPage, maxLedger, marker, err := client.AccountTransactions(context.Background(), integrationAccount, 10, 2, marker)
	if err != nil {
		t.Fatalf("AccountTransactionsAddress(second page) error = %v", err)
	}
	if maxLedger != 14 {
		t.Fatalf("second page maxLedger = %d, want 14", maxLedger)
	}
	if marker != nil {
		t.Fatalf("second page marker = %#v, want nil", marker)
	}
	assertDomainEvents(t, secondPage, []domain.TransactionEvent{
		{
			EventID:     "14:" + incomingHash,
			TxHash:      incomingHash,
			Account:     integrationAccount,
			Destination: integrationAccount,
			AmountDrops: "2250000",
			Direction:   "incoming",
			LedgerIndex: 14,
			Validated:   true,
		},
	})
	server.assertDone()
}

func TestClientIntegrationAccountTransactionsSkipsValidatedPaymentWithoutTesSuccessMeta(t *testing.T) {
	const txHash = "DDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDD"
	server := newFakeXRPLServer(t, []fakeXRPLCall{
		{
			method: "account_tx",
			result: fmt.Sprintf(`{
				"account": %q,
				"ledger_index_min": 20,
				"ledger_index_max": 20,
				"limit": 1,
				"transactions": [
					{
						"hash": %q,
						"ledger_index": 20,
						"tx_json": {
							"Account": %q,
							"Amount": "1000000",
							"Destination": %q,
							"TransactionType": "Payment"
						},
						"validated": true
					}
				],
				"validated": true
			}`, integrationAccount, txHash, integrationAccount, integrationPeer),
		},
	})
	defer server.Close()

	client, err := New("testnet", server.URL, time.Second)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	events, maxLedger, marker, err := client.AccountTransactions(context.Background(), integrationAccount, 20, 1, nil)
	if err != nil {
		t.Fatalf("AccountTransactions() error = %v", err)
	}
	if len(events) != 0 {
		t.Fatalf("events len = %d, want 0 for validated tx without meta tesSUCCESS: %#v", len(events), events)
	}
	if maxLedger != 0 {
		t.Fatalf("maxLedger = %d, want 0 when no event is emitted", maxLedger)
	}
	if marker != nil {
		t.Fatalf("marker = %#v, want nil", marker)
	}
	server.assertDone()
}

func TestClientIntegrationBuildSignSubmitSubmitsBlob(t *testing.T) {
	source, err := wallet.New(crypto.ED25519())
	if err != nil {
		t.Fatalf("create wallet: %v", err)
	}
	destination, err := wallet.New(crypto.ED25519())
	if err != nil {
		t.Fatalf("create destination wallet: %v", err)
	}

	var submittedBlob string
	server := newFakeXRPLServer(t, []fakeXRPLCall{
		{
			method: "account_info",
			assert: func(t *testing.T, params map[string]any) {
				t.Helper()
				assertStringParam(t, params, "account", source.ClassicAddress.String())
				assertStringParam(t, params, "ledger_index", "current")
			},
			result: fmt.Sprintf(`{
				"account_data": {
					"Account": %q,
					"Balance": "100000000",
					"Flags": 0,
					"LedgerEntryType": "AccountRoot",
					"OwnerCount": 0,
					"PreviousTxnID": "1111111111111111111111111111111111111111111111111111111111111111",
					"PreviousTxnLgrSeq": 320,
					"Sequence": 7
				},
				"ledger_current_index": 321,
				"validated": false
			}`, source.ClassicAddress.String()),
		},
		{
			method: "server_info",
			result: `{
				"info": {
					"build_version": "2.0.0",
					"complete_ledgers": "1-321",
					"hostid": "LOCAL",
					"io_latency_ms": 1,
					"jq_trans_overflow": "0",
					"load_factor": 1,
					"pubkey_node": "node",
					"server_state": "full",
					"server_state_duration_us": "1",
					"state_accounting": {},
					"time": "2026-Jun-16 21:00:00.000000 UTC",
					"uptime": 1,
					"validated_ledger": {
						"age": 1,
						"base_fee_xrp": 0.00001,
						"hash": "2222222222222222222222222222222222222222222222222222222222222222",
						"reserve_base_xrp": 10,
						"reserve_inc_xrp": 2,
						"seq": 321
					},
					"validation_quorum": 1
				}
			}`,
		},
		minimalLedgerCall(),
		{
			method: "submit",
			assert: func(t *testing.T, params map[string]any) {
				t.Helper()
				blob, ok := params["tx_blob"].(string)
				if !ok || blob == "" {
					t.Fatalf("tx_blob missing from submit params: %#v", params)
				}
				submittedBlob = blob
				if failHard, ok := params["fail_hard"]; ok && failHard != false {
					t.Fatalf("fail_hard = %#v, want false or omitted", failHard)
				}
			},
			result: `{
				"engine_result": "tesSUCCESS",
				"engine_result_code": 0,
				"engine_result_message": "The transaction was applied.",
				"accepted": true,
				"applied": true,
				"broadcast": true,
				"kept": true,
				"queued": false,
				"open_ledger_cost": "10",
				"validated_ledger_index": 321
			}`,
		},
	})
	defer server.Close()

	client, err := New("testnet", server.URL, time.Second)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	result, err := buildSignSubmitTestXRP(t, client, source, destination.ClassicAddress.String(), "1000", false)
	if err != nil {
		t.Fatalf("build/sign/submit error = %v", err)
	}
	if submittedBlob == "" {
		t.Fatalf("expected signed blob to be submitted")
	}
	if result.TxHash == "" {
		t.Fatalf("expected local tx hash")
	}
	if result.EngineResult != "tesSUCCESS" {
		t.Fatalf("engine result = %q", result.EngineResult)
	}
	server.assertDone()
}

func TestClientIntegrationSubmitSignedXRPRejectsNonTesSuccessSubmit(t *testing.T) {
	source, err := wallet.New(crypto.ED25519())
	if err != nil {
		t.Fatalf("create wallet: %v", err)
	}
	destination, err := wallet.New(crypto.ED25519())
	if err != nil {
		t.Fatalf("create destination wallet: %v", err)
	}
	server := newFakeXRPLServer(t, []fakeXRPLCall{
		minimalAccountInfoCall(source.ClassicAddress.String()),
		minimalServerInfoCall(),
		minimalLedgerCall(),
		{
			method: "submit",
			result: `{
				"engine_result": "tecNO_DST",
				"engine_result_code": 124,
				"engine_result_message": "Destination does not exist.",
				"accepted": true,
				"applied": false,
				"broadcast": true,
				"kept": true,
				"queued": false,
				"open_ledger_cost": "10",
				"validated_ledger_index": 321
			}`,
		},
	})
	defer server.Close()

	client, err := New("testnet", server.URL, time.Second)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	_, err = buildSignSubmitTestXRP(t, client, source, destination.ClassicAddress.String(), "1000", false)
	if err == nil {
		t.Fatalf("expected non-tesSUCCESS submit to return an error")
	}
	if !strings.Contains(err.Error(), "tecNO_DST") && !strings.Contains(err.Error(), "tesSUCCESS") {
		t.Fatalf("error should include engine result context, got %v", err)
	}
	server.assertDone()
}

func TestClientIntegrationBuildSignSubmitDerivesWallet(t *testing.T) {
	source, err := wallet.New(crypto.ED25519())
	if err != nil {
		t.Fatalf("create wallet: %v", err)
	}
	destination, err := wallet.New(crypto.ED25519())
	if err != nil {
		t.Fatalf("create destination wallet: %v", err)
	}
	server := newFakeXRPLServer(t, []fakeXRPLCall{
		minimalAccountInfoCall(source.ClassicAddress.String()),
		minimalServerInfoCall(),
		minimalLedgerCall(),
		{method: "submit", result: `{
			"engine_result": "tesSUCCESS",
			"engine_result_code": 0,
			"engine_result_message": "The transaction was applied.",
			"accepted": true,
			"applied": true,
			"broadcast": true,
			"kept": true,
			"open_ledger_cost": "10",
			"validated_ledger_index": 321
		}`},
	})
	defer server.Close()

	client, err := NewFromConfig(config.Config{Network: config.NetworkTestnet, RPCURL: server.URL, RPCTimeout: time.Second})
	if err != nil {
		t.Fatalf("NewFromConfig() error = %v", err)
	}
	result, err := buildSignSubmitTestXRP(t, client, source, destination.ClassicAddress.String(), "1000", false)
	if err != nil {
		t.Fatalf("build/sign/submit error = %v", err)
	}
	if result.State != domain.TransactionSubmitted {
		t.Fatalf("state = %q", result.State)
	}
	if result.TxHash == "" {
		t.Fatalf("expected tx hash")
	}
	server.assertDone()
}

func TestClientIntegrationSubmitSignedXRPWaitsForValidatedTransaction(t *testing.T) {
	source, err := wallet.New(crypto.ED25519())
	if err != nil {
		t.Fatalf("create wallet: %v", err)
	}
	destination, err := wallet.New(crypto.ED25519())
	if err != nil {
		t.Fatalf("create destination wallet: %v", err)
	}
	const txHash = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	server := newFakeXRPLServer(t, []fakeXRPLCall{
		minimalAccountInfoCall(source.ClassicAddress.String()),
		minimalServerInfoCall(),
		minimalLedgerCall(),
		{method: "submit", result: `{
			"engine_result": "tesSUCCESS",
			"engine_result_code": 0,
			"engine_result_message": "The transaction was applied.",
			"accepted": true,
			"applied": true,
			"broadcast": true,
			"kept": true,
			"open_ledger_cost": "10",
			"validated_ledger_index": 321
		}`},
		minimalLedgerCall(),
		{
			method: "tx",
			assert: func(t *testing.T, params map[string]any) {
				t.Helper()
				if got, ok := params["transaction"].(string); !ok || got == "" {
					t.Fatalf("transaction param = %#v, want hash", params["transaction"])
				}
			},
			result: fmt.Sprintf(`{
				"date": 1,
				"hash": %q,
				"ledger_index": 322,
				"meta": {"TransactionResult": "tesSUCCESS"},
				"validated": true,
				"tx_json": {
					"Account": %q,
					"Amount": "1000",
					"Destination": %q,
					"TransactionType": "Payment"
				}
			}`, txHash, source.ClassicAddress.String(), destination.ClassicAddress.String()),
		},
	})
	defer server.Close()

	client, err := New("testnet", server.URL, time.Second)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	result, err := buildSignSubmitTestXRP(t, client, source, destination.ClassicAddress.String(), "1000", true)
	if err != nil {
		t.Fatalf("build/sign/submit wait error = %v", err)
	}
	if result.State != domain.TransactionConfirmed || !result.Validated {
		t.Fatalf("result state=%q validated=%v", result.State, result.Validated)
	}
	if result.TxHash != txHash {
		t.Fatalf("tx hash got %q want %q", result.TxHash, txHash)
	}
	server.assertDone()
}

type fakeXRPLCall struct {
	method string
	assert func(*testing.T, map[string]any)
	result string
}

func minimalAccountInfoCall(account string) fakeXRPLCall {
	return fakeXRPLCall{
		method: "account_info",
		result: fmt.Sprintf(`{
			"account_data": {
				"Account": %q,
				"Balance": "100000000",
				"Flags": 0,
				"LedgerEntryType": "AccountRoot",
				"OwnerCount": 0,
				"PreviousTxnID": "1111111111111111111111111111111111111111111111111111111111111111",
				"PreviousTxnLgrSeq": 320,
				"Sequence": 7
			},
			"ledger_current_index": 321,
			"validated": false
		}`, account),
	}
}

func minimalServerInfoCall() fakeXRPLCall {
	return fakeXRPLCall{
		method: "server_info",
		result: `{
			"info": {
				"build_version": "2.0.0",
				"complete_ledgers": "1-321",
				"hostid": "LOCAL",
				"io_latency_ms": 1,
				"jq_trans_overflow": "0",
				"load_factor": 1,
				"pubkey_node": "node",
				"server_state": "full",
				"server_state_duration_us": "1",
				"state_accounting": {},
				"time": "2026-Jun-16 21:00:00.000000 UTC",
				"uptime": 1,
				"validated_ledger": {
					"age": 1,
					"base_fee_xrp": 0.00001,
					"hash": "2222222222222222222222222222222222222222222222222222222222222222",
					"reserve_base_xrp": 10,
					"reserve_inc_xrp": 2,
					"seq": 321
				},
				"validation_quorum": 1
			}
		}`,
	}
}

func minimalLedgerCall() fakeXRPLCall {
	return fakeXRPLCall{
		method: "ledger",
		assert: func(t *testing.T, params map[string]any) {
			t.Helper()
			assertStringParam(t, params, "ledger_index", "validated")
		},
		result: `{
			"ledger": {
				"ledger_hash": "3333333333333333333333333333333333333333333333333333333333333333",
				"ledger_index": 321
			},
			"ledger_hash": "3333333333333333333333333333333333333333333333333333333333333333",
			"ledger_index": 321,
			"validated": true
		}`,
	}
}

type fakeXRPLServer struct {
	*httptest.Server
	t     *testing.T
	mu    sync.Mutex
	calls []fakeXRPLCall
}

func newFakeXRPLServer(t *testing.T, calls []fakeXRPLCall) *fakeXRPLServer {
	t.Helper()
	fake := &fakeXRPLServer{
		t:     t,
		calls: append([]fakeXRPLCall(nil), calls...),
	}
	fake.Server = httptest.NewServer(http.HandlerFunc(fake.handle))
	return fake
}

func (s *fakeXRPLServer) handle(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		s.t.Errorf("method = %s, want POST", r.Method)
		return
	}

	var req struct {
		Method string           `json:"method"`
		Params []map[string]any `json:"params"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		s.t.Errorf("decode request: %v", err)
		return
	}

	s.mu.Lock()
	if len(s.calls) == 0 {
		s.mu.Unlock()
		http.Error(w, "unexpected request", http.StatusInternalServerError)
		s.t.Errorf("unexpected XRPL request: %#v", req)
		return
	}
	call := s.calls[0]
	s.calls = s.calls[1:]
	s.mu.Unlock()

	if req.Method != call.method {
		http.Error(w, "unexpected method", http.StatusInternalServerError)
		s.t.Errorf("method = %q, want %q", req.Method, call.method)
		return
	}
	if len(req.Params) != 1 {
		http.Error(w, "unexpected params", http.StatusInternalServerError)
		s.t.Errorf("params len = %d, want 1", len(req.Params))
		return
	}
	if call.assert != nil {
		call.assert(s.t, req.Params[0])
	}

	w.Header().Set("Content-Type", "application/json")
	_, _ = fmt.Fprintf(w, `{"result":%s}`, call.result)
}

func (s *fakeXRPLServer) assertDone() {
	s.t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.calls) != 0 {
		s.t.Fatalf("fake XRPL server has %d unconsumed calls", len(s.calls))
	}
}

func assertStringParam(t *testing.T, params map[string]any, key, want string) {
	t.Helper()
	got, ok := params[key].(string)
	if !ok {
		t.Fatalf("%s = %#v, want string %q", key, params[key], want)
	}
	if got != want {
		t.Fatalf("%s = %q, want %q", key, got, want)
	}
}

func assertBoolParam(t *testing.T, params map[string]any, key string, want bool) {
	t.Helper()
	got, ok := params[key].(bool)
	if !ok {
		t.Fatalf("%s = %#v, want bool %t", key, params[key], want)
	}
	if got != want {
		t.Fatalf("%s = %t, want %t", key, got, want)
	}
}

func assertNumberParam(t *testing.T, params map[string]any, key string, want float64) {
	t.Helper()
	got, ok := params[key].(float64)
	if !ok {
		t.Fatalf("%s = %#v, want number %v", key, params[key], want)
	}
	if got != want {
		t.Fatalf("%s = %v, want %v", key, got, want)
	}
}

func assertDomainEvents(t *testing.T, got, want []domain.TransactionEvent) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("events len = %d, want %d: %#v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("events[%d] = %#v, want %#v", i, got[i], want[i])
		}
	}
}
