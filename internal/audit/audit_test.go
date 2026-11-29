package audit

import (
	"context"
	"log/slog"
	"testing"

	"github.com/clearlookhq/clearlook/internal/store/tiny"
)

func TestAuditLog(t *testing.T) {
	ctx := context.Background()
	meta, _, err := tiny.OpenMeta(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer meta.Close()
	db := meta.DB()
	log := slog.New(NewHandler(slog.DiscardHandler, db))
	log.Info("audit", "action", "signed_in", "user_id", int64(7), "method", "passkey")
	log.Info("not audit", "action", "ignored")
	log.With("by", "shell").Warn("audit", "action", "incident_switch", "switch", "script_off")
	var n int
	db.QueryRow(`SELECT count(*) FROM audit_log`).Scan(&n)
	if n != 2 {
		t.Fatalf("rows: %d", n)
	}
	if bad, err := Verify(ctx, db); err != nil || bad != 0 {
		t.Fatalf("chain: %d %v", bad, err)
	}
	if _, err := db.Exec(`UPDATE audit_log SET action = 'x'`); err == nil {
		t.Fatal("an audit row was changed")
	}
	if _, err := db.Exec(`DELETE FROM audit_log`); err == nil {
		t.Fatal("audit rows were deleted")
	}
	// an edit made around the triggers breaks the chain
	db.Exec(`DROP TRIGGER audit_log_no_update`)
	db.Exec(`UPDATE audit_log SET detail = '{"method":"password"}' WHERE id = 1`)
	if bad, _ := Verify(ctx, db); bad != 1 {
		t.Fatalf("tampering not found: %d", bad)
	}
}
