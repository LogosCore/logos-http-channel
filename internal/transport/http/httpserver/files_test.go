package httpserver

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"testing/iotest"
	"time"

	"github.com/logoscore/logos-golang-channel-core/v3/pkg/distribution"
	protocol "github.com/logoscore/logos-golang-protocol/protocol"
)

const (
	stratA = "3b241101-e2bb-4255-8caf-4136c566a962"
	stratB = "7c9e6679-7425-40de-944b-e07fc1f90ae7"
	stratC = "f47ac10b-58cc-4372-a567-0e02b2c3d479"
)

// fakeFiles is core's side of distribution for the handler: Ask answers from
// grants (a refusal for an id it has none for, or err), and Open is
// channel-core's own, against a server that serves the files' links.
type fakeFiles struct {
	*distribution.Distributor

	mu     sync.Mutex
	grants map[string]protocol.DistributionFetchReply
	err    error
	asked  []string
	// to is who each ask was for, in order.
	to []protocol.DistributionRecipient
	// content is what the link serves for each file name; corrupt flips a
	// byte of it.
	content map[string][]byte
	corrupt bool
	links   *httptest.Server
}

func newFakeFiles(t *testing.T) *fakeFiles {
	t.Helper()
	f := &fakeFiles{grants: map[string]protocol.DistributionFetchReply{}, content: map[string][]byte{}}
	f.links = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		body, ok := f.content[r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]]
		corrupt := f.corrupt
		f.mu.Unlock()
		if !ok || !strings.HasPrefix(r.URL.Path, "/api/channel/distribution/") {
			http.NotFound(w, r)
			return
		}
		if corrupt {
			body = bytes.Clone(body)
			body[len(body)-1] ^= 0xff
		}
		_, _ = w.Write(body)
	}))
	t.Cleanup(f.links.Close)
	d, err := distribution.New(protocol.DistributionSchema{}, distribution.Options{CoreURL: f.links.URL, HTTPClient: f.links.Client()})
	if err != nil {
		t.Fatal(err)
	}
	f.Distributor = d
	return f
}

// grant makes strategy id's fetch granted with a file of content.
func (f *fakeFiles) grant(id, name string, content []byte) {
	sum := sha256.Sum256(content)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.content[name] = content
	f.grants[id] = protocol.DistributionFetchReply{
		File:      protocol.DistributedFile{Name: name, Size: int64(len(content)), SHA256: hex.EncodeToString(sum[:]), ContentType: "application/x-test"},
		URL:       "/api/channel/distribution/" + id + "/" + name + "?sig=x",
		ExpiresAt: time.Now().Add(10 * time.Minute),
	}
}

func (f *fakeFiles) Ask(_ context.Context, id string, to protocol.DistributionRecipient) (protocol.DistributionFetchReply, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked = append(f.asked, id)
	f.to = append(f.to, to)
	if f.err != nil {
		return protocol.DistributionFetchReply{}, f.err
	}
	g, ok := f.grants[id]
	if !ok {
		return protocol.DistributionFetchReply{}, &distribution.Refusal{Code: protocol.CodeNotFound, Message: "no active strategy " + id}
	}
	return g, nil
}

func (f *fakeFiles) askedFor() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.asked...)
}

func strategy(id, path string) protocol.DistributionStrategy {
	return protocol.DistributionStrategy{StrategyID: id, Params: map[string]any{"path": path}}
}

// saveAs is strategy s with a save_as, as a strategy kept from before the
// channel took it back has.
func saveAs(s protocol.DistributionStrategy, name string) protocol.DistributionStrategy {
	s.Params["save_as"] = name
	return s
}

// withHeaders is strategy s with headers h.
func withHeaders(s protocol.DistributionStrategy, h map[string]any) protocol.DistributionStrategy {
	s.Params["headers"] = h
	return s
}

// typed is strategy s with content_type ct.
func typed(s protocol.DistributionStrategy, ct string) protocol.DistributionStrategy {
	s.Params["content_type"] = ct
	return s
}

// filesRig is a handler that distributes through files, with core's sync
// endpoint for the requests that are minion messages.
func filesRig(t *testing.T) (*Handler, *fakeFiles, *httptest.Server, *testLogosCore) {
	t.Helper()
	core := newTestLogosCore(t)
	t.Cleanup(core.Close)
	files := newFakeFiles(t)
	h := NewHandler("http-test", CoreConfig{BaseURL: core.URL(), SyncTimeout: 5 * time.Second},
		RuntimeConfig{MaxBodyBytes: testMaxBody}, WithFiles(files))
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return h, files, srv, core
}

