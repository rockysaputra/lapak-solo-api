package payment

import (
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"gorm.io/gorm"
	"lapak-solo/api-go/internal/config"
	"lapak-solo/api-go/internal/model"
)

// Sentinel errors — handler maps these to HTTP status codes.
var (
	ErrUnauthorized = errors.New("unauthorized")
	ErrBadPayload   = errors.New("bad payload")
)

type Service struct {
	db  *gorm.DB
	cfg *config.Config
}

func NewService(db *gorm.DB, cfg *config.Config) *Service {
	return &Service{db: db, cfg: cfg}
}

type xenditPayload struct {
	// Xendit invoice webhook sends the external_id value in the "id" field.
	ID         string `json:"id"`
	ExternalID string `json:"external_id"`
	Status     string `json:"status"`
}

// HandleWebhook verifies the Xendit callback token, parses the payload, and
// executes the appropriate order/payment state transition.
// Returns a result string on success, or a sentinel error on auth/parse failure.
func (s *Service) HandleWebhook(callbackToken, rawBody string) (string, error) {
	// 1. Constant-time token verification. When Xendit isn't configured we run
	//    the dev MockProvider, whose callback token is the literal "mock".
	expectedToken := s.cfg.XenditCallbackToken
	if s.cfg.XenditAPIKey == "" {
		expectedToken = "mock"
	}
	expected := []byte(expectedToken)
	got := []byte(callbackToken)
	if subtle.ConstantTimeCompare(expected, got) != 1 {
		return "", ErrUnauthorized
	}

	// 2. Parse Xendit JSON payload.
	var payload xenditPayload
	if err := json.Unmarshal([]byte(rawBody), &payload); err != nil {
		return "", ErrBadPayload
	}

	// Prefer explicit external_id; fall back to id field.
	externalID := payload.ExternalID
	if externalID == "" {
		externalID = payload.ID
	}
	if externalID == "" {
		return "unknown payment", nil
	}

	// 3. Find payment by external_id — no tenant filter on initial lookup
	//    because Xendit webhooks don't carry tenant info.
	var pay model.Payment
	if err := s.db.Raw(
		"SELECT * FROM payments WHERE external_id = ? LIMIT 1", externalID,
	).Scan(&pay).Error; err != nil {
		return "", err
	}
	if pay.ID == "" {
		return "unknown payment", nil
	}

	// 4. Find the order scoped to the payment's tenant.
	var order model.Order
	if err := s.db.Raw(
		"SELECT * FROM orders WHERE id = ? AND tenant_id = ? LIMIT 1",
		pay.OrderID, pay.TenantID,
	).Scan(&order).Error; err != nil {
		return "", err
	}
	if order.ID == "" {
		return "ok", nil
	}

	// 5. Decide transition.
	decision := decideWebhook(order.Status, payload.Status)
	if decision == "ignore" {
		return "ignore", nil
	}

	now := time.Now().UTC()

	// 6. Execute state transition inside a DB transaction.
	if err := s.db.Transaction(func(tx *gorm.DB) error {
		if decision == "to_paid" {
			if err := tx.Exec(
				"UPDATE orders SET status = 'PAID', updated_at = ? WHERE id = ?",
				now, order.ID,
			).Error; err != nil {
				return err
			}
			if err := tx.Exec(
				"UPDATE payments SET status = 'PAID', paid_at = ?, updated_at = ? WHERE id = ?",
				now, now, pay.ID,
			).Error; err != nil {
				return err
			}
			// Update customer aggregate stats if customer_id is present.
			if order.CustomerID != "" {
				if err := tx.Exec(
					`UPDATE customers
					    SET total_orders  = total_orders + 1,
					        total_spent   = total_spent + ?,
					        last_order_at = ?
					  WHERE id = ? AND tenant_id = ?`,
					order.TotalAmount, now, order.CustomerID, pay.TenantID,
				).Error; err != nil {
					return err
				}
			}
		} else { // to_expired
			if err := tx.Exec(
				"UPDATE orders SET status = 'EXPIRED', updated_at = ? WHERE id = ?",
				now, order.ID,
			).Error; err != nil {
				return err
			}
			if err := tx.Exec(
				"UPDATE payments SET status = 'EXPIRED', updated_at = ? WHERE id = ?",
				now, pay.ID,
			).Error; err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return "", err
	}

	if decision == "to_paid" {
		return "PAID", nil
	}
	return "EXPIRED", nil
}

// decideWebhook returns "to_paid", "to_expired", or "ignore".
func decideWebhook(orderStatus, xenditStatus string) string {
	if orderStatus != "PENDING_PAYMENT" {
		return "ignore"
	}
	switch xenditStatus {
	case "PAID":
		return "to_paid"
	case "EXPIRED":
		return "to_expired"
	default:
		return "ignore"
	}
}

// --- Xendit InvoiceCreator ---

type XenditClient struct {
	apiKey string
}

func NewXenditClient(apiKey string) *XenditClient {
	return &XenditClient{apiKey: apiKey}
}

type xenditInvoiceReq struct {
	ExternalID     string   `json:"external_id"`
	Amount         int64    `json:"amount"`
	Description    string   `json:"description"`
	PaymentMethods []string `json:"payment_methods"`
}

type xenditInvoiceResp struct {
	ID         string  `json:"id"`
	InvoiceURL *string `json:"invoice_url"`
}

func (x *XenditClient) CreateInvoice(req interface{ GetOrderID() string; GetOrderNumber() string; GetAmount() int64; GetPayerName() string }) (*xenditInvoiceResp, error) {
	return nil, errors.New("use CreateXenditInvoice")
}

// CreateXenditInvoice calls the Xendit API and returns external_id + optional qrisUrl.
func (s *Service) CreateXenditInvoice(orderID, orderNumber string, amount int64, payerName string) (externalID string, qrisUrl *string, err error) {
	if s.cfg.XenditAPIKey == "" {
		return "", nil, fmt.Errorf("XENDIT_API_KEY not configured")
	}
	body, _ := json.Marshal(xenditInvoiceReq{
		ExternalID:     orderID,
		Amount:         amount,
		Description:    orderNumber,
		PaymentMethods: []string{"QRIS"},
	})
	req, err := http.NewRequest(http.MethodPost, "https://api.xendit.co/v2/invoices", strings.NewReader(string(body)))
	if err != nil {
		return "", nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	creds := base64.StdEncoding.EncodeToString([]byte(s.cfg.XenditAPIKey + ":"))
	req.Header.Set("Authorization", "Basic "+creds)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", nil, fmt.Errorf("xendit request: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		return "", nil, fmt.Errorf("xendit %d: %s", resp.StatusCode, string(raw))
	}
	var result xenditInvoiceResp
	if err := json.Unmarshal(raw, &result); err != nil {
		return "", nil, fmt.Errorf("xendit parse: %w", err)
	}
	return result.ID, result.InvoiceURL, nil
}
