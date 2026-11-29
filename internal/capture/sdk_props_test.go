package capture

import (
	"os"
	"regexp"
	"testing"
)

// every $ property the browser script sets must be one the server accepts, or a new script version
// would have all its events refused (found while adding $language and $timezone in 0.3.10)
func TestScriptPropertiesAreKnown(t *testing.T) {
	src, err := os.ReadFile("../../packages/sdk-web/src/index.ts")
	if err != nil {
		t.Skip("script source not here")
	}
	seen := 0
	for _, m := range regexp.MustCompile(`\bp\.(\$[a-z_]+)\s*=`).FindAllStringSubmatch(string(src), -1) {
		seen++
		if !reservedProps[m[1]] {
			t.Errorf("the script sets %s, which capture refuses as an unknown $ property", m[1])
		}
	}
	if seen < 10 {
		t.Fatalf("only %d properties found: the pattern no longer matches the script", seen)
	}
}
