package analytics

import (
	"time"

	"gorm.io/gorm"
)

type Service struct {
	db *gorm.DB
}

func NewService(db *gorm.DB) *Service {
	return &Service{db: db}
}

// Stats types

type Stats struct {
	ProductCount   int            `json:"productCount"`
	CustomerCount  int            `json:"customerCount"`
	GMV            int64          `json:"gmv"`
	OrdersByStatus map[string]int `json:"ordersByStatus"`
}

// Analytics types

type RevenueDay struct {
	Date   string `json:"date"`
	Amount int64  `json:"amount"`
}

type HourCount struct {
	Hour  int `json:"hour"`
	Count int `json:"count"`
}

type TopProduct struct {
	ProductID *string `json:"productId"`
	Name      string  `json:"name"`
	UnitsSold int     `json:"unitsSold"`
	Revenue   int64   `json:"revenue"`
}

type Analytics struct {
	Revenue7d       []RevenueDay `json:"revenue7d"`
	RevenueTotal    int64        `json:"revenueTotal"`
	RevenueDeltaPct *int         `json:"revenueDeltaPct"`
	OrdersByHour    []HourCount  `json:"ordersByHour"`
	PeakHour        *int         `json:"peakHour"`
	TopProducts     []TopProduct `json:"topProducts"`
}

// ReorderFunnel is the gate-metric readout: distinct-customer basis, because
// the validation gate is defined as "% of repeat buyers", not per-link.
type ReorderFunnel struct {
	Days             int     `json:"days"`
	LinksCreated     int     `json:"linksCreated"`
	CustomersNudged  int     `json:"customersNudged"`
	CustomersClicked int     `json:"customersClicked"`
	OrdersConverted  int     `json:"ordersConverted"`
	OrdersPaid       int     `json:"ordersPaid"`
	CustomersPaid    int     `json:"customersPaid"`
	ClickRatePct     float64 `json:"clickRatePct"`
	PaidRatePct      float64 `json:"paidRatePct"`
}

// GetReorderFunnel aggregates the reorder funnel over the last `days` days.
//
// SENT-COHORT semantics: every metric is keyed to the reorder link's creation
// window and the link's own customer. The orders leg joins through
// orders.reorder_link_id and windows on reorder_links.created_at — NOT
// orders.created_at — because token TTL (60d) outlives the default window
// (30d): a link sent before the window converting inside it would otherwise
// add a paid numerator without its nudged denominator (paidRatePct > 100%).
// customersPaid counts the LINK's customer_id, not orders.customer_id, which
// is derived from the buyer phone at checkout and need not equal the nudged
// customer.
//
// "Clicked" requires first_human_open_at IS NOT NULL — set only by the reorder
// page's post-hydration JS beacon (reorder.MarkHumanOpen). WhatsApp/Telegram/FB
// link-preview crawlers fetch the page HTML but never run JS, so they never set
// it. This replaced an earlier last_opened_at-vs-created_at time threshold,
// which both false-negatived fast human taps and false-positived a preview
// fetched >60s after the seller generated the link.
//
// Distinct-customer counts back the validation gate (20% click / 10% paid of
// repeat buyers nudged). Empty data yields zeros, never an error.
func (s *Service) GetReorderFunnel(tenantID string, days int) (*ReorderFunnel, error) {
	if days <= 0 || days > 365 {
		days = 30
	}

	type linkRow struct {
		LinksCreated     int
		CustomersNudged  int
		CustomersClicked int
	}
	var links linkRow
	if err := s.db.Raw(`
		SELECT count(*)::int AS links_created,
		       count(DISTINCT customer_id)::int AS customers_nudged,
		       count(DISTINCT customer_id) FILTER (
		         WHERE first_human_open_at IS NOT NULL
		       )::int AS customers_clicked
		FROM reorder_links
		WHERE tenant_id = ? AND created_at >= now() - make_interval(days => ?)
	`, tenantID, days).Scan(&links).Error; err != nil {
		return nil, err
	}

	type orderRow struct {
		OrdersConverted int
		OrdersPaid      int
		CustomersPaid   int
	}
	var ords orderRow
	if err := s.db.Raw(`
		SELECT count(*)::int AS orders_converted,
		       count(*) FILTER (WHERE o.status IN ('PAID','PACKING','SHIPPED','COMPLETED'))::int AS orders_paid,
		       count(DISTINCT rl.customer_id) FILTER (WHERE o.status IN ('PAID','PACKING','SHIPPED','COMPLETED'))::int AS customers_paid
		FROM orders o
		JOIN reorder_links rl ON rl.id = o.reorder_link_id
		WHERE o.tenant_id = ? AND rl.tenant_id = ?
		  AND rl.created_at >= now() - make_interval(days => ?)
	`, tenantID, tenantID, days).Scan(&ords).Error; err != nil {
		return nil, err
	}

	f := &ReorderFunnel{
		Days:             days,
		LinksCreated:     links.LinksCreated,
		CustomersNudged:  links.CustomersNudged,
		CustomersClicked: links.CustomersClicked,
		OrdersConverted:  ords.OrdersConverted,
		OrdersPaid:       ords.OrdersPaid,
		CustomersPaid:    ords.CustomersPaid,
	}
	if f.CustomersNudged > 0 {
		f.ClickRatePct = 100 * float64(f.CustomersClicked) / float64(f.CustomersNudged)
		f.PaidRatePct = 100 * float64(f.CustomersPaid) / float64(f.CustomersNudged)
	}
	return f, nil
}

