package capture

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/clearlookhq/clearlook/internal/leads"
)

// leadBody is what a form marked data-clearlook-lead sends: the answers the visitor typed and chose
// to send, never into the event stream. The page sends a $lead event with the same reference, which
// ties the lead to its visit.
type leadBody struct {
	Key       string        `json:"key"`
	Reference string        `json:"reference"`
	Form      string        `json:"form"`
	Page      string        `json:"page"`
	Fields    []leads.Field `json:"fields"`
}

// lead: POST /v1/lead. sendBeacon sends text/plain, so no preflight; the body is read as JSON
// whatever its type.
func (h *Handler) lead(w http.ResponseWriter, r *http.Request) {
	cors(w, r)
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 16<<10))
	if err != nil {
		problem(w, 413, "payload_too_large", "A lead is at most 16 KB.", 0)
		return
	}
	var b leadBody
	if json.Unmarshal(raw, &b) != nil {
		problem(w, 400, "invalid_body", "The body is not valid JSON.", 0)
		return
	}
	key := keyFrom(r, b.Key)
	if key == "" {
		problem(w, 401, "invalid_key", "Send your write key as key.", 0)
		return
	}
	info, err := h.lookup(r.Context(), key)
	if err != nil {
		problem(w, 503, "unavailable", "Key lookup is unavailable. Retry shortly.", 5)
		return
	}
	if info == nil {
		noteBadKey(clientIP(r))
		problem(w, 401, "invalid_key", "This write key is unknown or revoked.", 0)
		return
	}
	if code, msg := h.gate(r, info); code != "" {
		problem(w, 403, code, msg, 0)
		return
	}
	if !leads.ValidRef(b.Reference) || len(b.Fields) == 0 {
		problem(w, 400, "invalid_lead", "A lead needs a reference (ld_ and 24 hex) and at least one answer.", 0)
		return
	}
	saved, err := leads.Save(r.Context(), h.Meta.DB(), info.ProjectID, b.Reference, b.Form, b.Page, b.Fields, time.Now())
	if errors.Is(err, leads.ErrFull) {
		problem(w, 429, "rate_limited", "This site took its leads for today.", 3600)
		return
	}
	if err != nil {
		slog.Error("capture: lead", "err", err)
		problem(w, 503, "unavailable", "The lead couldn't be kept. Retry shortly.", 5)
		return
	}
	writeJSON(w, 200, map[string]any{"status": "ok", "saved": saved})
}
