package xrplclient

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	addresscodec "github.com/Peersyst/xrpl-go/address-codec"
	commonxrpl "github.com/Peersyst/xrpl-go/xrpl/common"
	"github.com/Peersyst/xrpl-go/xrpl/faucet"
	"github.com/Peersyst/xrpl-go/xrpl/queries/account"
	"github.com/Peersyst/xrpl-go/xrpl/queries/common"
	"github.com/Peersyst/xrpl-go/xrpl/rpc"
	"github.com/Peersyst/xrpl-go/xrpl/transaction"
	txtypes "github.com/Peersyst/xrpl-go/xrpl/transaction/types"
	"github.com/Peersyst/xrpl-go/xrpl/wallet"

	"ripple-as-a-service/internal/config"
	"ripple-as-a-service/internal/domain"
)

type Client struct {
	rpc *rpc.Client
}

type TransactionEvent struct {
	EventID     string `json:"event_id"`
	TxHash      string `json:"tx_hash"`
	Account     string `json:"account"`
	Destination string `json:"destination,omitempty"`
	AmountDrops string `json:"amount_drops,omitempty"`
	Direction   string `json:"direction"`
	LedgerIndex uint64 `json:"ledger_index"`
	Validated   bool   `json:"validated"`
}

type SendResult struct {
	Hash                string
	EngineResult        string
	EngineResultMessage string
	Validated           bool
	LedgerIndex         uint64
}

func New(network, rpcURL string, timeout time.Duration) (*Client, error) {
	fp, err := faucetProvider(network)
	if err != nil {
		return nil, err
	}
	cfg, err := rpc.NewClientConfig(
		rpcURL,
		rpc.WithTimeout(timeout),
		rpc.WithFaucetProvider(fp),
		rpc.WithMaxFeeXRP(0.0002),
		rpc.WithFeeCushion(1.5),
		rpc.WithMaxRetries(20),
		rpc.WithRetryDelay(1*time.Second),
	)
	if err != nil {
		return nil, fmt.Errorf("create XRPL RPC config: %w", err)
	}
	return &Client{rpc: rpc.NewClient(cfg)}, nil
}

func faucetProvider(network string) (commonxrpl.FaucetProvider, error) {
	switch strings.ToLower(network) {
	case config.NetworkTestnet:
		return faucet.NewTestnetFaucetProvider(), nil
	case config.NetworkDevnet:
		return faucet.NewDevnetFaucetProvider(), nil
	case "mainnet", "xrpl", "production", "prod":
		return nil, fmt.Errorf("mainnet faucet is not supported")
	default:
		return nil, fmt.Errorf("unsupported network %q", network)
	}
}

func NewFromConfig(cfg config.Config) (*Client, error) {
	return New(cfg.Network, cfg.RPCURL, cfg.RPCTimeout)
}

func (c *Client) Fund(ctx context.Context, address string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !addresscodec.IsValidClassicAddress(address) {
		return fmt.Errorf("invalid classic XRPL address")
	}
	w := wallet.Wallet{ClassicAddress: txtypes.Address(address)}
	if err := c.rpc.FundWallet(&w); err != nil {
		return fmt.Errorf("fund wallet through faucet: %w", err)
	}
	return nil
}

func (c *Client) BalanceDrops(ctx context.Context, address string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return c.balanceDrops(address)
}

func (c *Client) balanceDrops(address string) (string, error) {
	if !addresscodec.IsValidClassicAddress(address) {
		return "", fmt.Errorf("invalid classic XRPL address")
	}
	res, err := c.rpc.GetAccountInfo(&account.InfoRequest{
		Account:     txtypes.Address(address),
		LedgerIndex: common.Validated,
		Strict:      true,
	})
	if err != nil {
		return "", fmt.Errorf("get account info: %w", err)
	}
	return res.AccountData.Balance.String(), nil
}

func (c *Client) BuildXRPPayment(ctx context.Context, sourceAddress, destination, amountDrops string) (domain.UnsignedPayment, error) {
	if err := ctx.Err(); err != nil {
		return domain.UnsignedPayment{}, err
	}
	return c.buildXRPPayment(sourceAddress, destination, amountDrops)
}

func (c *Client) buildXRPPayment(sourceAddress, destination, amountDrops string) (domain.UnsignedPayment, error) {
	if !addresscodec.IsValidClassicAddress(sourceAddress) {
		return domain.UnsignedPayment{}, fmt.Errorf("invalid source classic XRPL address")
	}
	if !addresscodec.IsValidClassicAddress(destination) {
		return domain.UnsignedPayment{}, fmt.Errorf("invalid destination classic XRPL address")
	}
	drops, err := strconv.ParseUint(amountDrops, 10, 64)
	if err != nil || drops == 0 {
		return domain.UnsignedPayment{}, fmt.Errorf("invalid amount in drops")
	}
	payment := transaction.Payment{
		BaseTx: transaction.BaseTx{
			Account: txtypes.Address(sourceAddress),
		},
		Amount:      txtypes.XRPCurrencyAmount(drops),
		Destination: txtypes.Address(destination),
	}
	flat := payment.Flatten()
	if err := c.rpc.Autofill(&flat); err != nil {
		return domain.UnsignedPayment{}, fmt.Errorf("autofill XRPL payment: %w", err)
	}
	fields := make(map[string]any, len(flat))
	for key, value := range flat {
		fields[key] = value
	}
	return domain.UnsignedPayment{Fields: fields}, nil
}

