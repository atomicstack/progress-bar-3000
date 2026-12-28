package input

import (
	"testing"

	"progress-bar-3000/internal/config"
)

func TestLiveFormatParsing(t *testing.T) {
	for _, line := range []string{
		"@format %p %{percent:2:7}", "@bar a @detail-format %{phase} | %{label}",
		"@bar-index 0 @reset-format", "@detail-format", "@reset-format",
		`{"type":"format","template":"%{bar} %p"}`,
		`{"type":"detail_format","bar":"job","template":""}`,
		`{"type":"detail_format","bar_index":1,"templates":["a","b"]}`,
		`{"type":"detail_format","templates":[]}`, `{"type":"reset_format"}`,
	} {
		if _, err := ParseLine(config.InputModeAuto, line); err != nil {
			t.Errorf("%s: %v", line, err)
		}
	}
}

func TestLiveFormatInvalid(t *testing.T) {
	for _, line := range []string{
		"@format", "@format %", "@bar a @detail-format %{rate:99}", "@reset-format oops",
		`{"type":"format"}`, `{"type":"format","template":"   "}`,
		`{"type":"format","template":"foo\nbar"}`, `{"type":"format","template":"a","bar":"a","bar_index":0}`,
		`{"type":"detail_format"}`, `{"type":"format","templates":["x"]}`,
		`{"type":"detail_format","template":"x","templates":[]}`,
		`{"type":"detail_format","templates":["x","%"]}`,
		`{"type":"detail_format","templates":["x","a\rb"]}`,
		`{"type":"reset_format","template":"x"}`, `{"type":"tick","templates":[]}`,
		`{"type":"format","template":"x","index":1}`,
	} {
		if _, err := ParseLine(config.InputModeAuto, line); err == nil {
			t.Errorf("accepted %q", line)
		}
	}
}
