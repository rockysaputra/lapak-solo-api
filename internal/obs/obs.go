// Package obs emits structured, per-tenant event logs (JSON lines) for the money
// path — the foundation for metrics/alerting (CLAUDE.md §24). Aggregating these
// lines by tenant_id/event gives per-tenant order/payment/signup counts and
// payment-approval latency. Dashboards + alerts on top are an infra follow-up.
package obs

import (
	"encoding/json"
	"os"
	"time"
)

// Event writes one structured JSON log line: {ts, level, event, ...fields}.
func Event(event string, fields map[string]any) {
	m := map[string]any{
		"ts":    time.Now().UTC().Format(time.RFC3339),
		"level": "info",
		"event": event,
	}
	for k, v := range fields {
		m[k] = v
	}
	b, err := json.Marshal(m)
	if err != nil {
		return
	}
	_, _ = os.Stdout.Write(append(b, '\n'))
}
