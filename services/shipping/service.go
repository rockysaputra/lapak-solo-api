// Package shipping computes courier rates (cek ongkir) behind one provider
// interface. Real providers (Biteship, RajaOngkir) activate when their API key
// is set; otherwise a deterministic MockProvider keeps the checkout flow usable.
// Buyer picks a courier at checkout; the chosen cost is re-validated server-side.
package shipping

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"time"

	"gorm.io/gorm"
	"lapak-solo/api-go/internal/config"
)

// CourierOption is one selectable shipping rate.
type CourierOption struct {
	Provider    string `json:"provider"`
	CourierName string `json:"courierName"`
	CourierCode string `json:"courierCode"`
	ServiceName string `json:"serviceName"`
	ServiceCode string `json:"serviceCode"`
	Cost        int64  `json:"cost"`
	ETD         string `json:"etd"`
}

// RateRequest is the resolved origin→destination + weight a provider needs.
type RateRequest struct {
	OriginPostal string
	DestPostal   string
	DestCity     string
	DestProvince string
	WeightGram   int
}

// Provider is one rate source.
type Provider interface {
	Name() string
	Rates(req RateRequest) ([]CourierOption, error)
}

// CartItem is the minimal line needed to compute weight.
type CartItem struct {
	ProductID string `json:"productId"`
	VariantID string `json:"variantId"`
	Quantity  int    `json:"quantity"`
}

// Destination is the buyer's address for the quote.
type Destination struct {
	Province   string `json:"province"`
	City       string `json:"city"`
	District   string `json:"district"`
	PostalCode string `json:"postalCode"`
}

type Service struct {
	db  *gorm.DB
	cfg *config.Config
}

func NewService(db *gorm.DB, cfg *config.Config) *Service {
	return &Service{db: db, cfg: cfg}
}

// realProviders returns the configured LIVE carriers (each requires its API
// key). The mock is intentionally NOT here — it is opt-in per deployment via
// SHIPPING_MOCK, so production never serves a made-up rate a seller can't honor.
func (s *Service) realProviders() []Provider {
	var ps []Provider
	if s.cfg.BiteshipAPIKey != "" {
		ps = append(ps, &BiteshipProvider{apiKey: s.cfg.BiteshipAPIKey})
	}
	if s.cfg.RajaOngkirAPIKey != "" {
		ps = append(ps, &RajaOngkirProvider{apiKey: s.cfg.RajaOngkirAPIKey})
	}
	return ps
}

// flatOption returns the seller's own flat shipping cost as a single quote. It is
// the SAFE fallback when no live carrier is configured: the seller sets this
// price, so they cannot lose money on shipping (spec §12). Empty when the seller
// has not set a flat cost (0) — the storefront then treats shipping as unset.
func (s *Service) flatOption(tenantID string) []CourierOption {
	var flat int64
	s.db.Raw("SELECT flat_shipping_cost FROM tenants WHERE id = ? LIMIT 1", tenantID).Scan(&flat)
	if flat <= 0 {
		return []CourierOption{}
	}
	return []CourierOption{{
		Provider:    "flat",
		CourierName:  "Ongkir toko",
		CourierCode:  "flat",
		ServiceName:  "Ongkir tetap",
		ServiceCode:  "flat",
		Cost:         flat,
		ETD:          "-",
	}}
}

// runProviders queries each provider; a single failure never kills the quote.
func runProviders(ps []Provider, req RateRequest) []CourierOption {
	out := []CourierOption{}
	for _, p := range ps {
		opts, err := p.Rates(req)
		if err != nil {
			continue
		}
		out = append(out, opts...)
	}
	return out
}

type originRow struct {
	PostalCode *string `gorm:"column:postal_code"`
}

// totalWeight sums per-line weight (variant overrides product), min 1g.
func (s *Service) totalWeight(tenantID string, items []CartItem) int {
	prodIDs := make([]string, 0, len(items))
	varIDs := make([]string, 0)
	for _, it := range items {
		if it.ProductID != "" {
			prodIDs = append(prodIDs, it.ProductID)
		}
		if it.VariantID != "" {
			varIDs = append(varIDs, it.VariantID)
		}
	}
	type wr struct {
		ID     string `gorm:"column:id"`
		Weight int    `gorm:"column:weight"`
	}
	prodW := map[string]int{}
	if len(prodIDs) > 0 {
		var rows []wr
		s.db.Raw("SELECT id, weight_gram AS weight FROM products WHERE tenant_id = ? AND id IN ?", tenantID, prodIDs).Scan(&rows)
		for _, r := range rows {
			prodW[r.ID] = r.Weight
		}
	}
	varW := map[string]int{}
	if len(varIDs) > 0 {
		var rows []wr
		s.db.Raw("SELECT id, weight_gram AS weight FROM product_variants WHERE tenant_id = ? AND id IN ?", tenantID, varIDs).Scan(&rows)
		for _, r := range rows {
			varW[r.ID] = r.Weight
		}
	}
	total := 0
	for _, it := range items {
		qty := it.Quantity
		if qty < 1 {
			qty = 1
		}
		w := prodW[it.ProductID]
		if it.VariantID != "" {
			if vw, ok := varW[it.VariantID]; ok && vw > 0 {
				w = vw
			}
		}
		if w <= 0 {
			w = 100 // sane default per line so a quote is still produced
		}
		total += w * qty
	}
	if total < 1 {
		total = 1
	}
	return total
}

