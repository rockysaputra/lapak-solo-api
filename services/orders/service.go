package orders

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
	"lapak-solo/api-go/internal/model"
	"lapak-solo/api-go/internal/obs"
)

// OrderStatus type alias for string constants.
type OrderStatus = string

const (
	StatusPendingPayment      OrderStatus = "PENDING_PAYMENT"
	StatusWaitingPaymentConf  OrderStatus = "WAITING_PAYMENT_CONFIRMATION"
	StatusPaid                OrderStatus = "PAID"
	StatusPacking             OrderStatus = "PACKING"
	StatusShipped             OrderStatus = "SHIPPED"
	StatusCompleted           OrderStatus = "COMPLETED"
	StatusCancelled           OrderStatus = "CANCELLED"
	StatusExpired             OrderStatus = "EXPIRED"
)

// TRANSITIONS defines valid state-machine edges.
var TRANSITIONS = map[string][]string{
	StatusPendingPayment:     {StatusWaitingPaymentConf, StatusPaid, StatusExpired, StatusCancelled},
	StatusWaitingPaymentConf: {StatusPaid, StatusPendingPayment, StatusCancelled},
	StatusPaid:               {StatusPacking, StatusCancelled},
	StatusPacking:            {StatusShipped, StatusCancelled},
	StatusShipped:            {StatusCompleted},
	StatusCompleted:          {},
	StatusCancelled:          {},
	StatusExpired:            {},
}

// --- GORM models scoped to actual DB schema ---

// Order maps to the orders table with exact column names.
type Order struct {
	ID              string     `gorm:"type:uuid;primaryKey" json:"id"`
	TenantID        string     `gorm:"column:tenant_id" json:"tenantId"`
	CustomerID      *string    `gorm:"column:customer_id" json:"customerId"`
	Status          string     `gorm:"column:status" json:"status"`
	OrderNumber     string     `gorm:"column:order_number" json:"orderNumber"`
	TotalAmount     int64      `gorm:"column:total_amount" json:"totalAmount"`
	BuyerName       string     `gorm:"column:buyer_name" json:"buyerName"`
	BuyerPhone      string     `gorm:"column:buyer_phone" json:"buyerPhone"`
	BuyerAddress    string     `gorm:"column:buyer_address" json:"buyerAddress"`
	BuyerCity       string     `gorm:"column:buyer_city" json:"buyerCity"`
	BuyerProvince   string     `gorm:"column:buyer_province" json:"buyerProvince"`
	BuyerPostalCode string     `gorm:"column:buyer_postal_code" json:"buyerPostalCode"`
	SubtotalAmount  int64      `gorm:"column:subtotal_amount" json:"subtotalAmount"`
	ShippingCost    int64      `gorm:"column:shipping_cost" json:"shippingCost"`
	DiscountAmount  int64      `gorm:"column:discount_amount" json:"discountAmount"`
	CourierName     *string    `gorm:"column:courier_name" json:"courierName"`
	CourierService  *string    `gorm:"column:courier_service" json:"courierService"`
	TrackingNumber  *string    `gorm:"column:tracking_number" json:"trackingNumber"`
	ShippedAt       *time.Time `gorm:"column:shipped_at" json:"shippedAt"`
	CompletedAt     *time.Time `gorm:"column:completed_at" json:"completedAt"`
	CreatedAt       time.Time  `gorm:"column:created_at" json:"createdAt"`
	UpdatedAt       time.Time  `gorm:"column:updated_at" json:"updatedAt"`
}

// OrderItem maps to the order_items table.
type OrderItem struct {
	ID          string  `gorm:"type:uuid;primaryKey" json:"id"`
	TenantID    string  `gorm:"column:tenant_id" json:"tenantId"`
	OrderID     string  `gorm:"column:order_id" json:"orderId"`
	ProductID   *string `gorm:"column:product_id" json:"productId"`
	VariantID   *string `gorm:"column:variant_id" json:"variantId"`
	ProductName string  `gorm:"column:product_name" json:"productName"`
	VariantName *string `gorm:"column:variant_name" json:"variantName"`
	UnitPrice   int64   `gorm:"column:unit_price" json:"unitPrice"`
	Quantity    int     `gorm:"column:quantity" json:"quantity"`
	TotalPrice  int64   `gorm:"column:total_price" json:"totalPrice"`
}

// Payment re-uses the shared model but aliases for clarity.
type Payment = model.Payment