func get(t *testing.T, url string) *http.Response {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func TestFileServed(t *testing.T) {
	logs := captureLogs(t)
	h, files, srv, _ := filesRig(t)
	// Several of the copy's chunks, no two alike.
	content := pattern(160_000)
	files.grant(stratA, "setup.exe", content)
	files.grant(stratB, "agent.zip", []byte("zip"))
	h.SetStrategies([]protocol.DistributionStrategy{
		strategy(stratA, "/updates/setup.exe"),
		withHeaders(saveAs(typed(strategy(stratB, "/tools/agent"), "Application/ZIP"), "Agent.zip"), map[string]any{
			"access-control-allow-origin": "*",
			"X-Build":                     "7",
			// The channel's own, and what is no header: left out.
			"Content-Type":      "text/html",
			"cache-control":     "max-age=3600",
			"Content-Length":    "1",
			"Transfer-Encoding": "chunked",
			"Content-Encoding":  "gzip",
			"Bad Name":          "x",
			"X-Evil":            "1\r\nSet-Cookie: a=b",
		}),
	})

	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/updates/setup.exe?v=2", nil)
	req.Header.Set("User-Agent", "agent/1.0")
	req.Header.Add("Accept-Language", "en")
	req.Header.Add("Accept-Language", "uk")
	req.Header.Set("X-Forwarded-For", "203.0.113.7, 10.0.0.1")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil || resp.StatusCode != http.StatusOK || !bytes.Equal(body, content) {
		t.Fatalf("status %d, %d bytes, err %v", resp.StatusCode, len(body), err)
	}
	for k, want := range map[string]string{
		// None named: application/octet-stream, whatever core says the file is.
		"Content-Type":   "application/octet-stream",
		"Content-Length": "160000",
		"Cache-Control":  "no-store",
		// No name: a client names the download after the path.
		"Content-Disposition": "",
	} {
		if got := resp.Header.Get(k); got != want {
			t.Errorf("%s: %q, want %q", k, got, want)
		}
	}

	// content_type types it, as mime writes it; a save_as core still sends
	// (a strategy kept from before) names nothing.
	resp = get(t, srv.URL+"/tools/agent")
	body, _ = io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if string(body) != "zip" || resp.Header.Get("Content-Disposition") != "" {
		t.Fatalf("body %q, disposition %q", body, resp.Header.Get("Content-Disposition"))
	}
	if ct := resp.Header.Get("Content-Type"); ct != "application/zip" {
		t.Fatalf("content type %q", ct)
	}
	// Its headers, the channel's own kept.
	for k, want := range map[string]string{
		"Access-Control-Allow-Origin": "*",
		"X-Build":                     "7",
		"Cache-Control":               "no-store",
		"Content-Length":              "3",
		"Content-Encoding":            "",
		"Transfer-Encoding":           "",
		"X-Evil":                      "",
		"Set-Cookie":                  "",
	} {
		if got := resp.Header.Get(k); got != want {
			t.Errorf("%s: %q, want %q", k, got, want)
		}
	}
	if resp.TransferEncoding != nil {
		t.Errorf("transfer encoding %v", resp.TransferEncoding)
	}

	if got := files.askedFor(); len(got) != 2 || got[0] != stratA || got[1] != stratB {
		t.Fatalf("asked for %v", got)
	}
	// Who it was for: the client's address, and the fields of the request's
	// log line, the headers nested.
	to := files.to[0]
	d := to.Details
	headers, _ := d["headers"].(map[string]any)
	if to.Address != "203.0.113.7" || d["method"] != "GET" || d["path"] != "/updates/setup.exe" || d["query"] != "v=2" || d["proto"] != "HTTP/1.1" ||
		d["host"] != strings.TrimPrefix(srv.URL, "http://") || !strings.HasPrefix(d["remote_addr"].(string), "127.0.0.1:") ||
		d["client_ip"] != "203.0.113.7" || headers["user-agent"] != "agent/1.0" || headers["accept-language"] != "en, uk" ||
		headers["x-forwarded-for"] != "203.0.113.7, 10.0.0.1" {
		t.Fatalf("recipient: %+v", to)
	}
	if err := to.Validate(); err != nil {
		t.Fatalf("a recipient the protocol refuses: %v", err)
	}
	st, fst := h.Stats(), h.FilesStats()
	if st.RequestsTotal != 2 || st.SucceededTotal != 2 || fst.Downloads != 2 || fst.Failed != 0 || fst.Strategies != 2 {
		t.Fatalf("stats %+v, files %+v", st, fst)
	}
	var line map[string]any
	for _, rec := range logs() {
		if rec["msg"] == "file served" && rec["strategy_id"] == stratA {
			line = rec
		}
	}
	if line == nil || line["file"] != "setup.exe" || line["outcome"] != "ok" || line["core_ms"] == nil || line["core_status"] != nil {
		t.Fatalf("log line %v", line)
	}
}

// Only a GET with no body to a strategy's path is a file's: every other
// request there is a minion's message, as anywhere else.
func TestFileOnlyForBodylessGET(t *testing.T) {
	h, files, srv, core := filesRig(t)
	files.grant(stratA, "setup.exe", []byte("file"))
	h.SetStrategies([]protocol.DistributionStrategy{strategy(stratA, "/updates/setup.exe")})
	msg := buildPayload(3, []byte("hello-encrypted"), testUUID)

	for _, method := range []string{http.MethodGet, http.MethodPost} {
		req, _ := http.NewRequest(method, srv.URL+"/updates/setup.exe", bytes.NewReader(msg))
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if _, data, err := unpack(body); resp.StatusCode != http.StatusOK || err != nil || string(data) != "resp:hello-encrypted" {
			t.Fatalf("%s with a message: status %d, body %q", method, resp.StatusCode, body)
		}
		if string(core.LastInbound().Data) != "hello-encrypted" {
			t.Fatalf("%s: core got %q", method, core.LastInbound().Data)
		}
	}
	// Another method, or another path (a trailing slash, another case): no
	// file, and no message either.
	for _, c := range []struct{ method, path string }{
		{http.MethodHead, "/updates/setup.exe"},
		{http.MethodDelete, "/updates/setup.exe"},
		{http.MethodGet, "/updates/setup.exe/"},
		{http.MethodGet, "/Updates/setup.exe"},
		{http.MethodGet, "/"},
	} {
		req, _ := http.NewRequest(c.method, srv.URL+c.path, nil)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		if c.method == http.MethodHead {
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusNotFound {
				t.Fatalf("HEAD: status %d", resp.StatusCode)
			}
			continue
		}
		assertPlain404(t, resp, c.method+" "+c.path)
	}
	if got := files.askedFor(); len(got) != 0 {
		t.Fatalf("asked core for %v", got)
	}
	if fst := h.FilesStats(); fst.Downloads != 0 || fst.Failed != 0 {
		t.Fatalf("files %+v", fst)
	}
}

func TestFileRefused(t *testing.T) {
	logs := captureLogs(t)
	h, files, srv, _ := filesRig(t)
	files.grant(stratC, "c.bin", []byte("c"))
	h.SetStrategies([]protocol.DistributionStrategy{
		strategy(stratA, "/one"),
		// Two at one path: asked for by id, the next when core says one no
		// longer serves.
		typed(strategy(stratC, "/two"), "text/plain; charset=utf-8"),
		typed(strategy(stratB, "/two"), "application/pdf"),
	})

	assertPlain404(t, get(t, srv.URL+"/one"), "refused")
	resp := get(t, srv.URL+"/two")
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if string(body) != "c" {
		t.Fatalf("/two: %d %q", resp.StatusCode, body)
	}
	// The type of the strategy core granted, not the one it refused.
	if ct := resp.Header.Get("Content-Type"); ct != "text/plain; charset=utf-8" {
		t.Fatalf("/two: type %q", ct)
	}
	if got := files.askedFor(); strings.Join(got, ",") != stratA+","+stratB+","+stratC {
		t.Fatalf("asked for %v", got)
	}
	st, fst := h.Stats(), h.FilesStats()
	if st.FailedTotal != 1 || fst.Failed != 1 || fst.Downloads != 1 || st.CoreErrorsTotal != 0 {
		t.Fatalf("stats %+v, files %+v", st, fst)
	}
	var refused map[string]any
	for _, rec := range logs() {
		if rec["outcome"] == "not_served" {
			refused = rec
		}
	}
	if refused == nil || refused["level"] != "INFO" || refused["strategy_id"] != stratA || refused["stage"] != "core fetch" {
		t.Fatalf("refusal logged as %v", refused)
	}
}

func TestFileCoreTrouble(t *testing.T) {
	h, files, srv, _ := filesRig(t)
	h.SetStrategies([]protocol.DistributionStrategy{strategy(stratA, "/x")})

	// Core does not answer the fetch.
	files.mu.Lock()
	files.err = errors.New("rpc timed out")
	files.mu.Unlock()
	assertPlain404(t, get(t, srv.URL+"/x"), "core down")
	if st := h.Stats(); st.CoreErrorsTotal != 1 || !strings.Contains(st.LastCoreError, "rpc timed out") {
		t.Fatalf("stats %+v", st)
	}

	// Granted, but the link does not serve the file.
	files.mu.Lock()
	files.err = nil
	files.mu.Unlock()
	files.grant(stratA, "gone.bin", []byte("x"))
	files.mu.Lock()
	delete(files.content, "gone.bin")
	files.mu.Unlock()
	assertPlain404(t, get(t, srv.URL+"/x"), "link 404")
	if fst := h.FilesStats(); fst.Failed != 2 || fst.Downloads != 0 {
		t.Fatalf("files %+v", fst)
	}
}

// What core sends is not the file: the client gets less than the
// Content-Length said, never all of it.
func TestFileNotTheFile(t *testing.T) {
	h, files, srv, _ := filesRig(t)
	for _, size := range []int{1, 1000, 100_000} {
		content := bytes.Repeat([]byte{'a'}, size)
		files.grant(stratA, "f.bin", content)
		files.mu.Lock()
		files.corrupt = true
		files.mu.Unlock()
		h.SetStrategies([]protocol.DistributionStrategy{strategy(stratA, "/f")})

		resp := get(t, srv.URL+"/f")
		body, err := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK || err == nil || len(body) >= size {
			t.Fatalf("size %d: status %d, got %d bytes, err %v", size, resp.StatusCode, len(body), err)
		}
	}
	if fst := h.FilesStats(); fst.Failed != 3 || fst.Downloads != 0 {
		t.Fatalf("files %+v", fst)
	}
}

func TestFileDraining(t *testing.T) {
	h, files, srv, _ := filesRig(t)
	files.grant(stratA, "a", []byte("a"))
	h.SetStrategies([]protocol.DistributionStrategy{strategy(stratA, "/a")})
	h.SetDraining(true)
	assertPlain404(t, get(t, srv.URL+"/a"), "draining")
	if got := files.askedFor(); len(got) != 0 {
		t.Fatalf("asked core for %v while draining", got)
	}
	h.SetDraining(false)
	resp := get(t, srv.URL+"/a")
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("resumed: status %d", resp.StatusCode)
	}
}

