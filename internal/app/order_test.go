package app

import (
	"testing"

	"progress-bar-3000/internal/config"
	"progress-bar-3000/internal/progress"
)

func orderModel() Model {
	return NewModel(config.Config{
		Format: "%{bar-index} %{bar} %{value}",
		Bars:   []config.Bar{{Name: "zulu"}, {Name: "alpha"}, {Name: "beta"}},
	}, progress.State{Total: 10})
}

func requireOrder(t *testing.T, m *Model, want string, events ...string) {
	t.Helper()
	if len(events) > 0 {
		if err := barBatch(t, m, events...); err != nil {
			t.Fatal(err)
		}
	}
	if got := m.View().Content; got != want {
		t.Fatalf("after %q got %q, want %q", events, got, want)
	}
}

func TestBarOrderSortAndMove(t *testing.T) {
	m := orderModel()
	requireOrder(t, &m, "0 zulu 0\n1 alpha 0\n2 beta 0")
	requireOrder(t, &m, "0 alpha 1\n1 beta 0\n2 zulu 0", "@sort-bars name", "@bar-index 0 @tick")
	requireOrder(t, &m, "0 alpha 1\n1 apple 3\n2 beta 0\n3 zulu 0", "@add-bar apple", "@bar-index 1 @value 3")
	requireOrder(t, &m, "0 zulu 1\n1 alpha 1\n2 apple 3\n3 beta 0", "@move-bar zulu 0", "@bar-index 0 @tick")
	requireOrder(t, &m, "0 alpha 1\n1 apple 3\n2 beta 0\n3 zulu 1\n4 aardvark 0",
		`{"type":"move_bar","bar":"zulu","index":3}`, "@add-bar aardvark")
	requireOrder(t, &m, "0 zulu 1\n1 beta 0\n2 apple 3\n3 aardvark 0\n4 alpha 0",
		"@remove-bar alpha", "@add-bar alpha", `{"type":"sort_bars","by":"index"}`)
}

func TestBarOrderNewestFirst(t *testing.T) {
	m := orderModel()
	requireOrder(t, &m, "0 beta 0\n1 alpha 0\n2 zulu 0", "@sort-bars newest-first")
	// All events in barBatch share a timestamp. Resets must keep event order.
	requireOrder(t, &m, "0 alpha 2\n1 zulu 0\n2 beta 0",
		"@bar zulu @reset", "@bar-index 1 @reset", "@bar-index 1 @value 2")
	requireOrder(t, &m, "0 alpha 2\n1 zulu 0\n2 beta 3", "@bar beta @value 3")
	requireOrder(t, &m, "0 new 0\n1 alpha 2\n2 zulu 0\n3 beta 3", "@add-bar new")
	requireOrder(t, &m, "0 beta 0\n1 new 0\n2 alpha 2\n3 zulu 0",
		"@sort-bars name", "@bar beta @set-phases one,two", "@sort-bars newest-first")
}

func TestBarOrderOldestFirst(t *testing.T) {
	m := orderModel()
	requireOrder(t, &m, "0 zulu 0\n1 alpha 0\n2 beta 0", `{"type":"sort_bars","by":"oldest-first"}`)
	requireOrder(t, &m, "0 alpha 0\n1 beta 0\n2 zulu 3", "@bar-index 0 @reset", "@bar-index 0 @value 3")
	requireOrder(t, &m, "0 alpha 1\n1 beta 0\n2 zulu 3\n3 new 0", "@add-bar new", "@bar alpha @tick")
	requireOrder(t, &m, "0 zulu 3\n1 new 0\n2 beta 0\n3 alpha 0",
		"@bar beta @set-phases one,two", "@bar alpha @reset")
	requireOrder(t, &m, "0 alpha 0\n1 beta 0\n2 new 0\n3 zulu 3", "@sort-bars newest-first")
	requireOrder(t, &m, "0 zulu 3\n1 new 0\n2 beta 0\n3 alpha 0", "@sort-bars oldest-first")
	requireOrder(t, &m, "0 zulu 3\n1 alpha 0\n2 beta 0\n3 new 0", "@sort-bars index")
}

func TestBarOrderRejectsWholeBatch(t *testing.T) {
	for _, bad := range []string{"@move-bar alpha 3", "@move-bar missing 0", "@bar-index 3 @tick"} {
		m := orderModel()
		if err := barBatch(t, &m, "@sort-bars name", "@bar alpha @tick", "@bar zulu @reset", bad); err == nil {
			t.Fatalf("accepted %q", bad)
		}
		requireOrder(t, &m, "0 zulu 0\n1 alpha 0\n2 beta 0\n3 aardvark 0", "@add-bar aardvark")
		requireOrder(t, &m, "0 aardvark 0\n1 beta 0\n2 alpha 0\n3 zulu 0", "@sort-bars newest-first")
	}
}

