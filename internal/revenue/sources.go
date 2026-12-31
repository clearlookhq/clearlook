package revenue

import (
	"github.com/clearlookhq/clearlook/internal/sources"
)

/* Named sources (revenue PRD 5.3): referrers and utm_source values grouped the way people think of
 * them, so a revenue row reads "X", not "t.co". Anything not named keeps its own domain or tag.
 * A touch with no referrer and no tag is Unknown (never "Direct" on the revenue page: it is
 * usually WhatsApp, a DM or a friend). */

// Unknown is a sale with no source
const Unknown = "Unknown"

// SourceName is the named source of a touch: the utm_source tag first (the seller chose it), then
// the referrer, then Unknown
func SourceName(t Touch) string {
	for _, v := range []string{t.Source, t.Referrer} {
		if n := sources.Name(v); n != "" {
			return n
		}
	}
	return Unknown
}
