// Package observability records span names and durations on the process log.
// Attributes are ids and counts. Narrations and tokens are not recorded.
package observability

import (
	"log/slog"
	"time"
)

func Span(log *slog.Logger, name string, started time.Time, attrs ...any) {
	if log == nil {
		log = slog.Default()
	}
	fields := append([]any{"span", name, "duration_ms", time.Since(started).Milliseconds()}, attrs...)
	log.Info("span", fields...)
}
