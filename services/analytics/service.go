package analytics

import (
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
