package app

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"progress-bar-3000/internal/config"
	"progress-bar-3000/internal/input"
	"progress-bar-3000/internal/progress"
)

func barBatch(t *testing.T, m *Model, lines ...string) error {
	t.Helper()
	var events []input.Event
	for _, line := range lines {
		event, err := input.ParseLine(config.InputModeAuto, line)
		if err != nil {
			t.Fatal(err)
		}
		events = append(events, event)
	}
	var reply error
	called := false
	next, _ := m.Update(batchMsg{Events: events, Now: time.Unix(42, 0), Reply: func(err error) error { called = true; reply = err; return nil }})
	if !called {
		t.Fatal("missing acknowledgement")
	}
	*m = next.(Model)
	return reply
}

func TestNamedBarsIndependent(t *testing.T) {
	cfg := config.Config{Format: "%{bar} %{value:1}/%{total} %{percent:1} %{phase} %{label} %{meta:id}", DetailFormats: []string{"%{subphase}"}}
	m := NewModel(cfg, progress.State{Total: 2, Phases: []string{"build", "test"}})
	err := barBatch(t, &m, "@add-bar web=bundle,deploy", "@bar main @set-subphases compile,link", "@bar main @subphase-name link", "@bar main @label server", "@bar main @meta id=api",
		`{"type":"reset","bar":"web","total":10,"phases":["bundle",{"name":"deploy","subphases":["stage","ship"]}]}`,
		`{"type":"value","bar":"web","value":2.5,"phase":"deploy","subphase":"ship"}`, "@bar web @label site", "@bar web @meta id=ui")
	if err != nil {
		t.Fatal(err)
	}
	want := "main 0.0/2 0.0% build [link] server api\nlink\nweb 2.5/10 25.0% deploy [ship] site ui\nship"
	if got := m.View().Content; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if err := barBatch(t, &m, "@bar web @reset"); err != nil {
		t.Fatal(err)
	}
	if got := m.View().Content; got != "main 0.0/2 0.0% build [link] server api\nlink\nweb 0.0/10 0.0% bundle  \n" {
		t.Fatal(got)
	}
}

func TestNamedBarsRejectWholeBatch(t *testing.T) {
	m := NewModel(config.Config{Format: "%{bar} %{value}"}, progress.State{})
	if err := barBatch(t, &m, "@add-bar web=one,two"); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"@bar typo @tick", "@add-bar web", "@remove-bar typo", "@tick"} {
		before := m.View().Content
		if err := barBatch(t, &m, "@bar main @tick", bad); err == nil || m.View().Content != before {
			t.Fatalf("batch with %q: %v, %q", bad, err, m.View().Content)
		}
	}
	if err := barBatch(t, &m, "@remove-bar web", "@bar web @tick"); err == nil {
		t.Fatal("routed to a removed bar")
	}
	if err := barBatch(t, &m, "@remove-bar main", "@remove-bar web", "@add-bar web=clean", "@bar web @tick"); err != nil {
		t.Fatal(err)
	}
	if got := m.View().Content; got != "web 1" {
		t.Fatal(got)
	}
}

func TestNamedBarsCompleteTogether(t *testing.T) {
	var out bytes.Buffer
	m := NewModel(config.Config{Format: "%{bar}", OnComplete: "printf done"}, progress.State{Total: 1})
	m.hooks.output = &out
	if err := barBatch(t, &m, "@tick", "@add-bar web=a,b"); err != nil {
		t.Fatal(err)
	}
	if m.hooks.tail != nil {
		t.Fatal("premature cleanup")
	}
	if err := barBatch(t, &m, "@bar web @value 2"); err != nil {
		t.Fatal(err)
	}
	if err := barBatch(t, &m, "@bar web @reset", "@bar web @value 2"); err != nil {
		t.Fatal(err)
	}
	if err := m.hooks.wait(); err != nil || out.String() != "donedone" {
		t.Fatalf("hooks %q, %v", out.String(), err)
	}
}

func TestNamedBarsResizeFailureIsAtomic(t *testing.T) {
	cfg := config.Config{Format: "%{bar} %{value}", DetailFormats: []string{"%{phases}"}, ResizePane: func(rows int) error {
		if rows != 4 {
			t.Fatalf("expected 4 rows, got %d", rows)
		}
		return context.DeadlineExceeded
	}}
	m := NewModel(cfg, progress.State{})
	if err := barBatch(t, &m, "@tick", "@add-bar web=a,b"); err == nil || m.View().Content != "main 0\n" {
		t.Fatalf("failed resize mutated model: %q, %v", m.View().Content, err)
	}
}

func TestNamedBarsRespectExplicitLayout(t *testing.T) {
	cfg := config.Config{Format: "%p %{percent}", DetailFormats: []string{"%{bar-index} %{bar}"}, Bars: []config.Bar{{Name: "api"}, {Name: "web"}}, Width: 2, ColorMode: config.ColorModeNone}
	m := NewModel(cfg, progress.State{Total: 10})
	got := strings.Split(stripANSI(m.View().Content), "\n")
	if len(got) != 4 || strings.Contains(got[0], "api") || got[1] != "0 api" || got[3] != "1 web" {
		t.Fatalf("explicit layout changed: %q", got)
	}
}

func TestNamedBarsDefaultLayout(t *testing.T) {
	m := barWidthModel("%p %{percent}", 0)
	m.cfg.WidthFull = true
	if err := barBatch(t, &m, "@add-bar web=a,b", "@bar web @set-subphases pack,zip"); err != nil {
		t.Fatal(err)
	}
	next, _ := m.Update(tea.WindowSizeMsg{Width: 32, Height: 4})
	rows := strings.Split(stripANSI(next.(Model).View().Content), "\n")
	if len(rows) != 4 || !strings.HasPrefix(rows[0], "main ") || !strings.HasPrefix(rows[2], "web ") || !strings.Contains(rows[3], "[a] [pack]") || len([]rune(rows[2])) != 32 {
		t.Fatalf("rows: %q", rows)
	}
}