// Each SetStrategies replaces the set; a strategy with no usable path is
// held but not served.
func TestSetStrategies(t *testing.T) {
	logs := captureLogs(t)
	h, files, srv, _ := filesRig(t)
	files.grant(stratA, "a", []byte("a"))
	files.grant(stratB, "b", []byte("b"))
	h.SetStrategies([]protocol.DistributionStrategy{
		strategy(stratA, "/a"),
		{StrategyID: stratB, Params: map[string]any{"path": 7}},
		{StrategyID: stratC, Params: map[string]any{"path": "relative"}},
	})
	if fst := h.FilesStats(); fst.Strategies != 3 {
		t.Fatalf("files %+v", fst)
	}
	resp := get(t, srv.URL+"/a")
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("/a: %d", resp.StatusCode)
	}
	warned := 0
	for _, rec := range logs() {
		if rec["msg"] == "distribution: a strategy with no path is not served" {
			warned++
		}
	}
	if warned != 2 {
		t.Fatalf("%d strategies warned of", warned)
	}

	// /a stops; /b serves.
	h.SetStrategies([]protocol.DistributionStrategy{strategy(stratB, "/b")})
	assertPlain404(t, get(t, srv.URL+"/a"), "/a after it stopped")
	resp = get(t, srv.URL+"/b")
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("/b: %d", resp.StatusCode)
	}
	if got := files.askedFor(); strings.Join(got, ",") != stratA+","+stratB {
		t.Fatalf("asked for %v", got)
	}
	h.SetStrategies(nil)
	if fst := h.FilesStats(); fst.Strategies != 0 {
		t.Fatalf("files %+v", fst)
	}
}