// Rates resolves the tenant origin + cart weight and merges all providers'
// options (sorted by cost). Empty result => caller falls back to flat cost.
func (s *Service) Rates(tenantID string, items []CartItem, dest Destination) ([]CourierOption, error) {
	if len(items) == 0 {
		return []CourierOption{}, nil
	}
	var origin originRow
	s.db.Raw(`SELECT postal_code FROM seller_shipping_addresses
		WHERE tenant_id = ? ORDER BY is_default DESC, created_at ASC LIMIT 1`, tenantID).Scan(&origin)
	originPostal := ""
	if origin.PostalCode != nil {
		originPostal = *origin.PostalCode
	}

	req := RateRequest{
		OriginPostal: originPostal,
		DestPostal:   dest.PostalCode,
		DestCity:     dest.City,
		DestProvince: dest.Province,
		WeightGram:   s.totalWeight(tenantID, items),
	}

	out := runProviders(s.realProviders(), req)
	if len(out) == 0 {
		// No live carrier produced a quote. Never fall back to fake courier rates
		// in production — a seller would ship at a loss (spec §12). Use the
		// seller's flat cost; the demo/mock rates are dev-only (SHIPPING_MOCK=1).
		if os.Getenv("SHIPPING_MOCK") == "1" {
			out = runProviders([]Provider{MockProvider{}}, req)
		} else {
			out = s.flatOption(tenantID)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Cost < out[j].Cost })
	return out, nil
}

// ── MockProvider ────────────────────────────────────────────────────────────

type MockProvider struct{}

func (MockProvider) Name() string { return "mock" }

func (MockProvider) Rates(req RateRequest) ([]CourierOption, error) {
	kg := req.WeightGram / 1000
	if req.WeightGram%1000 != 0 {
		kg++
	}
	if kg < 1 {
		kg = 1
	}
	w := int64(kg)
	return []CourierOption{
		{Provider: "mock", CourierName: "SiCepat", CourierCode: "sicepat", ServiceName: "REG", ServiceCode: "reg", Cost: 8000 * w, ETD: "2-3 hari"},
		{Provider: "mock", CourierName: "JNE", CourierCode: "jne", ServiceName: "REG", ServiceCode: "reg", Cost: 9000 * w, ETD: "2-3 hari"},
		{Provider: "mock", CourierName: "AnterAja", CourierCode: "anteraja", ServiceName: "REG", ServiceCode: "reg", Cost: 8500 * w, ETD: "2-4 hari"},
		{Provider: "mock", CourierName: "JNE", CourierCode: "jne", ServiceName: "YES", ServiceCode: "yes", Cost: 18000 * w, ETD: "1 hari"},
	}, nil
}

// ── BiteshipProvider (postal-code based) ────────────────────────────────────

type BiteshipProvider struct{ apiKey string }

func (*BiteshipProvider) Name() string { return "biteship" }

func (b *BiteshipProvider) Rates(req RateRequest) ([]CourierOption, error) {
	if req.OriginPostal == "" || req.DestPostal == "" {
		return nil, fmt.Errorf("biteship needs origin+dest postal code")
	}
	payload := map[string]any{
		"origin_postal_code":      req.OriginPostal,
		"destination_postal_code": req.DestPostal,
		"couriers":                "jne,sicepat,anteraja,jnt,pos,ide",
		"items": []map[string]any{
			{"name": "Order", "weight": req.WeightGram, "quantity": 1},
		},
	}
	body, _ := json.Marshal(payload)
	httpReq, err := http.NewRequest(http.MethodPost, "https://api.biteship.com/v1/rates/couriers", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", b.apiKey)

	client := &http.Client{Timeout: 8 * time.Second}
	resp, err := client.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("biteship %d: %s", resp.StatusCode, string(raw))
	}
	var parsed struct {
		Pricing []struct {
			CourierName        string `json:"courier_name"`
			CourierCode        string `json:"courier_code"`
			CourierServiceName string `json:"courier_service_name"`
			CourierServiceCode string `json:"courier_service_code"`
			Price              int64  `json:"price"`
			Duration           string `json:"duration"`
		} `json:"pricing"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}
	out := make([]CourierOption, 0, len(parsed.Pricing))
	for _, p := range parsed.Pricing {
		out = append(out, CourierOption{
			Provider:    "biteship",
			CourierName:  p.CourierName,
			CourierCode:  p.CourierCode,
			ServiceName:  p.CourierServiceName,
			ServiceCode:  p.CourierServiceCode,
			Cost:         p.Price,
			ETD:          p.Duration,
		})
	}
	return out, nil
}

// ── RajaOngkirProvider ──────────────────────────────────────────────────────
//
// RajaOngkir (Komerce) keys rates by province/city/subdistrict IDs, which need
// a region-resolution step (origin/destination → id). That resolver is a
// follow-up; until it lands this provider returns no options so it never breaks
// a quote when a key is present. Biteship (postal-based) covers cek-ongkir now.

type RajaOngkirProvider struct{ apiKey string }

func (*RajaOngkirProvider) Name() string { return "rajaongkir" }

func (r *RajaOngkirProvider) Rates(req RateRequest) ([]CourierOption, error) {
	// TODO: resolve origin/destination city_id from postal/city, then call the
	// Komerce cost endpoint. No region resolver yet → contribute nothing.
	return []CourierOption{}, nil
}