func TestBarOrderPreservesWorkers(t *testing.T) {
	m := NewModel(config.Config{Format: "%{bar} %{phase} %{label} %{meta:id}", Bars: []config.Bar{{Name: "run"}, {Name: "job", Phases: []string{"play"}}}, CompleteOn: "run", OnComplete: "true"}, progress.State{Total: 1})
	requireOrder(t, &m, "job play [end] game abc\nrun   ",
		"@bar job @set-subphases start,end", "@bar job @subphase-name end", "@bar job @label game", "@bar job @meta id=abc", "@sort-bars name", "@bar-index 0 @tick")
	if m.hooks.tail != nil {
		t.Fatal("worker closed pane")
	}
	if err := barBatch(t, &m, "@move-bar run 0", "@bar-index 0 @tick"); err != nil || m.hooks.tail == nil {
		t.Fatalf("completion owner lost: %v", err)
	}
	if err := m.hooks.wait(); err != nil {
		t.Fatal(err)
	}
}

func TestBarPinsLive(t *testing.T) {
	m := orderModel()
	requireOrder(t, &m, "0 beta 0\n1 alpha 1\n2 zulu 0",
		"@sort-bars name", "@pin-top beta", "@pin-bottom zulu", "@bar-index 1 @tick")
	requireOrder(t, &m, "0 beta 0\n1 aardvark 0\n2 alpha 1\n3 zulu 0", "@add-bar aardvark")
	requireOrder(t, &m, "0 beta 0\n1 alpha 2\n2 aardvark 0\n3 zulu 0",
		"@sort-bars newest-first", "@bar-index 2 @reset", "@bar-index 2 @value 2", "@bar zulu @reset")
	requireOrder(t, &m, "0 beta 0\n1 aardvark 0\n2 alpha 2\n3 zulu 0", "@sort-bars oldest-first")
	requireOrder(t, &m, "0 aardvark 0\n1 alpha 2\n2 zulu 0\n3 beta 0",
		`{"type":"pin_top","bar":"aardvark"}`, `{"type":"pin_bottom","bar":"beta"}`, "@pin-bottom zulu")
	requireOrder(t, &m, "0 aardvark 0\n1 alpha 2\n2 beta 0\n3 zulu 0",
		"@sort-bars index", `{"type":"unpin","bar":"beta"}`)
	requireOrder(t, &m, "0 zulu 0\n1 alpha 2\n2 beta 0\n3 aardvark 0",
		"@unpin aardvark", "@unpin zulu", "@unpin zulu")
}

func TestBarPinsManualAndRemoval(t *testing.T) {
	m := orderModel()
	requireOrder(t, &m, "0 beta 0\n1 zulu 0\n2 alpha 0", "@pin-top beta", "@pin-bottom alpha")
	for _, bad := range []string{"@move-bar beta 1", "@move-bar zulu 0", "@move-bar zulu 2", "@pin-bottom unknown", "@unpin unknown"} {
		if err := barBatch(t, &m, "@bar zulu @tick", bad); err == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
	requireOrder(t, &m, "0 beta 0\n1 new 0\n2 zulu 0\n3 alpha 0", "@add-bar new", "@move-bar new 1")
	requireOrder(t, &m, "0 beta 0\n1 new 0\n2 zulu 0\n3 extra 0\n4 alpha 0", "@add-bar extra")
	requireOrder(t, &m, "0 new 0\n1 zulu 0\n2 extra 0\n3 alpha 0\n4 beta 0",
		"@remove-bar beta", "@remove-bar alpha", "@add-bar alpha", "@add-bar beta")
	if err := barBatch(t, &m, "@pin-top zulu", "@pin-bottom extra", "@move-bar alpha 0"); err == nil {
		t.Fatal("accepted move into pinned position")
	}
	requireOrder(t, &m, "0 alpha 0\n1 beta 0\n2 extra 0\n3 new 0\n4 zulu 0", "@sort-bars name")
}

func TestBarPinsCompletionOwner(t *testing.T) {
	m := NewModel(config.Config{Format: "%{bar} %{value}", Bars: []config.Bar{{Name: "run"}, {Name: "job"}}, CompleteOn: "run", OnComplete: "true"}, progress.State{Total: 1})
	requireOrder(t, &m, "job 1\nrun 0", "@pin-bottom run", "@pin-top job", "@bar-index 0 @tick")
	if m.hooks.tail != nil {
		t.Fatal("pinned worker closed pane")
	}
	if err := barBatch(t, &m, "@remove-bar run"); err == nil {
		t.Fatal("removed completion owner")
	}
	if err := barBatch(t, &m, "@bar-index 1 @tick"); err != nil || m.hooks.tail == nil {
		t.Fatalf("completion owner lost: %v", err)
	}
	if err := m.hooks.wait(); err != nil {
		t.Fatal(err)
	}
}

func TestBarPinsUnpinDuringReset(t *testing.T) {
	m := orderModel()
	// Unpinning an older bar should not move the resetting worker mid-batch.
	requireOrder(t, &m, "0 alpha 7\n1 beta 0\n2 zulu 0",
		"@sort-bars newest-first", "@pin-bottom zulu", "@bar-index 1 @reset", "@unpin zulu", "@bar-index 1 @value 7")
}

func TestBarPinsImplicitMain(t *testing.T) {
	m := NewModel(config.Config{
		Format: "%{bar-index} %{bar} %{value}", BarSort: config.SortNewestFirst,
		BarPins: config.BarPins{Top: []string{"main"}},
	}, progress.State{Total: 10})
	requireOrder(t, &m, "0 main 3\n1 job 0", "@value 3", "@add-bar job")
	requireOrder(t, &m, "0 job 0\n1 main 3", "@unpin main")
}