// GetStats runs 4 queries and returns dashboard stats.
func (s *Service) GetStats(tenantID string) (*Stats, error) {
	var productCount int
	if err := s.db.Raw(`SELECT count(*)::int FROM products WHERE tenant_id = ?`, tenantID).
		Scan(&productCount).Error; err != nil {
		return nil, err
	}

	var customerCount int
	if err := s.db.Raw(`SELECT count(*)::int FROM customers WHERE tenant_id = ?`, tenantID).
		Scan(&customerCount).Error; err != nil {
		return nil, err
	}

	type statusRow struct {
		Status string
		Count  int
	}
	var statusRows []statusRow
	if err := s.db.Raw(`SELECT status, count(*)::int as count FROM orders WHERE tenant_id = ? GROUP BY status`, tenantID).
		Scan(&statusRows).Error; err != nil {
		return nil, err
	}

	var gmv int64
	if err := s.db.Raw(`SELECT coalesce(sum(total_amount),0)::bigint FROM orders WHERE tenant_id = ? AND status IN ('PAID','PACKING','SHIPPED','COMPLETED')`, tenantID).
		Scan(&gmv).Error; err != nil {
		return nil, err
	}

	// Zero-fill all known statuses
	allStatuses := []string{"PENDING_PAYMENT", "PAID", "PACKING", "SHIPPED", "COMPLETED", "CANCELLED", "EXPIRED"}
	ordersByStatus := make(map[string]int, len(allStatuses))
	for _, st := range allStatuses {
		ordersByStatus[st] = 0
	}
	for _, row := range statusRows {
		ordersByStatus[row.Status] = row.Count
	}

	return &Stats{
		ProductCount:   productCount,
		CustomerCount:  customerCount,
		GMV:            gmv,
		OrdersByStatus: ordersByStatus,
	}, nil
}