// OrderWithDetails bundles an order with its items and payment.
type OrderWithDetails struct {
	Order   Order       `json:"order"`
	Items   []OrderItem `json:"items"`
	Payment *Payment    `json:"payment"`
}

// PagedOrders is the result of ListPaged.
type PagedOrders struct {
	Data     []Order `json:"data"`
	Total    int64   `json:"total"`
	Page     int     `json:"page"`
	PageSize int     `json:"pageSize"`
}

type Service struct {
	db *gorm.DB
}

func NewService(db *gorm.DB) *Service {
	return &Service{db: db}
}

// ListPaged returns a paginated list of orders filtered by tenant, optional status and search query.
func (s *Service) ListPaged(tenantID string, q, status *string, page, pageSize int) (*PagedOrders, error) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 20
	}
	offset := (page - 1) * pageSize

	db := s.db.Table("orders").Where("tenant_id = ?", tenantID)

	if status != nil && *status != "" {
		db = db.Where("status = ?", *status)
	}
	if q != nil && *q != "" {
		pattern := "%" + *q + "%"
		db = db.Where("order_number ILIKE ? OR buyer_name ILIKE ?", pattern, pattern)
	}

	var total int64
	if err := db.Count(&total).Error; err != nil {
		return nil, fmt.Errorf("orders count: %w", err)
	}

	var orders []Order
	if err := db.Order("created_at DESC").Limit(pageSize).Offset(offset).Find(&orders).Error; err != nil {
		return nil, fmt.Errorf("orders list: %w", err)
	}

	return &PagedOrders{
		Data:     orders,
		Total:    total,
		Page:     page,
		PageSize: pageSize,
	}, nil
}

// GetWithItems returns a single order with its items and payment.
func (s *Service) GetWithItems(tenantID, id string) (*OrderWithDetails, error) {
	var order Order
	if err := s.db.Table("orders").
		Where("id = ? AND tenant_id = ?", id, tenantID).
		First(&order).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, gorm.ErrRecordNotFound
		}
		return nil, fmt.Errorf("get order: %w", err)
	}

	var items []OrderItem
	if err := s.db.Table("order_items").Where("order_id = ? AND tenant_id = ?", id, tenantID).Find(&items).Error; err != nil {
		return nil, fmt.Errorf("get order items: %w", err)
	}

	var payment Payment
	var paymentPtr *Payment
	if err := s.db.Table("payments").Where("order_id = ? AND tenant_id = ?", id, tenantID).First(&payment).Error; err == nil {
		paymentPtr = &payment
	}

	return &OrderWithDetails{
		Order:   order,
		Items:   items,
		Payment: paymentPtr,
	}, nil
}

// CanTransition returns true if the from→to transition is valid.
func (s *Service) CanTransition(from, to string) bool {
	targets, ok := TRANSITIONS[from]
	if !ok {
		return false
	}
	for _, t := range targets {
		if t == to {
			return true
		}
	}
	return false
}

// Transition validates and applies a status transition. extra may supply
// additional column updates (courier_name, tracking_number, shipped_at, completed_at).
func (s *Service) Transition(tenantID, id string, to OrderStatus, extra map[string]interface{}) error {
	var order Order
	if err := s.db.Table("orders").
		Where("id = ? AND tenant_id = ?", id, tenantID).
		First(&order).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return gorm.ErrRecordNotFound
		}
		return fmt.Errorf("load order: %w", err)
	}

	if !s.CanTransition(order.Status, to) {
		return fmt.Errorf("invalid transition from %s to %s", order.Status, to)
	}

	updates := map[string]interface{}{
		"status":     to,
		"updated_at": time.Now().UTC(),
	}
	for k, v := range extra {
		updates[k] = v
	}

	// Cancelling / expiring an order returns any tracked stock it reserved.
	if to == StatusCancelled || to == StatusExpired {
		return s.db.Transaction(func(tx *gorm.DB) error {
			if err := tx.Table("orders").Where("id = ? AND tenant_id = ?", id, tenantID).Updates(updates).Error; err != nil {
				return fmt.Errorf("update order status: %w", err)
			}
			return restoreStock(tx, tenantID, id)
		})
	}

	if err := s.db.Table("orders").Where("id = ? AND tenant_id = ?", id, tenantID).Updates(updates).Error; err != nil {
		return fmt.Errorf("update order status: %w", err)
	}
	return nil
}

