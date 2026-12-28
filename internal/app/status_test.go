package app

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"progress-bar-3000/internal/config"
	"progress-bar-3000/internal/input"
	"progress-bar-3000/internal/progress"
)

func TestStatusSnapshotFollowsOrderAndPreservesState(t *testing.T) {
	m := NewModel(config.Config{Format: "%{bar}", OnComplete: "secret hook", Bars: []config.Bar{{Name: "api"}, {Name: "run"}}}, progress.State{})
	if err := barBatch(t, &m, "@pin-top run", "@complete-on run", `{"type":"update","bar":"api","value":2.5,"phases":[{"name":"fetch","subphases":["a","b"]},"test","save"],"phase":"fetch","subphase":"b","format":"%{value:1}"}`); err != nil {
		t.Fatal(err)
	}
	var result []byte
	err := applyRequest(context.Background(), config.Config{InputMode: config.InputModeAuto}, input.Request{Status: true, StatusBar: "api", ReplyStatus: func(data []byte, err error) error {
		if err != nil {
			t.Fatal(err)
		}
		result = data
		return nil
	}}, func(msg tea.Msg) { next, _ := m.Update(msg); m = next.(Model) })
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(result), "secret hook") {
		t.Fatal("exposed hook")
	}
	var got struct {
		PID   int    `json:"pid"`
		Owner string `json:"complete_on"`
		Bars  []struct {
			Name, Status, Subphase, Format string
			Index                          int    `json:"bar_index"`
			Source                         string `json:"total_source"`
			Value                          float64
			Generation                     uint64
		}
	}
	if err := json.Unmarshal(result, &got); err != nil {
		t.Fatal(err)
	}
	if got.PID == 0 || got.Owner != "run" || len(got.Bars) != 1 {
		t.Fatalf("bad snapshot %s", result)
	}
	b := got.Bars[0]
	if b.Name != "api" || b.Value != 2.5 || b.Status != "running" || b.Generation != 1 || b.Index != 1 || b.Format != "%{value:1}" || b.Source != "phases" || b.Subphase != "b" {
		t.Fatalf("bad bar %s", result)
	}
}
func TestLingerCanBeCancelled(t *testing.T) {
	m := NewModel(config.Config{AutoClose: true, Linger: time.Millisecond}, progress.State{Total: 1})
	n, tick := m.Update(batchMsg{Events: []input.Event{{Kind: input.KindTick}}})
	if tick == nil {
		t.Fatal("missing linger timer")
	}
	n, _ = n.Update(batchMsg{Events: []input.Event{{Kind: input.KindReset}}})
	_, cmd := n.Update(tick())
	if cmd != nil {
		t.Fatal("stale timer ended a new job")
	}
}

func TestIdleRendererSleepsAndWakes(t *testing.T) {
	m := NewModel(config.Config{Format: "%p", FPS: 30, Lerp: 0.2}, progress.State{Total: 10})
	next, cmd := m.Update(frameMsg{Now: time.Now()})
	if cmd != nil {
		t.Fatal("idle bar kept scheduling redraws")
	}
	_, cmd = next.Update(eventMsg{Event: input.Event{Kind: input.KindValue, Value: 5}, Now: time.Now()})
	if cmd == nil {
		t.Fatal("a new fill did not restart frames")
	}
}

func TestClockViewWakesImmediatelyForMotion(t *testing.T) {
	m := NewModel(config.Config{Format: "%p %{timer}", FPS: 30, Lerp: 0.2}, progress.State{Total: 10, StartedAt: time.Now()})
	next, clock := m.Update(frameMsg{Now: time.Now()})
	if clock == nil {
		t.Fatal("clock stopped")
	}
	_, cmd := next.Update(eventMsg{Event: input.Event{Kind: input.KindValue, Value: 5}, Now: time.Now()})
	if cmd == nil {
		t.Fatal("motion delayed until the next clock refresh")
	}
}
