package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/charmbracelet/x/ansi"

	"progress-bar-3000/internal/config"
)

func TestReportJSONUsesFinalStateAndSeparateHookOutput(t *testing.T) {
	cfg := config.Config{
		Output: "json", Total: 2, InputMode: config.InputModeAuto,
		OnStart: "printf started", OnComplete: "printf finished",
	}
	var out, stderr bytes.Buffer
	if err := Report(cfg, strings.NewReader("a\nb\n"), &out, &stderr); err != nil {
		t.Fatal(err)
	}
	if strings.ContainsAny(out.String(), "\x1b") || strings.Contains(out.String(), "printf") || stderr.String() != "startedfinished" {
		t.Fatalf("unexpected output %q, stderr %q", out.String(), stderr.String())
	}
	var result struct {
		Bars []struct {
			Name, Status, Label string
			Value               float64
			Total               int
		}
	}
	if err := json.Unmarshal(out.Bytes(), &result); err != nil {
		t.Fatalf("expected one JSON document: %v", err)
	}
	if len(result.Bars) != 1 {
		t.Fatalf("bars = %+v", result.Bars)
	}
	b := result.Bars[0]
	if b.Name != "main" || b.Value != 2 || b.Total != 2 || b.Status != "done" || b.Label != "b" {
		t.Fatalf("bar = %+v", b)
	}
}

func TestReportPlain(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name        string
		cfg         config.Config
		lines, want string
	}{
		{
			"literal every line", config.Config{InputMode: config.InputModeLiteral, Total: 4},
			"@finish\n\n{bad\n@tick\n", "main 4/4 done @tick\n",
		},
		{
			"no ANSI or extra rows", config.Config{},
			"@value 2.5\n" + `{"type":"label","label":"\u001b[31mred\u001b[0m\nnext"}`, "main 2.5/? running red next\n",
		},
		{
			"all workers in final order", config.Config{MaxRows: 1},
			"@add-bar job=fetch,save\n@bar job @tick\n@pin-top job\n@bar main @fail\n", "job 1/2 running\nmain 0/? failed\n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.cfg.Output = "plain"
			var out bytes.Buffer
			if err := Report(tc.cfg, strings.NewReader(tc.lines), &out, nil); err != nil {
				t.Fatal(err)
			}
			if got := out.String(); got != tc.want {
				t.Fatalf("plain summary = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestReportCheckAndPreviewAreSideEffectFree(t *testing.T) {
	for _, mode := range []string{"check", "preview"} {
		t.Run(mode, func(t *testing.T) {
			cfg := config.Config{
				Output: mode, OnStart: "printf start && exit 2", OnComplete: "printf done && exit 3",
				ResizePane: func(rows int) error { t.Fatalf("attempted resize to %d", rows); return nil },
				Format:     "%{status} %{label}", PreviewWidth: 9, Total: 1,
			}
			lines := "@detail-format %{value}/%{total}\n@on-complete printf replaced && exit 4\n@tick\n@label 界界界界\n"
			var out, stderr bytes.Buffer
			if err := Report(cfg, strings.NewReader(lines), &out, &stderr); err != nil {
				t.Fatal(err)
			}
			if stderr.Len() != 0 {
				t.Fatalf("%s ran a command: %s", mode, stderr.String())
			}
			want := ""
			if mode == "preview" {
				want = "done 界界\n1/1\n"
			}
			if out.String() != want {
				t.Fatalf("output = %q, want %q", out.String(), want)
			}
		})
	}
}

func TestReportPreviewUsesWorkerConfigAndSettledBar(t *testing.T) {
	t.Parallel()
	cfg := config.Config{
		Output: "preview", PreviewWidth: 12, WidthFull: true, Style: config.StylePlain,
		Format: "%p %{value}/%{total}", ColorMode: config.ColorModeNone,
		Initial: []string{`{"type":"update","total":4,"value":2}`},
	}
	var out bytes.Buffer
	if err := Report(cfg, strings.NewReader("@value 4\n"), &out, nil); err != nil {
		t.Fatal(err)
	}
	got := strings.TrimSuffix(out.String(), "\n")
	if ansi.StringWidth(got) != 12 || got != "======== 4/4" {
		t.Fatalf("preview = %q", got)
	}
}

func TestReportErrorsIdentifyInputLine(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		cfg     config.Config
		badLine string
	}{
		{"missing value", config.Config{Output: "check"}, `{"type":"value"}`},
		{"strict check", config.Config{Output: "check"}, `{"type":"tick","value":2}`},
		{"strict output", config.Config{Output: "json", Strict: true}, `@bar main {"type":"tick","total":2}`},
		{"unknown target", config.Config{Output: "plain"}, "@bar typo @tick"},
		{"invalid template", config.Config{Output: "preview"}, "@format %"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			err := Report(tc.cfg, strings.NewReader("@tick\n\n"+tc.badLine+"\n"), &out, nil)
			if err == nil || !strings.Contains(err.Error(), "line 3") || out.Len() != 0 {
				t.Fatalf("error = %v, output = %q", err, out.String())
			}
		})
	}
}

func TestReportNoSocketOrIgnoredIOErrors(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"json", "plain", "check", "preview"} {
		t.Run(mode, func(t *testing.T) {
			cfg := config.Config{Output: mode, SocketPath: "/nonexistent/test.sock"}
			err := Report(cfg, nil, io.Discard, nil)
			if err == nil || !strings.Contains(err.Error(), "socket") {
				t.Fatalf("socket error = %v", err)
			}
			cfg.SocketPath = ""
			readErr := errors.New("failed input")
			if err := Report(cfg, iotest.ErrReader(readErr), io.Discard, nil); !errors.Is(err, readErr) {
				t.Fatalf("reader failure = %v", err)
			}
			if mode != "check" {
				r, w := io.Pipe()
				_ = r.Close()
				defer func() { _ = w.Close() }()
				if err := Report(cfg, nil, w, nil); !errors.Is(err, io.ErrClosedPipe) {
					t.Fatalf("writer failure = %v", err)
				}
			}
		})
	}
}