// GetAnalytics runs 3 raw SQL queries and returns store analytics.
func (s *Service) GetAnalytics(tenantID string) (*Analytics, error) {
	// 1. Daily revenue for last 14 days
	type revRow struct {
		Date   string
		Amount int64
	}
	var rev14 []revRow
	if err := s.db.Raw(`
		WITH days AS (
			SELECT generate_series(
				(now() AT TIME ZONE 'Asia/Jakarta')::date - 13,
				(now() AT TIME ZONE 'Asia/Jakarta')::date,
				'1 day'::interval
			)::date AS d
		)
		SELECT d::text as date, coalesce(sum(o.total_amount),0)::bigint as amount
		FROM days
		LEFT JOIN orders o ON o.tenant_id = ? AND o.status IN ('PAID','PACKING','SHIPPED','COMPLETED')
			AND (o.created_at AT TIME ZONE 'Asia/Jakarta')::date = d
		GROUP BY d ORDER BY d
	`, tenantID).Scan(&rev14).Error; err != nil {
		return nil, err
	}

	// 2. Orders by hour over last 30 days
	type hourRow struct {
		Hour  int
		Count int
	}
	var hourRows []hourRow
	if err := s.db.Raw(`
		WITH hours AS (
			SELECT generate_series(0, 23) AS h
		)
		SELECT h as hour, count(o.id)::int as count
		FROM hours
		LEFT JOIN orders o ON o.tenant_id = ?
			AND o.created_at >= now() - interval '30 days'
			AND extract(hour FROM (o.created_at AT TIME ZONE 'Asia/Jakarta'))::int = h
		GROUP BY h ORDER BY h
	`, tenantID).Scan(&hourRows).Error; err != nil {
		return nil, err
	}

	// 3. Top 5 products by units sold in last 30 days
	type topRow struct {
		ProductID *string
		Name      string
		UnitsSold int
		Revenue   int64
	}
	var topRows []topRow
	if err := s.db.Raw(`
		SELECT oi.product_id as product_id, oi.product_name as name,
		       sum(oi.quantity)::int as units_sold, sum(oi.total_price)::bigint as revenue
		FROM order_items oi
		JOIN orders o ON o.id = oi.order_id
		WHERE oi.tenant_id = ? AND o.status IN ('PAID','PACKING','SHIPPED','COMPLETED')
		  AND o.created_at >= now() - interval '30 days'
		GROUP BY oi.product_id, oi.product_name
		ORDER BY units_sold DESC, revenue DESC
		LIMIT 5
	`, tenantID).Scan(&topRows).Error; err != nil {
		return nil, err
	}

	// Split 14-day revenue: [0:7] = prior week, [7:14] = current week
	var priorTotal, currentTotal int64
	var revenue7d []RevenueDay
	for i, row := range rev14 {
		if i < 7 {
			priorTotal += row.Amount
		} else {
			currentTotal += row.Amount
			revenue7d = append(revenue7d, RevenueDay{Date: row.Date, Amount: row.Amount})
		}
	}

	var revenueDeltaPct *int
	if priorTotal != 0 {
		delta := int((float64(currentTotal-priorTotal) / float64(priorTotal)) * 100)
		revenueDeltaPct = &delta
	}

	// Build OrdersByHour and find peak hour
	ordersByHour := make([]HourCount, 0, len(hourRows))
	var peakHour *int
	var peakCount int
	for _, row := range hourRows {
		ordersByHour = append(ordersByHour, HourCount{Hour: row.Hour, Count: row.Count})
		if row.Count > peakCount {
			peakCount = row.Count
			h := row.Hour
			peakHour = &h
		}
	}
	if peakCount == 0 {
		peakHour = nil
	}

	// Build TopProducts
	topProducts := make([]TopProduct, 0, len(topRows))
	for _, row := range topRows {
		topProducts = append(topProducts, TopProduct{
			ProductID: row.ProductID,
			Name:      row.Name,
			UnitsSold: row.UnitsSold,
			Revenue:   row.Revenue,
		})
	}

	return &Analytics{
		Revenue7d:       revenue7d,
		RevenueTotal:    currentTotal,
		RevenueDeltaPct: revenueDeltaPct,
		OrdersByHour:    ordersByHour,
		PeakHour:        peakHour,
		TopProducts:     topProducts,
	}, nil
}

