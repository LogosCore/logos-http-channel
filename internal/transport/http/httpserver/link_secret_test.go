package httpserver

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/logoscore/logos-golang-module-core/pkg/lifecycle"
	protocol "github.com/logoscore/logos-golang-protocol/protocol"
)

// A minion's message reaches core with the link secret of the instance's
// latest registration: core refuses every sync without it, and the HTTP
// channel builds its own sync request, so channel-core's client setting it
// does not help here (v3.18.0 and v3.18.1 sent none).
func TestSyncCarriesTheLatestLinkSecret(t *testing.T) {
	const instance = "http-secret"
	var got string
	core := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Get(protocol.HeaderLinkSecret)
		in, err := readSync(r)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		writeSync(w, in, nil)
	}))
	defer core.Close()
	in := protocol.InboundMinionMessage{
		MessageID: protocol.NewID(), BuildID: protocol.NewID(), ChannelInstance: instance, Data: []byte("x"),
	}

	for _, secret := range []string{"first-registration", "registered-again"} {
		lifecycle.SetLinkSecret(instance, secret)
		if _, status, err := syncWithCore(t.Context(), core.Client(), core.URL, in); err != nil || status != http.StatusNoContent {
			t.Fatalf("sync = %d, %v", status, err)
		}
		if got != secret {
			t.Fatalf("link secret sent = %q, want %q", got, secret)
		}
	}
}
