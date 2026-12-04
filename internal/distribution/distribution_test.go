package distribution

import (
	"fmt"
	"strings"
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

// A number stays its field's, and a retired one is given to none.
func TestFieldNumbers(t *testing.T) {
	// 2 was save_as.
	retired := map[int]bool{2: true}
	for _, f := range Schema().Fields {
		if retired[f.Num] {
			t.Errorf("%s: num %d is retired", f.Key, f.Num)
		}
	}
	want := map[string]int{ParamPath: 1, ParamContentType: 3, ParamHeaders: 4}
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
		{ParamPath: "/tools/../c%20d"},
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
	if p := protocol.ValidateDistributionParams(s, map[string]any{ParamPath: "/x", "save_as": "a.exe"}); p["save_as"] == "" {
		t.Error("save_as, no longer a param, accepted")
	}
	for _, bad := range []string{"updates/setup.exe", "/x?y=1", "/x#y", "/a b", "/x\n"} {
		if p := protocol.ValidateDistributionParams(s, map[string]any{ParamPath: bad}); p[ParamPath] == "" {
			t.Errorf("path %q accepted", bad)
		}
	}
	for _, bad := range []string{"pdf", "application/", "/pdf", "text/plain; charset", "text/plain\r\nX-Evil: 1", "text /plain", "a/b/c"} {
		if p := protocol.ValidateDistributionParams(s, map[string]any{ParamPath: "/x", ParamContentType: bad}); p[ParamContentType] == "" {
			t.Errorf("content_type %q accepted", bad)
		}
	}
	headers := func(h map[string]any) map[string]string {
		return protocol.ValidateDistributionParams(s, map[string]any{ParamPath: "/x", ParamHeaders: h})
	}
	if p := headers(map[string]any{"Access-Control-Allow-Origin": "*", "x-tag": "a, b", "ETag": `"v1"`, "X-Tab": "a\tb", "X-Empty": ""}); p != nil {
		t.Errorf("headers refused: %v", p)
	}
	for name, h := range map[string]map[string]any{
		"a name with a space": {"X Bad": "1"},
		"a name with a colon": {"X-Bad:": "1"},
		"a value with CR LF":  {"X-Evil": "1\r\nSet-Cookie: a=b"},
		"a value with LF":     {"X-Evil": "1\nb"},
		"a value with NUL":    {"X-Evil": "1\x00"},
		"a value too long":    {"X-Long": strings.Repeat("a", 1025)},
		"a value no string":   {"X-Num": 1},
	} {
		if p := headers(h); p[ParamHeaders] == "" {
			t.Errorf("%s accepted", name)
		}
	}
	many := map[string]any{}
	for i := range MaxHeaders + 1 {
		many[fmt.Sprintf("X-H%d", i)] = "1"
	}
	if p := headers(many); p[ParamHeaders] == "" {
		t.Errorf("%d headers accepted", len(many))
	}
	if p := protocol.ValidateDistributionParams(s, map[string]any{}); p[ParamPath] == "" {
		t.Error("no path accepted")
	}
}