// restoreStock returns reserved inventory for a cancelled/expired order's items,
// but only for products that track stock (untracked products never decremented).
// Runs inside the caller's transaction.
func restoreStock(tx *gorm.DB, tenantID, orderID string) error {
	type it struct {
		ProductID *string `gorm:"column:product_id"`
		VariantID *string `gorm:"column:variant_id"`
		Quantity  int     `gorm:"column:quantity"`
	}
	var items []it
	if err := tx.Raw(
		`SELECT product_id, variant_id, quantity FROM order_items WHERE order_id = ? AND tenant_id = ?`,
		orderID, tenantID,
	).Scan(&items).Error; err != nil {
		return err
	}
	for _, i := range items {
		if i.ProductID == nil || *i.ProductID == "" {
			continue
		}
		var track bool
		tx.Raw("SELECT track_stock FROM products WHERE id = ? AND tenant_id = ?", *i.ProductID, tenantID).Scan(&track)
		if !track {
			continue
		}
		if i.VariantID != nil && *i.VariantID != "" {
			if err := tx.Exec(`UPDATE product_variants SET stock = stock + ?, updated_at = now() WHERE id = ? AND tenant_id = ?`,
				i.Quantity, *i.VariantID, tenantID).Error; err != nil {
				return err
			}
		} else {
			if err := tx.Exec(`UPDATE products SET stock = stock + ?, updated_at = now() WHERE id = ? AND tenant_id = ?`,
				i.Quantity, *i.ProductID, tenantID).Error; err != nil {
				return err
			}
		}
	}
	return nil
}

// --- Checkout ---

type CartLine struct {
	ProductID string  `json:"productId"`
	Quantity  int     `json:"quantity"`
	VariantID *string `json:"variantId"`
}

type BuyerInfo struct {
	Name       string  `json:"name"`
	Phone      string  `json:"phone"`
	Address    *string `json:"address"`
	City       *string `json:"city"`
	Province   *string `json:"province"`
	PostalCode *string `json:"postalCode"`
}

type CheckoutResult struct {
	OrderID     string  `json:"orderId"`
	OrderNumber string  `json:"orderNumber"`
	Total       int64   `json:"total"`
	QRISUrl     *string `json:"qrisUrl"`
}

type checkoutProduct struct {
	ID         string `gorm:"column:id"`
	Name       string `gorm:"column:name"`
	Price      int64  `gorm:"column:price"`
	Status     string `gorm:"column:status"`
	Stock      int    `gorm:"column:stock"`
	TrackStock bool   `gorm:"column:track_stock"`
}

type checkoutVariant struct {
	ID          string `gorm:"column:id"`
	ProductID   string `gorm:"column:product_id"`
	VariantName string `gorm:"column:variant_name"`
	Price       int64  `gorm:"column:price"`
	Stock       int    `gorm:"column:stock"`
}

// InvoiceRequest and result for the payment provider.
type InvoiceRequest struct {
	OrderID     string
	OrderNumber string
	Amount      int64
	PayerName   string
}

type InvoiceResult struct {
	ExternalID string
	QRISUrl    *string
}

// InvoiceCreator abstracts the payment provider call.
type InvoiceCreator interface {
	CreateInvoice(req InvoiceRequest) (*InvoiceResult, error)
	Name() string
}

// MockInvoiceProvider is the dev payment provider used when Xendit isn't
// configured. Mirrors the TS MockProvider: external_id "mock_<orderId>",
// qrisUrl "/mock-pay/<orderId>". The mock webhook accepts callback token "mock".
type MockInvoiceProvider struct{}

func (MockInvoiceProvider) Name() string { return "mock" }

func (MockInvoiceProvider) CreateInvoice(req InvoiceRequest) (*InvoiceResult, error) {
	qris := "/mock-pay/" + req.OrderID
	return &InvoiceResult{ExternalID: "mock_" + req.OrderID, QRISUrl: &qris}, nil
}

func generateOrderNumber(t time.Time) string {
	b := make([]byte, 3)
	rand.Read(b)
	suffix := strings.ToUpper(hex.EncodeToString(b))
	return fmt.Sprintf("INV-%04d%02d%02d-%s", t.UTC().Year(), t.UTC().Month(), t.UTC().Day(), suffix)
}

