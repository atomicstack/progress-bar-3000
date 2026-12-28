package input

import (
	"fmt"
	"strings"

	fmtx "progress-bar-3000/internal/format"
)

// Compile every row before applying any events in the batch. A non-nil
// empty detail list hides inherited rows until the override is reset.
func formatEvent(kind Kind, rows []string, strict bool) (Event, error) {
	event := Event{Kind: kind, Templates: make([]fmtx.Template, 0, len(rows))}
	for i, row := range rows {
		if strings.ContainsAny(row, "\r\n\x00") {
			return Event{}, fmt.Errorf("%s row %d must be a single line", kind, i+1)
		}
		if kind == KindFormat && strings.TrimSpace(row) == "" {
			return Event{}, fmt.Errorf("format requires a nonempty template")
		}
		if row == "" {
			continue
		}
		t, err := fmtx.Parse(row)
		if err == nil && strict {
			err = fmtx.ValidateStrict(row)
		}
		if err != nil {
			return Event{}, fmt.Errorf("%s row %d: %w", kind, i+1, err)
		}
		event.Templates = append(event.Templates, t)
	}
	return event, nil
}
