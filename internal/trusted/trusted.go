// Package trusted carries facts that only code inside this process may set on a request: the
// sample-data generator uses it to give events a country and heatmap clicks a time in the past.
// Nothing a browser sends can reach these values; they live on the request's context.
package trusted

import (
	"context"
	"time"
)

type key int

const (
	countryKey key = iota
	nowKey
)

func WithCountry(ctx context.Context, cc string) context.Context {
	return context.WithValue(ctx, countryKey, cc)
}

// Country is the two-letter code set in-process, or "".
func Country(ctx context.Context) string {
	s, _ := ctx.Value(countryKey).(string)
	return s
}

func WithNow(ctx context.Context, t time.Time) context.Context {
	return context.WithValue(ctx, nowKey, t)
}

// Now is the time set in-process, or the real time.
func Now(ctx context.Context) time.Time {
	if t, ok := ctx.Value(nowKey).(time.Time); ok {
		return t
	}
	return time.Now()
}
