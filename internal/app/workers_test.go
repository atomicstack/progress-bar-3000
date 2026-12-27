package app

import (
	"testing"

	"progress-bar-3000/internal/config"
	"progress-bar-3000/internal/progress"
)

func TestWorkerRun(t *testing.T) {
	m := NewModel(config.Config{Format: "%{label} move %{value}/%{total}", OnComplete: "true", CompleteOn: "run", Bars: []config.Bar{{Name: "run"}, {Name: "w"}}}, progress.State{Total: 1})
	if err := barBatch(t, &m, "@bar run @label overall", "@bar-index 1 @reset", "@bar w @set-total 85", "@bar-index 1 @label 2026-12-06 56/92", `{"type":"value","bar_index":1,"value":10}`); err != nil {
		t.Fatal(err)
	}
	if got := m.View().Content; got != "overall move 0/1\n2026-12-06 56/92 move 10/85" {
		t.Fatal(got)
	}
	if err := barBatch(t, &m, "@bar w @value 85"); err != nil || m.hooks.tail != nil {
		t.Fatalf("worker closed pane: %v", err)
	}
	if err := barBatch(t, &m, "@remove-bar run"); err == nil {
		t.Fatal("removed completion owner")
	}
	if err := barBatch(t, &m, "@bar-index 2 @tick"); err == nil {
		t.Fatal("unknown index accepted")
	}
	if err := barBatch(t, &m, "@bar w @reset", "@bar-index 0 @tick"); err != nil || m.hooks.tail == nil {
		t.Fatalf("run did not complete: %v", err)
	}
	if err := m.hooks.wait(); err != nil {
		t.Fatal(err)
	}
}
