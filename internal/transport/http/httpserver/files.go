package httpserver

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"maps"
	"mime"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/logoscore/logos-golang-channel-core/v3/pkg/distribution"
	"github.com/logoscore/logos-golang-module-core/pkg/logging"
	"github.com/logoscore/logos-golang-module-core/pkg/logstream"
	protocol "github.com/logoscore/logos-golang-protocol/protocol"
)

// File distribution (docs: contracts/file-distribution): the channel serves
// each strategy core says it serves at the strategy's path. A GET there with
// no body (and no WebSocket handshake) asks core for the file, which takes a
// download off, and streams it as core sends it. Every other request on that
// path, like every request elsewhere, is a minion's message: a minion's GET
// carries one in its body. Whether a strategy serves (on, its end, its
// downloads) is core's to know: the channel holds those that serve and asks
// for each download; a refusal is the 404 any failure gets.

// The strategies' params the channel reads (internal/distribution declares
// them).
const (
	paramPath        = "path"
	paramSaveAs      = "save_as"
	paramContentType = "content_type"
)

// defaultContentType is a download's Content-Type when its strategy names
// none it can use.
const defaultContentType = "application/octet-stream"

// Files is file distribution as the handler uses it: channel-core's
// distribution.Distributor.
type Files interface {
	// Ask asks core for strategy id's file for to (core records it with the
	// fetch): a grant (one download taken), or a *distribution.Refusal.
	Ask(ctx context.Context, id string, to protocol.DistributionRecipient) (protocol.DistributionFetchReply, error)
	// Open downloads a grant's file; the body fails at its end when what
	// came is not the file.
	Open(ctx context.Context, grant protocol.DistributionFetchReply) (io.ReadCloser, error)
}

// WithFiles makes the handler serve the files of the strategies SetStrategies
// gives it, through f.
func WithFiles(f Files) Option {
	return func(h *Handler) { h.files.src = f }
}

// servedFile is a strategy as the handler serves it.
type servedFile struct {
	id          string
	saveAs      string
	contentType string
}

// filesState is the handler's file distribution: the strategies it serves,
// by path, and its counters.
type filesState struct {
	src Files

	// mu orders SetStrategies calls; requests read byPath alone.
	mu sync.Mutex
	// byPath are the strategies served at each path, by id. nil: none.
	byPath atomic.Pointer[map[string][]servedFile]
	held   atomic.Int64

	downloads, failed atomic.Int64
}

// SetStrategies replaces the strategies the handler serves: those core says
// the instance serves now (distribution.Distributor.Strategies). A strategy
// with no usable path is not served (its params no longer fit what the
// channel declares; core still sends it): it is logged.
func (h *Handler) SetStrategies(strategies []protocol.DistributionStrategy) {
	fs := &h.files
	fs.mu.Lock()
	defer fs.mu.Unlock()
	next := map[string][]servedFile{}
	for _, s := range strategies {
		path, _ := s.Params[paramPath].(string)
		if len(path) == 0 || path[0] != '/' {
			slog.Warn("distribution: a strategy with no path is not served", "strategy_id", s.StrategyID, "path", s.Params[paramPath])
			continue
		}
		saveAs, _ := s.Params[paramSaveAs].(string)
		next[path] = append(next[path], servedFile{id: s.StrategyID, saveAs: saveAs, contentType: contentType(s)})
	}
	for _, list := range next {
		// Asked for in this order when several serve one path.
		slices.SortFunc(list, func(a, b servedFile) int { return strings.Compare(a.id, b.id) })
	}
	var prev map[string][]servedFile
	if p := fs.byPath.Load(); p != nil {
		prev = *p
	}
	fs.held.Store(int64(len(strategies)))
	fs.byPath.Store(&next)
	if !maps.EqualFunc(prev, next, slices.Equal) {
		slog.Info("distribution: serving files", "strategies", len(strategies), "paths", slices.Sorted(maps.Keys(next)))
	}
}

// fileAt is what r asks for when it asks for a file: a GET with no body to a
// path a strategy serves; nil otherwise (a minion's message).
func (h *Handler) fileAt(r *http.Request) []servedFile {
	if h.files.src == nil || r.Method != http.MethodGet || r.ContentLength != 0 || len(r.TransferEncoding) > 0 {
		return nil
	}
	p := h.files.byPath.Load()
	if p == nil {
		return nil
	}
	return (*p)[r.URL.Path]
}

