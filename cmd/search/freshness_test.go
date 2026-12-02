package search //nolint:testpackage // Use a fixed clock to check the exact warning boundary.

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
	"time"
)

func TestLogDataFreshness(t *testing.T) {
	t.Parallel()

	updatedAt := time.Date(2026, time.December, 2, 10, 0, 0, 0, time.UTC)
	cutoff := updatedAt.Add(90 * 24 * time.Hour)

	const dateMessage = "using FAA data from 2026-12-02"

	for _, test := range []struct {
		name     string
		now      time.Time
		override string
		wantWarn bool
	}{
		{name: "before cutoff", now: cutoff.Add(-time.Nanosecond)},
		{name: "at cutoff", now: cutoff},
		{name: "after cutoff", now: cutoff.Add(time.Nanosecond), wantWarn: true},
		{name: "custom database", now: cutoff.Add(time.Nanosecond), override: "/data/custom.sqlite", wantWarn: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			var buffer bytes.Buffer

			logger := slog.New(slog.NewJSONHandler(&buffer, nil))
			logDataFreshness(t.Context(), logger, updatedAt, test.now, test.override)

			output := buffer.String()
			if !strings.Contains(output, `"level":"INFO","msg":"`+dateMessage+`"`) {
				t.Errorf("expected refresh information, got %s", output)
			}

			warned := strings.Contains(output, `"level":"WARN"`)
			if warned != test.wantWarn || (warned && !strings.Contains(output, "Run faadb update")) {
				t.Errorf("want warning with an update hint = %v, got %s", test.wantWarn, output)
			}

			if test.override != "" && (!strings.Contains(output, "same --db path") ||
				!strings.Contains(output, test.override)) {
				t.Errorf("expected an update hint for the selected database, got %s", output)
			}
		})
	}
}

func TestLogUnknownDataDate(t *testing.T) {
	t.Parallel()

	var buffer bytes.Buffer

	logger := slog.New(slog.NewJSONHandler(&buffer, nil))
	logDataFreshness(t.Context(), logger, time.Time{}, time.Now(), "")

	output := buffer.String()
	if !strings.Contains(output, `"level":"INFO","msg":"FAA data update date is unknown. Run faadb update`) ||
		strings.Contains(output, `"level":"WARN"`) {
		t.Errorf("expected an informational update hint, got %s", output)
	}
}