// ReorderDueCustomer is one row of the "pelanggan due reorder" worklist: a
// customer whose latest fulfillable order is old enough to be worth nudging.
type ReorderDueCustomer struct {
	CustomerID   string     `json:"customerId"`
	Name         string     `json:"name"`
	Phone        string     `json:"phone"`
	LastOrderAt  time.Time  `json:"lastOrderAt"`
	DaysSince    int        `json:"daysSince"`
	CycleDays    int        `json:"cycleDays"` // effective repurchase cycle (shortest product cycle of last order, else fallback)
	TotalOrders  int        `json:"totalOrders"`
	LastNudgedAt *time.Time `json:"lastNudgedAt"` // most recent reorder_link, null = never nudged
}

// GetReorderDue lists customers due for a reorder nudge, most-overdue first.
// This is the activation half of the reorder loop: the seller works the list
// top-down, tapping each row to send a WhatsApp reorder link (which the funnel
// then measures). lastNudgedAt is surfaced as a soft signal — the seller
// decides whether to re-nudge; the list never hides a recently-nudged customer.
//
// "Due" is per-product: each customer's effective cycle is the SHORTEST
// reorder_cycle_days among the products in their latest fulfillable order (the
// item that runs out first triggers the nudge). Products with no configured
// cycle don't contribute; if none in the order has one, `days` is the flat
// fallback. A customer is due when last_order_at + cycle has elapsed.
func (s *Service) GetReorderDue(tenantID string, days int) ([]ReorderDueCustomer, error) {
	if days <= 0 || days > 365 {
		days = 30
	}
	rows := []ReorderDueCustomer{}
	if err := s.db.Raw(`
		WITH last_order AS (
			SELECT DISTINCT ON (o.customer_id)
			       o.customer_id, o.id AS order_id, o.created_at AS last_order_at
			FROM orders o
			WHERE o.tenant_id = ? AND o.customer_id IS NOT NULL
			  AND o.status IN ('PAID','PACKING','SHIPPED','COMPLETED')
			ORDER BY o.customer_id, o.created_at DESC
		),
		totals AS (
			SELECT customer_id, count(*)::int AS total_orders
			FROM orders
			WHERE tenant_id = ? AND customer_id IS NOT NULL
			  AND status IN ('PAID','PACKING','SHIPPED','COMPLETED')
			GROUP BY customer_id
		),
		cycle AS (
			SELECT lo.customer_id, lo.last_order_at,
			       COALESCE(MIN(p.reorder_cycle_days), ?)::int AS cycle_days
			FROM last_order lo
			LEFT JOIN order_items oi ON oi.order_id = lo.order_id
			LEFT JOIN products p ON p.id = oi.product_id
			GROUP BY lo.customer_id, lo.last_order_at
		),
		nudge AS (
			SELECT customer_id, max(created_at) AS last_nudged_at
			FROM reorder_links WHERE tenant_id = ?
			GROUP BY customer_id
		)
		SELECT c.id::text       AS customer_id,
		       c.name           AS name,
		       c.phone          AS phone,
		       cy.last_order_at  AS last_order_at,
		       (EXTRACT(EPOCH FROM (now() - cy.last_order_at)) / 86400)::int AS days_since,
		       cy.cycle_days     AS cycle_days,
		       t.total_orders    AS total_orders,
		       n.last_nudged_at  AS last_nudged_at
		FROM customers c
		JOIN cycle cy  ON cy.customer_id = c.id
		JOIN totals t  ON t.customer_id = c.id
		LEFT JOIN nudge n ON n.customer_id = c.id
		WHERE c.tenant_id = ?
		  AND cy.last_order_at <= now() - make_interval(days => cy.cycle_days)
		ORDER BY (now() - cy.last_order_at) - make_interval(days => cy.cycle_days) DESC
		LIMIT 200
	`, tenantID, tenantID, days, tenantID, tenantID).Scan(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}
