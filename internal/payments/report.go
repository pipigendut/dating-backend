package payments

import (
	"context"
	"fmt"
	"time"
)

// ReportRow is the money of one group of orders, in one currency. Sales are
// orders paid in the period (refunded since or not); refunds are orders
// refunded in the period.
type ReportRow struct {
	Key         string  `json:"key"`
	Label       string  `json:"label"`
	Currency    string  `json:"currency"`
	Count       int64   `json:"count"`
	Gross       float64 `json:"gross"`
	Fee         float64 `json:"fee"`
	Net         float64 `json:"net"`
	RefundCount int64   `json:"refund_count"`
	Refunded    float64 `json:"refunded"`
}

// Report sums the ledger over a period, overall and by day, provider,
// method, product and platform. Store and web orders are counted alike.
type Report struct {
	From       time.Time   `json:"from"`
	To         time.Time   `json:"to"`
	TimeZone   string      `json:"time_zone"`
	Totals     []ReportRow `json:"totals"`
	ByDay      []ReportRow `json:"by_day"`
	ByProvider []ReportRow `json:"by_provider"`
	ByMethod   []ReportRow `json:"by_method"`
	ByProduct  []ReportRow `json:"by_product"`
	ByPlatform []ReportRow `json:"by_platform"`
}

// Report builds the report of [from, to); days are counted in loc.
func (s *Service) Report(ctx context.Context, from, to time.Time, loc *time.Location) (*Report, error) {
	r := &Report{From: from, To: to, TimeZone: loc.String()}
	groups := []struct {
		dst *[]ReportRow
		// key groups the rows; label names a group (any row's, they agree).
		key, label string
	}{
		{&r.Totals, "''", "''"},
		{&r.ByDay, "to_char(m.at AT TIME ZONE @tz, 'YYYY-MM-DD')", "to_char(m.at AT TIME ZONE @tz, 'YYYY-MM-DD')"},
		{&r.ByProvider, "p.code", "p.name"},
		{&r.ByMethod, "pm.code", "pm.name"},
		{&r.ByProduct, "m.product->>'code'", "m.product->>'name'"},
		{&r.ByPlatform, "m.platform", "m.platform"},
	}
	for _, g := range groups {
		// Each sale and each refund is a movement dated when it happened.
		sql := fmt.Sprintf(`
			WITH m AS (
				SELECT o.*, o.paid_at AS at, 'sale' AS movement FROM orders o
				WHERE o.status IN ('paid', 'refunded') AND o.paid_at >= @from AND o.paid_at < @to
				UNION ALL
				SELECT o.*, o.refunded_at AS at, 'refund' AS movement FROM orders o
				WHERE o.status = 'refunded' AND o.refunded_at >= @from AND o.refunded_at < @to
			)
			SELECT %[1]s AS key, max(%[2]s) AS label, m.currency AS currency,
				count(*) FILTER (WHERE movement = 'sale') AS count,
				COALESCE(sum(m.amount) FILTER (WHERE movement = 'sale'), 0) AS gross,
				COALESCE(sum(m.fee) FILTER (WHERE movement = 'sale'), 0) AS fee,
				COALESCE(sum(m.net) FILTER (WHERE movement = 'sale'), 0) AS net,
				count(*) FILTER (WHERE movement = 'refund') AS refund_count,
				COALESCE(sum(m.amount) FILTER (WHERE movement = 'refund'), 0) AS refunded
			FROM m
			JOIN payment_providers p ON p.id = m.provider_id
			JOIN payment_methods pm ON pm.id = m.method_id
			GROUP BY 1, m.currency
			ORDER BY 1, m.currency`, g.key, g.label)
		rows := []ReportRow{}
		if err := s.db.WithContext(ctx).Raw(sql, map[string]any{"from": from, "to": to, "tz": loc.String()}).Scan(&rows).Error; err != nil {
			return nil, err
		}
		*g.dst = rows
	}
	return r, nil
}