// Checkout creates an order from a cart. Prices read server-side — never trust client amounts.
func (s *Service) Checkout(tenantID string, cart []CartLine, buyer BuyerInfo, shippingCost int64, paymentMethod, courierName, courierService string, reorderLinkID *string, provider InvoiceCreator) (*CheckoutResult, error) {
	if len(cart) == 0 {
		return nil, errors.New("keranjang kosong")
	}
	if shippingCost < 0 {
		return nil, errors.New("ongkir tidak valid")
	}

	// Load live products.
	ids := make([]string, 0, len(cart))
	for _, c := range cart {
		ids = append(ids, c.ProductID)
	}
	var liveProducts []checkoutProduct
	s.db.Table("products").
		Select("id, name, price, status, stock, track_stock").
		Where("tenant_id = ? AND id IN ?", tenantID, ids).
		Find(&liveProducts)
	byID := make(map[string]checkoutProduct, len(liveProducts))
	for _, p := range liveProducts {
		byID[p.ID] = p
	}

	// Load live variants.
	variantIDs := make([]string, 0)
	for _, c := range cart {
		if c.VariantID != nil {
			variantIDs = append(variantIDs, *c.VariantID)
		}
	}
	variantByID := make(map[string]checkoutVariant)
	if len(variantIDs) > 0 {
		var liveVariants []checkoutVariant
		s.db.Table("product_variants").
			Select("id, product_id, variant_name, price, stock").
			Where("tenant_id = ? AND id IN ?", tenantID, variantIDs).
			Find(&liveVariants)
		for _, v := range liveVariants {
			variantByID[v.ID] = v
		}
	}

	type itemLine struct {
		ProductID   string
		VariantID   *string
		ProductName string
		VariantName *string
		UnitPrice   int64
		Quantity    int
		TotalPrice  int64
	}
	lines := make([]itemLine, 0, len(cart))
	for _, c := range cart {
		p, ok := byID[c.ProductID]
		if !ok || p.Status != "ACTIVE" {
			return nil, fmt.Errorf("produk tidak tersedia: %s", c.ProductID)
		}
		if c.Quantity <= 0 {
			return nil, errors.New("jumlah tidak valid")
		}
		line := itemLine{ProductID: p.ID, ProductName: p.Name, Quantity: c.Quantity}
		if c.VariantID != nil {
			v, ok := variantByID[*c.VariantID]
			if !ok || v.ProductID != p.ID {
				return nil, fmt.Errorf("varian tidak tersedia: %s", *c.VariantID)
			}
			vName := v.VariantName
			line.VariantID = c.VariantID
			line.VariantName = &vName
			line.UnitPrice = v.Price
		} else {
			line.UnitPrice = p.Price
		}
		line.TotalPrice = line.UnitPrice * int64(c.Quantity)
		lines = append(lines, line)
	}

	var subtotal int64
	for _, l := range lines {
		subtotal += l.TotalPrice
	}

	// Reorder incentive: when this checkout is attributed to a reorder link,
	// apply the tenant's returning-buyer discount to the subtotal (not shipping).
	var discount int64
	if reorderLinkID != nil {
		var pct int
		s.db.Raw("SELECT reorder_discount_pct FROM tenants WHERE id = ? LIMIT 1", tenantID).Scan(&pct)
		if pct > 100 {
			pct = 100
		}
		if pct > 0 {
			discount = subtotal * int64(pct) / 100
		}
	}
	total := subtotal - discount + shippingCost

	now := time.Now().UTC()
	orderNumber := generateOrderNumber(now)

	type createdOrder struct {
		ID          string
		OrderNumber string
	}
	var created createdOrder

	err := s.db.Transaction(func(tx *gorm.DB) error {
		// Upsert customer by phone+tenantId.
		var custID string
		tx.Raw(`
			INSERT INTO customers (id, tenant_id, name, phone)
			VALUES (gen_random_uuid(), ?, ?, ?)
			ON CONFLICT (tenant_id, phone) DO UPDATE SET name = EXCLUDED.name, updated_at = NOW()
			RETURNING id
		`, tenantID, buyer.Name, buyer.Phone).Scan(&custID)

		addrVal := ""
		if buyer.Address != nil {
			addrVal = *buyer.Address
		}
		cityVal := ""
		if buyer.City != nil {
			cityVal = *buyer.City
		}
		provinceVal := ""
		if buyer.Province != nil {
			provinceVal = *buyer.Province
		}
		postalVal := ""
		if buyer.PostalCode != nil {
			postalVal = *buyer.PostalCode
		}

		var courierNameArg, courierServiceArg any
		if courierName != "" {
			courierNameArg = courierName
		}
		if courierService != "" {
			courierServiceArg = courierService
		}

		if err := tx.Raw(`
			INSERT INTO orders
			  (id, tenant_id, customer_id, order_number, buyer_name, buyer_phone,
			   buyer_address, buyer_city, buyer_province, buyer_postal_code,
			   courier_name, courier_service,
			   subtotal_amount, shipping_cost, discount_amount, total_amount, status, reorder_link_id)
			VALUES
			  (gen_random_uuid(), ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'PENDING_PAYMENT', ?)
			RETURNING id, order_number
		`, tenantID, custID, orderNumber, buyer.Name, buyer.Phone,
			addrVal, cityVal, provinceVal, postalVal,
			courierNameArg, courierServiceArg,
			subtotal, shippingCost, discount, total, reorderLinkID).
			Scan(&created).Error; err != nil {
			return fmt.Errorf("insert order: %w", err)
		}

		for _, l := range lines {
			if err := tx.Exec(`
				INSERT INTO order_items
				  (id, tenant_id, order_id, product_id, variant_id, product_name, variant_name,
				   unit_price, quantity, total_price)
				VALUES (gen_random_uuid(), ?, ?, ?, ?, ?, ?, ?, ?, ?)
			`, tenantID, created.ID, l.ProductID, l.VariantID, l.ProductName, l.VariantName,
				l.UnitPrice, l.Quantity, l.TotalPrice).Error; err != nil {
				return fmt.Errorf("insert order_item: %w", err)
			}

			// Inventory: only products that opt into tracking are enforced +
			// decremented. Guarded atomic UPDATE — RowsAffected==0 means the
			// requested qty exceeds available stock → reject (rollback) → no
			// oversell. Untracked products (default) are unlimited, unchanged.
			if byID[l.ProductID].TrackStock {
				var res *gorm.DB
				if l.VariantID != nil {
					res = tx.Exec(`UPDATE product_variants SET stock = stock - ?, updated_at = now()
						WHERE id = ? AND tenant_id = ? AND stock >= ?`, l.Quantity, *l.VariantID, tenantID, l.Quantity)
				} else {
					res = tx.Exec(`UPDATE products SET stock = stock - ?, updated_at = now()
						WHERE id = ? AND tenant_id = ? AND stock >= ?`, l.Quantity, l.ProductID, tenantID, l.Quantity)
				}
				if res.Error != nil {
					return fmt.Errorf("decrement stock: %w", res.Error)
				}
				if res.RowsAffected == 0 {
					return fmt.Errorf("stok %s tidak cukup", l.ProductName)
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	// Create the payment row. Manual methods (transfer / static QRIS) get no
	// gateway invoice — the seller approves an uploaded proof. Other methods go
	// through the InvoiceCreator (mock/Xendit) and auto-confirm via webhook.
	var qrisUrl *string
	switch paymentMethod {
	case "manual_transfer", "static_qris":
		s.db.Exec(`
			INSERT INTO payments
			  (id, tenant_id, order_id, provider, external_id, amount, status, method)
			VALUES (gen_random_uuid(), ?, ?, ?, ?, ?, 'PENDING', ?)
		`, tenantID, created.ID, paymentMethod, paymentMethod+"_"+created.ID, total, paymentMethod)
	default:
		if provider != nil {
			inv, err := provider.CreateInvoice(InvoiceRequest{
				OrderID:     created.ID,
				OrderNumber: created.OrderNumber,
				Amount:      total,
				PayerName:   buyer.Name,
			})
			if err == nil && inv != nil {
				qrisUrl = inv.QRISUrl
				s.db.Exec(`
					INSERT INTO payments
					  (id, tenant_id, order_id, provider, external_id, amount, status, qris_url, method)
					VALUES (gen_random_uuid(), ?, ?, ?, ?, ?, 'PENDING', ?, ?)
				`, tenantID, created.ID, provider.Name(), inv.ExternalID, total, qrisUrl, provider.Name())
			}
		}
	}

	obs.Event("order_created", map[string]any{
		"tenantId": tenantID, "orderId": created.ID, "orderNumber": created.OrderNumber,
		"total": total, "method": paymentMethod,
	})
	return &CheckoutResult{
		OrderID:     created.ID,
		OrderNumber: created.OrderNumber,
		Total:       total,
		QRISUrl:     qrisUrl,
	}, nil
}

// AttachProof records a buyer-uploaded payment proof and moves the order to
// WAITING_PAYMENT_CONFIRMATION (manual transfer / static QRIS). Tenant-scoped.
func (s *Service) AttachProof(tenantID, orderID, proofURL string) error {
	var order Order
	if err := s.db.Table("orders").Where("id = ? AND tenant_id = ?", orderID, tenantID).First(&order).Error; err != nil {
		return errors.New("order not found")
	}
	if order.Status != StatusPendingPayment && order.Status != StatusWaitingPaymentConf {
		return errors.New("pesanan tidak menunggu pembayaran")
	}
	now := time.Now().UTC()
	return s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`UPDATE payments SET proof_url = ?, status = 'WAITING_CONFIRMATION', updated_at = ?
			WHERE order_id = ? AND tenant_id = ?`, proofURL, now, orderID, tenantID).Error; err != nil {
			return err
		}
		return tx.Exec(`UPDATE orders SET status = 'WAITING_PAYMENT_CONFIRMATION', updated_at = ?
			WHERE id = ? AND tenant_id = ?`, now, orderID, tenantID).Error
	})
}

// ApprovePayment confirms a manual payment: order+payment PAID, bumps customer
// aggregates (mirrors the webhook PAID path). Tenant-scoped.
func (s *Service) ApprovePayment(tenantID, orderID, approverID string) error {
	var order Order
	if err := s.db.Table("orders").Where("id = ? AND tenant_id = ?", orderID, tenantID).First(&order).Error; err != nil {
		return errors.New("order not found")
	}
	if order.Status != StatusWaitingPaymentConf && order.Status != StatusPendingPayment {
		return errors.New("pesanan tidak bisa dikonfirmasi dari status ini")
	}
	now := time.Now().UTC()
	err := s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`UPDATE orders SET status = 'PAID', updated_at = ? WHERE id = ? AND tenant_id = ?`,
			now, orderID, tenantID).Error; err != nil {
			return err
		}
		if err := tx.Exec(`UPDATE payments SET status = 'PAID', paid_at = ?, approved_by = ?, approved_at = ?, updated_at = ?
			WHERE order_id = ? AND tenant_id = ?`, now, approverID, now, now, orderID, tenantID).Error; err != nil {
			return err
		}
		if order.CustomerID != nil && *order.CustomerID != "" {
			if err := tx.Exec(`UPDATE customers SET total_orders = total_orders + 1,
				total_spent = total_spent + ?, last_order_at = ? WHERE id = ? AND tenant_id = ?`,
				order.TotalAmount, now, *order.CustomerID, tenantID).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err == nil {
		obs.Event("payment_approved", map[string]any{"tenantId": tenantID, "orderId": orderID, "amount": order.TotalAmount})
	}
	return err
}

// RejectPayment sends the order back to PENDING_PAYMENT with a reason.
func (s *Service) RejectPayment(tenantID, orderID, reason string) error {
	now := time.Now().UTC()
	return s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`UPDATE orders SET status = 'PENDING_PAYMENT', updated_at = ? WHERE id = ? AND tenant_id = ?`,
			now, orderID, tenantID).Error; err != nil {
			return err
		}
		return tx.Exec(`UPDATE payments SET status = 'FAILED', rejected_reason = ?, updated_at = ?
			WHERE order_id = ? AND tenant_id = ?`, reason, now, orderID, tenantID).Error
	})
}