func (c *Client) SubmitSignedXRP(ctx context.Context, payment domain.SignedPayment, wait bool) (domain.PaymentResult, error) {
	if err := ctx.Err(); err != nil {
		return domain.PaymentResult{}, err
	}
	result, err := c.submitSignedXRP(payment, wait)
	if err != nil {
		if result.Hash != "" || result.EngineResult != "" {
			return paymentResultFromSendResult(result, domain.TransactionFailed), err
		}
		return domain.PaymentResult{}, err
	}
	state := domain.TransactionSubmitted
	if result.Validated {
		state = domain.TransactionConfirmed
	}
	return paymentResultFromSendResult(result, state), nil
}

func (c *Client) submitSignedXRP(payment domain.SignedPayment, wait bool) (SendResult, error) {
	if payment.Blob == "" {
		return SendResult{}, fmt.Errorf("signed XRPL payment blob is required")
	}
	if wait {
		res, err := c.rpc.SubmitTxBlobAndWait(payment.Blob, false)
		if err != nil {
			return SendResult{}, fmt.Errorf("submit and wait XRPL payment: %w", err)
		}
		hash := res.Hash.String()
		engineResult := res.Meta.AsTxObjMeta().TransactionResult
		if engineResult == "" {
			engineResult = "unknown"
		}
		result := SendResult{Hash: hash, EngineResult: engineResult, Validated: res.Validated && isXRPLSuccess(engineResult), LedgerIndex: uint64(res.LedgerIndex.Uint32())}
		if !isXRPLSuccess(engineResult) {
			return result, fmt.Errorf("validated XRPL payment failed with result %s", engineResult)
		}
		return result, nil
	}
	res, err := c.rpc.SubmitTxBlob(payment.Blob, false)
	if err != nil {
		return SendResult{}, fmt.Errorf("submit XRPL payment: %w", err)
	}
	result := SendResult{
		Hash:                payment.Hash,
		EngineResult:        res.EngineResult,
		EngineResultMessage: res.EngineResultMessage,
		Validated:           false,
		LedgerIndex:         uint64(res.ValidatedLedgerIndex.Uint32()),
	}
	if !isXRPLSuccess(res.EngineResult) {
		return result, fmt.Errorf("XRPL payment submission rejected with result %s: %s", res.EngineResult, res.EngineResultMessage)
	}
	return result, nil
}

func paymentResultFromSendResult(result SendResult, state domain.TransactionState) domain.PaymentResult {
	return domain.PaymentResult{
		TxHash:       result.Hash,
		State:        state,
		EngineResult: result.EngineResult,
		Validated:    result.Validated,
	}
}

func (c *Client) AccountTransactions(ctx context.Context, address string, minLedger uint64, limit int, marker any) ([]domain.TransactionEvent, uint64, any, error) {
	if err := ctx.Err(); err != nil {
		return nil, 0, nil, err
	}
	events, maxLedger, next, err := c.accountTransactions(address, minLedger, limit, marker)
	if err != nil {
		return nil, 0, nil, err
	}
	domainEvents := make([]domain.TransactionEvent, 0, len(events))
	for _, event := range events {
		domainEvents = append(domainEvents, domain.TransactionEvent(event))
	}
	return domainEvents, maxLedger, next, nil
}

func (c *Client) accountTransactions(address string, minLedger uint64, limit int, marker any) ([]TransactionEvent, uint64, any, error) {
	if !addresscodec.IsValidClassicAddress(address) {
		return nil, 0, nil, fmt.Errorf("invalid classic XRPL address")
	}
	maxInt := uint64(^uint(0) >> 1)
	if minLedger > maxInt {
		return nil, 0, nil, fmt.Errorf("minimum ledger index is too large")
	}
	req := &account.TransactionsRequest{
		Account:        txtypes.Address(address),
		LedgerIndexMin: int(minLedger),
		LedgerIndexMax: -1,
		Forward:        true,
		Limit:          limit,
		Marker:         marker,
	}
	res, err := c.rpc.GetAccountTransactions(req)
	if err != nil {
		return nil, 0, nil, fmt.Errorf("get account transactions: %w", err)
	}
	events := make([]TransactionEvent, 0, len(res.Transactions))
	var maxLedger uint64
	for _, tx := range res.Transactions {
		if !tx.Validated {
			continue
		}
		if !isXRPLSuccess(tx.Meta.TransactionResult) {
			continue
		}
		event := eventFromAccountTx(address, tx)
		if event.TxHash == "" {
			continue
		}
		if event.LedgerIndex > maxLedger {
			maxLedger = event.LedgerIndex
		}
		events = append(events, event)
	}
	return events, maxLedger, res.Marker, nil
}

func eventFromAccountTx(accountAddress string, tx account.Transaction) TransactionEvent {
	txJSON := tx.Tx
	hash := string(tx.Hash)
	if hash == "" {
		if h, ok := txJSON["hash"].(string); ok {
			hash = h
		}
	}
	event := TransactionEvent{
		EventID:     fmt.Sprintf("%d:%s", tx.LedgerIndex, hash),
		TxHash:      hash,
		Account:     accountAddress,
		LedgerIndex: tx.LedgerIndex,
		Validated:   tx.Validated,
		Direction:   "unknown",
	}
	if typ, _ := txJSON["TransactionType"].(string); typ != "Payment" {
		return TransactionEvent{}
	}
	src, _ := txJSON["Account"].(string)
	dst, _ := txJSON["Destination"].(string)
	amount, ok := txJSON["Amount"].(string)
	if !ok || amount == "" {
		return TransactionEvent{}
	}
	event.Destination = dst
	if src == accountAddress {
		event.Direction = "outgoing"
	} else if dst == accountAddress {
		event.Direction = "incoming"
	}
	event.AmountDrops = amount
	return event
}

func isXRPLSuccess(engineResult string) bool {
	return strings.EqualFold(engineResult, "tesSUCCESS")
}