// serveFile asks core for the file of one of the strategies served at r's
// path (in their order, the next when core says one no longer serves) and
// streams it. Before anything is written, a failure is the plain 404; after,
// the client gets less than the Content-Length said.
func (h *Handler) serveFile(rw http.ResponseWriter, r *http.Request, served []servedFile) {
	fs := &h.files
	h.requests.Add(1)
	w := &countingWriter{ResponseWriter: rw}
	rl := &requestLog{id: protocol.NewID(), start: time.Now(), level: slog.LevelDebug, msg: "file served", outcome: outcomeOK}
	defer rl.log(r, w)
	fail := func(level slog.Level, outcome, stage string, err error) {
		h.failed.Add(1)
		fs.failed.Add(1)
		rl.fail(level, outcome, stage, err)
	}

	if h.draining.Load() {
		h.failed.Add(1)
		fs.failed.Add(1)
		rl.msg, rl.outcome = "request refused", outcomeDraining
		http.NotFound(w, r)
		return
	}

	var grant protocol.DistributionFetchReply
	var granted servedFile
	var err error
	to := recipient(r)
	ctx, cancel := context.WithTimeout(r.Context(), h.syncTimeout)
	coreStart := time.Now()
	for _, s := range served {
		rl.strategy, granted = s.id, s
		grant, err = fs.src.Ask(ctx, s.id, to)
		var refusal *distribution.Refusal
		if !errors.As(err, &refusal) || refusal.Code != protocol.CodeNotFound {
			break
		}
	}
	cancel()
	rl.coreTime = max(time.Since(coreStart), time.Microsecond)
	if err != nil {
		var refusal *distribution.Refusal
		switch {
		case errors.As(err, &refusal):
			// Used up, ended, turned off since: core's update follows.
			fail(slog.LevelInfo, outcomeNotServed, "core fetch", err)
		case r.Context().Err() != nil:
			fail(slog.LevelInfo, outcomeClientGone, "core fetch", err)
		default:
			h.recordCoreError("distribution.fetch: " + err.Error())
			fail(slog.LevelWarn, outcomeCoreError, "core fetch", err)
		}
		http.NotFound(w, r)
		return
	}
	rl.file = grant.File.Name

	// The download is taken: from here on, what fails is a download lost.
	body, err := fs.src.Open(r.Context(), grant)
	if err != nil {
		if r.Context().Err() != nil {
			fail(slog.LevelInfo, outcomeClientGone, "download", err)
		} else {
			h.recordCoreError("download: " + err.Error())
			fail(slog.LevelWarn, outcomeCoreError, "download", err)
		}
		http.NotFound(w, r)
		return
	}
	// Read to its end or given up on: closing says nothing more.
	defer func() { _ = body.Close() }()

	hd := w.Header()
	hd.Set("Content-Type", granted.contentType)
	hd.Set("Content-Length", strconv.FormatInt(grant.File.Size, 10))
	hd.Set("Content-Disposition", disposition(granted.saveAs, grant.File.Name))
	// Every GET is a download core counts: no cache may answer one for it.
	hd.Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)

	if _, err := copyHeld(w, body); err != nil {
		var werr *writeError
		switch {
		case errors.As(err, &werr) || r.Context().Err() != nil:
			fail(slog.LevelInfo, outcomeClientGone, "send file", err)
		default:
			// What core sent is not the file (its size, its SHA-256), or the
			// download broke: the client got less than its Content-Length,
			// and net/http closes the connection.
			h.recordCoreError("download: " + err.Error())
			fail(slog.LevelWarn, outcomeCoreError, "download", err)
		}
		return
	}
	h.succeeded.Add(1)
	fs.downloads.Add(1)
}

// recipient is who a file request is for, as core records it with the
// fetch: the client's address (peerAddress, the leftmost X-Forwarded-For
// address first), and as details the fields the request's log line has,
// built as the live log tail builds them (clientAttrs, then the headers
// group last, so many headers cannot push the request's fields out of the
// budget).
func recipient(r *http.Request) protocol.DistributionRecipient {
	return protocol.DistributionRecipient{Address: peerAddress(r),
		Details: logstream.Attrs(append(clientAttrs(r), logging.Headers(r.Header))...)}
}

// contentType is the Content-Type strategy s's downloads go with: its
// content_type, as mime writes it, else application/octet-stream (none, or
// one whose params no longer fit: core still sends it; logged).
func contentType(s protocol.DistributionStrategy) string {
	v, _ := s.Params[paramContentType].(string)
	if v == "" {
		return defaultContentType
	}
	mt, params, err := mime.ParseMediaType(v)
	if err == nil && strings.Count(mt, "/") == 1 {
		if ct := mime.FormatMediaType(mt, params); ct != "" {
			return ct
		}
	}
	slog.Warn("distribution: a strategy's content_type is not a media type; served as "+defaultContentType,
		"strategy_id", s.StrategyID, "content_type", v)
	return defaultContentType
}

// disposition is the Content-Disposition the file goes with: an attachment
// saved as the strategy's save_as, else as the file's name.
func disposition(saveAs, fileName string) string {
	name := fileName
	if saveAs != "" {
		name = saveAs
	}
	// FormatMediaType encodes a name beyond ASCII (RFC 2231), and gives ""
	// for one it cannot.
	if v := mime.FormatMediaType("attachment", map[string]string{"filename": name}); v != "" {
		return v
	}
	return "attachment"
}

// writeError is the client's side of a copy failing.
type writeError struct{ err error }

func (e *writeError) Error() string { return "write to the client: " + e.err.Error() }
func (e *writeError) Unwrap() error { return e.err }

// copyHeld copies src to w, holding each chunk back until the next read has
// come through: src fails at its end when what came is not the file, and
// the chunk that read came with (or the one before it) is then never sent.
// So a client never gets all of a file's Content-Length when it was not the
// file.
func copyHeld(w io.Writer, src io.Reader) (int64, error) {
	a, b := make([]byte, 32<<10), make([]byte, 32<<10)
	var held []byte
	var written int64
	for {
		n, err := src.Read(a)
		if err != nil && !errors.Is(err, io.EOF) {
			return written, err
		}
		if len(held) > 0 {
			m, werr := w.Write(held)
			written += int64(m)
			if werr != nil {
				return written, &writeError{werr}
			}
		}
		held = a[:n]
		// The next read goes to the other buffer: held stays as it is.
		a, b = b, a
		if errors.Is(err, io.EOF) {
			if len(held) > 0 {
				m, werr := w.Write(held)
				written += int64(m)
				if werr != nil {
					return written, &writeError{werr}
				}
			}
			return written, nil
		}
	}
}

// FilesStats is a snapshot of the file distribution's counters.
type FilesStats struct {
	// Strategies are those core says the instance serves now.
	Strategies int64
	// Downloads were sent whole; Failed got a 404 or broke off.
	Downloads, Failed int64
}

// FilesStats returns the file distribution's counters.
func (h *Handler) FilesStats() FilesStats {
	return FilesStats{Strategies: h.files.held.Load(), Downloads: h.files.downloads.Load(), Failed: h.files.failed.Load()}
}