// ExpireStale marks PENDING_PAYMENT orders older than olderThanHours as EXPIRED
// (and their payment), restoring any tracked stock they reserved. Returns the
// count expired. Called by the cron sweep. Cross-tenant by design.
func (s *Service) ExpireStale(olderThanHours int) (int, error) {
	if olderThanHours < 1 {
		olderThanHours = 24
	}
	var rows []struct {
		ID       string `gorm:"column:id"`
		TenantID string `gorm:"column:tenant_id"`
	}
	if err := s.db.Raw(
		`SELECT id, tenant_id FROM orders
		 WHERE status = 'PENDING_PAYMENT' AND created_at < now() - make_interval(hours => ?)`,
		olderThanHours,
	).Scan(&rows).Error; err != nil {
		return 0, err
	}
	count := 0
	now := time.Now().UTC()
	for _, r := range rows {
		err := s.db.Transaction(func(tx *gorm.DB) error {
			if err := tx.Exec(`UPDATE orders SET status='EXPIRED', updated_at=? WHERE id=? AND tenant_id=? AND status='PENDING_PAYMENT'`,
				now, r.ID, r.TenantID).Error; err != nil {
				return err
			}
			if err := tx.Exec(`UPDATE payments SET status='EXPIRED', updated_at=? WHERE order_id=? AND tenant_id=?`,
				now, r.ID, r.TenantID).Error; err != nil {
				return err
			}
			return restoreStock(tx, r.TenantID, r.ID)
		})
		if err == nil {
			count++
		}
	}
	return count, nil
}