// A strategy's content_type, as mime writes it; application/octet-stream
// when it names none, or one that is not a media type (logged).
func TestContentType(t *testing.T) {
	logs := captureLogs(t)
	for v, want := range map[any]string{
		nil:                             "application/octet-stream",
		"":                              "application/octet-stream",
		7:                               "application/octet-stream",
		"application/pdf":               "application/pdf",
		"Image/SVG+xml":                 "image/svg+xml",
		"text/plain;charset=utf-8":      "text/plain; charset=utf-8",
		"pdf":                           "application/octet-stream",
		"a/b/c":                         "application/octet-stream",
		"text/plain\r\nSet-Cookie: x=1": "application/octet-stream",
		"text/plain; charset":           "application/octet-stream",
	} {
		s := strategy(stratA, "/x")
		if v != nil {
			s.Params["content_type"] = v
		}
		if got := contentType(s); got != want {
			t.Errorf("%#v: %q, want %q", v, got, want)
		}
	}
	warned := 0
	for _, rec := range logs() {
		if rec["level"] == "WARN" && rec["strategy_id"] == stratA {
			warned++
		}
	}
	if warned != 4 {
		t.Fatalf("%d warned of, want 4", warned)
	}
}

// A handler built without WithFiles serves no file, whatever it is given.
func TestNoFilesWithoutOption(t *testing.T) {
	core := newTestLogosCore(t)
	defer core.Close()
	h := NewHandler("http-test", CoreConfig{BaseURL: core.URL()}, RuntimeConfig{MaxBodyBytes: testMaxBody})
	h.SetStrategies([]protocol.DistributionStrategy{strategy(stratA, "/a")})
	srv := httptest.NewServer(h)
	defer srv.Close()
	assertPlain404(t, get(t, srv.URL+"/a"), "no files")
	if fst := h.FilesStats(); fst.Downloads != 0 || fst.Failed != 0 {
		t.Fatalf("files %+v", fst)
	}
}

