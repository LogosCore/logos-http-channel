package distribution

import (
	"testing"

	protocol "github.com/logoscore/logos-golang-protocol/protocol"
)

func TestSchemaIsValid(t *testing.T) {
	s := Schema()
	if err := protocol.ValidateDistributionSchema(s); err != nil {
		t.Fatal(err)
	}
	if len(s.Summary) != 1 || s.Summary[0] != ParamPath {
		t.Errorf("summary %v", s.Summary)
	}
}

// A number stays its field's.
func TestFieldNumbers(t *testing.T) {
	want := map[string]int{ParamPath: 1, ParamSaveAs: 2, ParamContentType: 3}
	got := map[string]int{}
	for _, f := range Schema().Fields {
		got[f.Key] = f.Num
	}
	if len(got) != len(want) {
		t.Fatalf("fields %v, want %v", got, want)
	}
	for k, n := range want {
		if got[k] != n {
			t.Errorf("%s: num %d, want %d", k, got[k], n)
		}
	}
}

// The default is a valid content type, so a strategy that names none has one.
func TestContentTypeDefault(t *testing.T) {
	for _, f := range Schema().Fields {
		if f.Key == ParamContentType && f.Default != DefaultContentType {
			t.Errorf("default %v", f.Default)
		}
	}
	if p := protocol.ValidateDistributionParams(Schema(), map[string]any{ParamPath: "/x", ParamContentType: DefaultContentType}); p != nil {
		t.Error(p)
	}
}

func TestParams(t *testing.T) {
	s := Schema()
	for _, good := range []map[string]any{
		{ParamPath: "/updates/setup.exe"},
		{ParamPath: "/"},
		{ParamPath: "/tools/../c%20d", ParamSaveAs: ""},
		{ParamPath: "/x", ParamSaveAs: "Setup (1).exe"},
		{ParamPath: "/x", ParamContentType: "application/pdf"},
		{ParamPath: "/x", ParamContentType: "application/vnd.microsoft.portable-executable"},
		{ParamPath: "/x", ParamContentType: "image/svg+xml"},
		{ParamPath: "/x", ParamContentType: "text/plain; charset=utf-8"},
		{ParamPath: "/x", ParamContentType: "text/plain;charset=UTF-8;format=flowed"},
	} {
		if p := protocol.ValidateDistributionParams(s, good); p != nil {
			t.Errorf("%v refused: %v", good, p)
		}
	}
	for key, v := range map[string]any{
		ParamPath:   "updates/setup.exe",
		ParamSaveAs: "../setup.exe",
	} {
		params := map[string]any{ParamPath: "/x", key: v}
		if p := protocol.ValidateDistributionParams(s, params); p[key] == "" {
			t.Errorf("%s = %q accepted", key, v)
		}
	}
	for _, bad := range []string{"/x?y=1", "/x#y", "/a b", "/x\n"} {
		if p := protocol.ValidateDistributionParams(s, map[string]any{ParamPath: bad}); p[ParamPath] == "" {
			t.Errorf("path %q accepted", bad)
		}
	}
	for _, bad := range []string{`a\b`, "a\r\nb"} {
		if p := protocol.ValidateDistributionParams(s, map[string]any{ParamPath: "/x", ParamSaveAs: bad}); p[ParamSaveAs] == "" {
			t.Errorf("save_as %q accepted", bad)
		}
	}
	for _, bad := range []string{"pdf", "application/", "/pdf", "text/plain; charset", "text/plain\r\nX-Evil: 1", "text /plain", "a/b/c"} {
		if p := protocol.ValidateDistributionParams(s, map[string]any{ParamPath: "/x", ParamContentType: bad}); p[ParamContentType] == "" {
			t.Errorf("content_type %q accepted", bad)
		}
	}
	if p := protocol.ValidateDistributionParams(s, map[string]any{}); p[ParamPath] == "" {
		t.Error("no path accepted")
	}
}
