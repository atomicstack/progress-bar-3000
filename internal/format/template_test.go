package format

import "testing"

type recordingResolver struct {
	widths map[string]int
	values map[string]string
}

func (r *recordingResolver) Resolve(name string, width, precision int) string {
	if r.widths != nil {
		r.widths[name] = width
	}
	if r.values != nil {
		if value, ok := r.values[name]; ok {
			return value
		}
	}
	return ""
}

func TestTemplateRenderResolvesWidthAwareTokens(t *testing.T) {
	tmpl, err := Parse("%8{bar-only} %{phase} %%")
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}

	resolver := &recordingResolver{
		widths: map[string]int{},
		values: map[string]string{
			"bar-only": "########",
			"phase":    "done",
		},
	}

	got := tmpl.Render(resolver)
	want := "######## done %"
	if got != want {
		t.Fatalf("Render() = %q, want %q", got, want)
	}

	if gotWidth := resolver.widths["bar-only"]; gotWidth != 8 {
		t.Fatalf("width for bar-only = %d, want 8", gotWidth)
	}
	if gotWidth := resolver.widths["phase"]; gotWidth != 0 {
		t.Fatalf("width for phase = %d, want 0", gotWidth)
	}
}

func TestTemplateRenderSupportsMetaKeys(t *testing.T) {
	tmpl, err := Parse("%{meta:branch}")
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}

	resolver := &recordingResolver{
		widths: map[string]int{},
		values: map[string]string{
			"meta:branch": "main",
		},
	}

	got := tmpl.Render(resolver)
	want := "main"
	if got != want {
		t.Fatalf("Render() = %q, want %q", got, want)
	}
}

func TestTemplateParseRejectsMalformedTemplates(t *testing.T) {
	tests := []struct {
		name string
		in   string
	}{
		{name: "bare percent", in: "%"},
		{name: "open brace", in: "%{"},
		{name: "invalid alias", in: "%8x"},
		{name: "empty braced token", in: "%{}"},
		{name: "missing precision", in: "%{percent:}"},
		{name: "negative precision", in: "%{percent:-1}"},
		{name: "excessive precision", in: "%{value:16}"},
		{name: "non-numeric precision", in: "%{percent:2f}"},
		{name: "missing minimum width", in: "%{percent:2:}"},
		{name: "negative minimum width", in: "%{value:2:-1}"},
		{name: "excessive minimum width", in: "%{rate:0:1025}"},
		{name: "too many options", in: "%{percent:2:3:4}"},
		{name: "invalid rate precision", in: "%{rate:x}"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := Parse(tt.in); err == nil {
				t.Fatalf("Parse(%q) error = nil, want non-nil", tt.in)
			}
		})
	}
}

func TestTemplateParseResolvesAliasTokens(t *testing.T) {
	tests := []struct {
		name  string
		in    string
		token string
	}{
		{name: "progress", in: "%p", token: "progress"},
		{name: "timer", in: "%t", token: "timer"},
		{name: "eta", in: "%e", token: "eta"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tmpl, err := Parse(tt.in)
			if err != nil {
				t.Fatalf("Parse(%q) error = %v", tt.in, err)
			}

			resolver := &recordingResolver{
				values: map[string]string{
					tt.token: "value",
				},
			}

			if got := tmpl.Render(resolver); got != "value" {
				t.Fatalf("Render() = %q, want %q", got, "value")
			}
		})
	}
}

func TestTemplateTokenWidth(t *testing.T) {
	tests := []struct {
		name      string
		in        string
		token     string
		wantWidth int
		wantOK    bool
	}{
		{name: "absent", in: "%{percent} done", token: "phases", wantWidth: 0, wantOK: false},
		{name: "present without width", in: "%{bar-only} %{phases}", token: "phases", wantWidth: 0, wantOK: true},
		{name: "present with width", in: "%30{phases}", token: "phases", wantWidth: 30, wantOK: true},
		{name: "first occurrence wins", in: "%12{phases} %40{phases}", token: "phases", wantWidth: 12, wantOK: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tmpl, err := Parse(tt.in)
			if err != nil {
				t.Fatalf("Parse(%q) error = %v", tt.in, err)
			}
			width, ok := tmpl.TokenWidth(tt.token)
			if width != tt.wantWidth || ok != tt.wantOK {
				t.Fatalf("TokenWidth(%q) = (%d, %v), want (%d, %v)", tt.token, width, ok, tt.wantWidth, tt.wantOK)
			}
		})
	}
}

