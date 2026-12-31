package capture

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
)

// every $ event and $ property the website script sends must pass validation (revenue's $payment and
// $checkout were refused from script 0.3.x until this test)
func TestScriptEventsAreAccepted(t *testing.T) {
	now := time.Now().UTC().Format(time.RFC3339)
	for _, c := range []struct {
		event string
		props map[string]any
	}{
		{"$payment", map[string]any{"provider": "paystack", "reference": "ref_1", "amount": 5000, "currency": "NGN"}},
		{"$checkout", map[string]any{"provider": "checkout", "reference": "ct_abc"}},
		{"$contact", map[string]any{"channel": "whatsapp", "link_host": "wa.me", "$pathname": "/pricing"}},
		{"$pageleave", map[string]any{"$pathname": "/guide", "$scroll_depth": 80, "$engaged_ms": 21000}},
	} {
		p, _ := json.Marshal(c.props)
		id, _ := uuid.NewV7()
		if _, rej := validate(incoming{ID: id.String(), Event: c.event, Timestamp: now, Properties: p}, 0, "consent_free"); rej != nil {
			t.Errorf("%s refused: %s %s", c.event, rej.Code, rej.Message)
		}
	}
}
