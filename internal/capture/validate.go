package capture

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// What a valid event is (PRD 8.13.3, 8.13.7, 8.14). Same rules as packages/schema/src/events.ts.

const (
	bodyBytes          = 5 << 20
	eventsPerBatch     = 1000
	eventBytes         = 256 << 10
	nameLength         = 200
	maxDepth           = 10
	stringBytes        = 64 << 10
	propertiesPerEvent = 1000
	futureSkew         = 10 * time.Minute
)

var earliest = time.Date(2015, 1, 1, 0, 0, 0, 0, time.UTC).UnixMilli()

var reservedEvents = set("$pageview", "$pageleave", "$heartbeat", "$identify", "$groupidentify", "$autocapture", "$rageclick", "$deadclick",
	"$exception", "$web_vitals", "$flag_exposure", "$feature_flag_called", "$survey_shown", "$survey_answered", "$survey_dismissed",
	"$consent_granted", "$consent_denied", "$screen", "$app_installed", "$app_updated", "$app_opened", "$app_backgrounded",
	"$sdk_error", "$queue_overflow", "$process_profile", "$verify", "$script_inventory", "$contact", "$payment", "$checkout", "$lead")

var reservedProps = set("$scroll_depth", "$engaged_ms", "$current_url", "$release", "$status", "$lcp", "$inp", "$cls", "$fcp", "$ttfb", "$fps", "$language", "$timezone", "$flag", "$variant", "$flag_reason", "$flag_rule", "$flag_version", "$feature_flag", "$feature_flag_response", "$pathname", "$host", "$referrer", "$title", "$screen_width", "$screen_height", "$viewport_width",
	"$viewport_height", "$lib", "$lib_version", "$os", "$os_version", "$device_model", "$app_version", "$app_build",
	"$screen_name", "$session_id", "$window_id", "$set", "$set_once", "$unset", "$groups", "$ip", "$gpc", "$revenue",
	"$currency", "$utm_source", "$utm_medium", "$utm_campaign", "$utm_term", "$utm_content", "$gclid", "$fbclid", "$msclkid",
	"$group_type", "$group_key", "$group_set")

// BlockedIDs would silently merge unrelated people (PRD 7.4); the worker drops them.
var BlockedIDs = set("anonymous", "guest", "null", "undefined", "0", "[object object]", "email", "true", "false", "", "-1",
	"00000000-0000-0000-0000-000000000000")

var uuidRe = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func set(xs ...string) map[string]bool {
	m := make(map[string]bool, len(xs))
	for _, x := range xs {
		m[x] = true
	}
	return m
}

type rejection struct {
	Index   int    `json:"index"`
	ID      string `json:"id,omitempty"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

func depth(v any, d int) int {
	if d > maxDepth {
		return d
	}
	m := d
	switch x := v.(type) {
	case map[string]any:
		for _, y := range x {
			m = max(m, depth(y, d+1))
		}
	case []any:
		for _, y := range x {
			m = max(m, depth(y, d+1))
		}
	}
	return m
}

// validate checks one event and returns its properties, or why it was refused.
func validate(e incoming, i int, mode string) (map[string]any, *rejection) {
	bad := func(code, msg string) (map[string]any, *rejection) {
		return nil, &rejection{Index: i, ID: e.ID, Code: code, Message: msg}
	}
	if strings.TrimSpace(e.Event) == "" {
		return bad("missing_event_name", "event name is required")
	}
	if len(e.Event) > nameLength {
		return bad("invalid_property_type", fmt.Sprintf("event name is over %d characters", nameLength))
	}
	if !uuidRe.MatchString(e.ID) {
		return bad("invalid_uuid", "id must be a UUID (the SDK sends UUIDv7)")
	}
	if strings.HasPrefix(e.Event, "$") && !reservedEvents[e.Event] {
		return bad("reserved_name_misuse", fmt.Sprintf("'%s' is not a known $ event; drop the $ for custom events", e.Event))
	}
	if mode == "identified" && e.DeviceID == "" && (e.UserID == nil || *e.UserID == "") {
		return bad("missing_id_fields", "send device_id or user_id")
	}
	props := map[string]any{}
	if len(e.Properties) > 0 && string(e.Properties) != "null" {
		if err := json.Unmarshal(e.Properties, &props); err != nil {
			return bad("invalid_property_type", "properties must be an object")
		}
		if len(props) > propertiesPerEvent {
			return bad("event_too_large", fmt.Sprintf("over %d properties", propertiesPerEvent))
		}
		for k, v := range props {
			if len(k) > nameLength {
				return bad("invalid_property_type", fmt.Sprintf("property '%s…' name is too long", k[:40]))
			}
			if strings.HasPrefix(k, "$") && !reservedProps[k] {
				return bad("reserved_name_misuse", fmt.Sprintf("'%s' is not a known $ property; drop the $", k))
			}
			if s, ok := v.(string); ok && len(s) > stringBytes {
				return bad("event_too_large", fmt.Sprintf("property '%s' is over 64 KB", k))
			}
		}
		if depth(props, 0) > maxDepth {
			return bad("invalid_property_type", fmt.Sprintf("properties nest deeper than %d", maxDepth))
		}
		if len(e.Properties) > eventBytes {
			return bad("event_too_large", "event is over 256 KB")
		}
	}
	return props, nil
}

// correctTimestamp: stored time = received − (sent_at − client timestamp) (PRD 6.3.4). Times more
// than 10 minutes ahead are clamped; times before 2015 are refused.
func correctTimestamp(clientTs, sentAt string, received int64, historical bool) (ts, client int64, status string, ok bool) {
	c, cerr := parseTime(clientTs)
	if historical {
		if cerr != nil || c < earliest {
			return 0, 0, "", false
		}
		return c, c, "imported", true
	}
	if cerr != nil {
		c = received
	}
	ts, status = c, "ok"
	if s, err := parseTime(sentAt); err == nil {
		ts = received - (s - c)
		if abs(ts-c) >= 1000 {
			status = "skew_corrected"
		}
	}
	if ts > received+futureSkew.Milliseconds() {
		ts, status = received, "future_clamped"
	}
	if ts < earliest {
		return 0, 0, "", false
	}
	return ts, c, status, true
}

func parseTime(s string) (int64, error) {
	if s == "" {
		return 0, fmt.Errorf("empty")
	}
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.000Z07:00", "2006-01-02 15:04:05"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UnixMilli(), nil
		}
	}
	return 0, fmt.Errorf("unreadable time %q", s)
}

func abs(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}