// failingAtEnd reads r, then fails instead of saying EOF.
type failingAtEnd struct{ r io.Reader }

func (f failingAtEnd) Read(p []byte) (int, error) {
	n, err := f.r.Read(p)
	if errors.Is(err, io.EOF) {
		return n, errors.New("not the file")
	}
	return n, err
}

// pattern is n bytes in which no chunk of the copy repeats another.
func pattern(n int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(i % 251)
	}
	return b
}

func TestCopyHeld(t *testing.T) {
	content := pattern(100_000)
	for name, src := range map[string]io.Reader{
		"whole":      bytes.NewReader(content),
		"one byte":   iotest.OneByteReader(bytes.NewReader(content[:300])),
		"data + EOF": iotest.DataErrReader(bytes.NewReader(content)),
	} {
		var out bytes.Buffer
		n, err := copyHeld(&out, src)
		want := len(content)
		if name == "one byte" {
			want = 300
		}
		if err != nil || int(n) != want || !bytes.Equal(out.Bytes(), content[:want]) {
			t.Fatalf("%s: wrote %d (%d), err %v", name, n, out.Len(), err)
		}
	}
	// A failure at the end, with the last data or after it: what came with
	// it, or the chunk before it, is never written.
	for name, src := range map[string]io.Reader{
		"after":     failingAtEnd{bytes.NewReader(content)},
		"with":      failingAtEnd{iotest.DataErrReader(bytes.NewReader(content))},
		"one chunk": failingAtEnd{bytes.NewReader(content[:10])},
	} {
		var out bytes.Buffer
		n, err := copyHeld(&out, src)
		if err == nil || int(n) >= len(content) && name != "one chunk" || name == "one chunk" && n != 0 {
			t.Fatalf("%s: wrote %d, err %v", name, n, err)
		}
	}
	// The client's side failing is a writeError.
	_, err := copyHeld(failingWriter{}, bytes.NewReader(content))
	var werr *writeError
	if !errors.As(err, &werr) {
		t.Fatalf("write failure: %v", err)
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("broken pipe") }

// A request with more headers than a recipient holds: the request's own
// fields all kept, the headers that sort first after them.
func TestRecipientKeepsTheRequestsFields(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/x", nil)
	for i := range protocol.MaxLogAttrs + 10 {
		r.Header.Set(fmt.Sprintf("X-H%03d", i), "v")
	}
	to := recipient(r)
	if err := to.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, a := range clientAttrs(r) {
		if _, ok := to.Details[a.Key]; !ok {
			t.Errorf("%s dropped", a.Key)
		}
	}
	headers := to.Details["headers"].(map[string]any)
	if len(headers) != protocol.MaxLogAttrs-len(clientAttrs(r)) || headers["x-h000"] != "v" {
		t.Fatalf("%d headers kept", len(headers))
	}
}

// A strategy's headers as served: by canonical name, the channel's own and
// what is no header left out.
func TestResponseHeaders(t *testing.T) {
	got := responseHeaders(withHeaders(strategy(stratA, "/x"), map[string]any{
		"x-build":        "7",
		"ETag":           `"v1"`,
		"Content-Type":   "text/html",
		"Bad Name":       "x",
		"X-Bad:":         "x",
		"X-Evil":         "1\nb",
		"X-Not-A-String": 3,
	}))
	want := http.Header{"X-Build": {"7"}, "Etag": {`"v1"`}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("headers %v, want %v", got, want)
	}
	if got := responseHeaders(strategy(stratA, "/x")); got != nil {
		t.Fatalf("none: %v", got)
	}
}
