package ask

import "github.com/clearlookhq/clearlook/internal/safehttp"

// the tests' fake servers listen on loopback, which a self-hosted server may reach
func init() { safehttp.AllowPrivate = true }
