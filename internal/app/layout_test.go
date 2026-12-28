package app

import (
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"progress-bar-3000/internal/config"
	"progress-bar-3000/internal/progress"
)

func TestLiveFormatInheritance(t *testing.T) {
	m := NewModel(config.Config{
		Format: "%{bar}", DetailFormats: []string{"original"},
		Bars: []config.Bar{{Name: "run"}, {Name: "job"}},
	}, progress.State{Total: 4})
	requireOrder(t, &m, "run\noriginal\njob 31.25%\noriginal",
		"@bar job @value 1.25", "@bar job @format %{bar} %{percent:2}")
	requireOrder(t, &m, "all run\n0/4\njob 31.25%\n1/4",
		"@format all %{bar}", "@detail-format %{value}/%{total}")
	requireOrder(t, &m, "all run\njob 31.25%\n1/4", "@bar-index 0 @detail-format")
	requireOrder(t, &m, "all run\njob 31.25%\nworker\n1.25\nall extra\n0/0",
		`{"type":"detail_format","bar":"job","templates":["worker","%{value:2}"]}`, "@add-bar extra")
	requireOrder(t, &m, "all run\nall job\n1/4\nall extra\n0/0", "@bar job @reset-format")
	requireOrder(t, &m, "run\njob\noriginal\nextra\noriginal", "@reset-format")
	requireOrder(t, &m, "run\noriginal\njob\noriginal\nextra\noriginal", `{"type":"reset_format","bar_index":0}`)
}

func TestLiveFormatFollowsBar(t *testing.T) {
	m := orderModel()
	requireOrder(t, &m, "beta 0\n1 alpha 0\n2 zulu 0",
		"@sort-bars name", `{"type":"format","bar_index":1,"template":"%{bar} %{value}"}`, "@pin-top beta")
	requireOrder(t, &m, "beta 0\n1 zulu 0\n2 alpha 0", "@bar beta @reset", "@sort-bars index")
	requireOrder(t, &m, "0 zulu 0\n1 alpha 0\n2 beta 0", "@remove-bar beta", "@add-bar beta")
}

func TestLiveFormatSingleToNamed(t *testing.T) {
	m := NewModel(config.Config{Format: "%p %{percent}", DetailFormats: []string{"old"}}, progress.State{})
	requireOrder(t, &m, "global main", "@format global %{bar}", "@detail-format")
	requireOrder(t, &m, "special\nglobal job", "@bar main @format special", "@add-bar job")
	requireOrder(t, &m, "global main\nglobal job", "@bar main @reset-format")
}

func TestLiveFormatPreservesState(t *testing.T) {
	m := NewModel(config.Config{Format: "old", Detail: "label", CompleteOn: "main", OnComplete: "true"}, progress.State{Total: 10})
	if err := barBatch(t, &m, "@set-phases load,play", "@value 2", "@set-subphases start,end", "@subphase-name end", "@label game", "@meta id=abc"); err != nil {
		t.Fatal(err)
	}
	before := m.bars[0].state
	requireOrder(t, &m, "play [end] abc 2\nlabel: game\n20.00%",
		"@format %{phase} %{meta:id} %{value}", `{"type":"detail_format","template":"%{percent:2}"}`)
	if !reflect.DeepEqual(before, m.bars[0].state) || m.hooks.tail != nil {
		t.Fatal("formatting changed progress or fired completion")
	}
	requireOrder(t, &m, "old\nlabel: game", "@reset-format")
}

func TestLiveFormatPhaseWidth(t *testing.T) {
	m := NewModel(config.Config{Format: "%{bar}", Lerp: 1, Bars: []config.Bar{
		{Name: "a", Phases: []string{"start", "middle", "finish"}}, {Name: "b", Phases: []string{"start", "middle", "finish"}},
	}}, progress.State{Total: 3})
	if err := barBatch(t, &m, "@bar a @phase-name finish", "@bar b @phase-name finish", "@detail-format %80{phases}", "@bar a @format %10{phases}"); err != nil {
		t.Fatal(err)
	}
	next, _ := m.Update(frameMsg{Now: time.Unix(43, 0)})
	m = next.(Model)
	if m.bars[0].phasesTarget == 0 || m.bars[1].phasesTarget != 0 {
		t.Fatal("phase scrolling did not respect individual widths")
	}
	if err := barBatch(t, &m, "@bar a @reset-format"); err != nil {
		t.Fatal(err)
	}
	next, _ = m.Update(frameMsg{Now: time.Unix(44, 0)})
	if next.(Model).bars[0].phasesOffset != 0 {
		t.Fatal("phase strip retained old width")
	}
}

func TestLiveFormatResizeAndRollback(t *testing.T) {
	m := orderModel()
	var heights []int
	m.cfg.ResizePane = func(rows int) error {
		heights = append(heights, rows)
		if rows > 6 {
			return errors.New("too tall")
		}
		return nil
	}
	requireOrder(t, &m, "0 zulu 0\n1 alpha 0\nx\ny\n2 beta 0\n3 new 0",
		"@detail-format d", "@bar alpha @detail-format x", "@add-bar new", "@detail-format",
		`{"type":"detail_format","bar":"alpha","templates":["x","y"]}`)
	for _, bad := range []string{"@bar missing @format x", "@detail-format too-many"} {
		if err := barBatch(t, &m, "@bar alpha @tick", "@bar beta @format hidden", "@pin-top new", bad); err == nil {
			t.Fatalf("accepted %s", bad)
		}
	}
	requireOrder(t, &m, "0 zulu 0\n1 alpha 0\nx\ny\n2 beta 0\n3 new 0")
	requireOrder(t, &m, "0 zulu 0\n1 alpha 0\n2 beta 0\n3 new 0", "@bar alpha @reset-format")
	if !slices.Equal(heights, []int{6, 9, 4}) {
		t.Fatalf("resize calls %v", heights)
	}
}