func TestTemplateLinesPreserveTokensAndBlankLines(t *testing.T) {
	tmpl, err := Parse("\n%7{progress} %%\n\n%{label}\n")
	if err != nil {
		t.Fatal(err)
	}
	lines := tmpl.Lines()
	if len(lines) != 5 {
		t.Fatalf("line count = %d, want 5", len(lines))
	}
	resolver := &recordingResolver{values: map[string]string{"progress": "bar", "label": "one\ntwo"}}
	for i, want := range []string{"", "bar %", "", "one\ntwo", ""} {
		if got := lines[i].Render(resolver); got != want {
			t.Errorf("line %d = %q, want %q", i, got, want)
		}
	}
	if width, ok := lines[1].TokenWidth("progress"); !ok || width != 7 {
		t.Errorf("token width = %d, %v; want 7, true", width, ok)
	}
	if got := tmpl.Render(resolver); got != "\nbar %\n\none\ntwo\n" {
		t.Errorf("original template changed: %q", got)
	}
	if lines := (Template{}).Lines(); len(lines) != 1 {
		t.Errorf("empty template lines = %d, want 1", len(lines))
	}
}

func TestTextFieldsFitTerminalColumns(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, template, want string
	}{
		{"wide ellipsis", "%5{label}", "界面…"},
		{"broken wide glyph", "%4{label}", "界… "},
		{"one column", "%1{label}", "…"},
		{"right align", "%7{bar:right}", "   api1"},
		{"center align", "%6{phase:center}", "  é   "},
		{"left align", "%5{subphase:left}", "test "},
		{"status", "%8{status}", "running "},
		{"meta", "%3{meta:host}", "ab…"},
		{"plain", "%{label}", "界面文字"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tpl, err := Parse(tc.template)
			if err != nil {
				t.Fatal(err)
			}
			got := tpl.Render(&recordingResolver{values: map[string]string{
				"label": "界面文字", "bar": "api1", "phase": "é", "subphase": "test",
				"status": "running", "meta:host": "abcd",
			}})
			if got != tc.want {
				t.Errorf("render = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestNewTemplateFields(t *testing.T) {
	t.Parallel()
	in := "%{remaining:2:7} %{rate:bytes} %{rate:items} %{bar:run:value} %{count:failed} %{sum:total} %{idle:short}"
	tpl, err := Parse(in)
	if err != nil {
		t.Fatal(err)
	}
	got := tpl.Render(&recordingResolver{values: map[string]string{
		"remaining": "1.00", "rate:bytes": "1.0 KiB/s", "rate:items": "2 items/s",
		"bar:run:value": "1", "count:failed": "2", "sum:total": "12", "idle:short": "2s",
	}})
	if got != "   1.00 1.0 KiB/s 2 items/s 1 2 12 2s" {
		t.Errorf("render = %q", got)
	}
}

func TestTemplateStringPreservesOriginal(t *testing.T) {
	t.Parallel()
	in := "%p %% %8{label:right}\n%{value:01:07} %t\n"
	tpl, err := Parse(in)
	if err != nil {
		t.Fatal(err)
	}
	if got := tpl.String(); got != in {
		t.Errorf("source = %q, want %q", got, in)
	}
	for i, want := range []string{"%p %% %8{label:right}", "%{value:01:07} %t", ""} {
		if got := tpl.Lines()[i].String(); got != want {
			t.Errorf("line %d = %q, want %q", i, got, want)
		}
	}
}

func TestValidateStrict(t *testing.T) {
	t.Parallel()
	const valid = "%p %t %e %% %82{phases} %8{label:right} %{meta:host} %{remaining} %{status} %{unit} %{idle:clock} %{timer:short} %{eta:short} %{bar:run:total} %{sum:value} %{count:cancelled} %{rate:bytes}"
	if err := ValidateStrict(valid); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"%{missing}", "%{meta:}", "%{bar::value}", "%{bar:run:bar}", "%{count:no}", "%{sum:percent}", "%{timer:weeks}", "%{eta:bad}", "%{label:bad}", "%{label:right}", "%99999999{label}", "%{percent:-1}", "%"} {
		t.Run(name, func(t *testing.T) {
			if err := ValidateStrict(name); err == nil {
				t.Errorf("accepted %q", name)
			}
		})
	}
	if _, err := Parse("%{missing}"); err != nil {
		t.Errorf("legacy templates should accept unknown fields: %v", err)
	}
}

func TestValidateStrictBarReferences(t *testing.T) {
	t.Parallel()
	if err := ValidateStrict("%{bar:build:linux:value}"); err != nil {
		t.Errorf("colon in valid worker name: %v", err)
	}
	for _, field := range []string{"%{bar:worker a:value}", "%{bar:job=1:total}", "%{bar:job,run:total}"} {
		t.Run(field, func(t *testing.T) {
			if err := ValidateStrict(field); err == nil {
				t.Errorf("accepted invalid worker reference %q", field)
			}
		})
	}
}
