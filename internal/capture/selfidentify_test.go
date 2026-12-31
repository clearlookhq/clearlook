package capture

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/clearlookhq/clearlook/internal/store/tiny"
)

// the hosted app's own funnel (web/lib/selftrack.ts selfIdentify): a consent-free browser sends one
// $identify with user_id "u<id>" and no device id. It must be accepted, and hashed to the same
// visitor as the script's signup_started from that browser earlier the same day, so device_links
// ties the sign-up page to the account.
func TestSelfIdentifyLinksTheSignupBrowser(t *testing.T) {
	uid := "u42"
	id, _ := uuid.NewRandom() // the browser sends crypto.randomUUID(), a v4
	if _, rej := validate(incoming{ID: id.String(), Event: "$identify", Timestamp: time.Now().UTC().Format(time.RFC3339), UserID: &uid}, 0, "consent_free"); rej != nil {
		t.Fatalf("$identify refused: %s %s", rej.Code, rej.Message)
	}
	meta, _, err := tiny.OpenMeta(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { meta.Close() })
	s := NewSalts(meta.DB())
	ctx, ip, agent := context.Background(), "203.0.113.9", "Mozilla/5.0 Safari"
	morning := time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
	signup, _ := s.VisitorHash(ctx, 7, "https://app.clearlook.dev/signup", ip, agent, morning)
	after, _ := s.VisitorHash(ctx, 7, "https://app.clearlook.dev/p/12/web?tab=pages", ip, agent, morning.Add(20*time.Minute))
	if signup == "" || signup != after {
		t.Fatalf("the sign-up page and the signed-in app hashed apart: %q vs %q", signup, after)
	}
}
