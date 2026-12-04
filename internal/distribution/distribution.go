// Package distribution declares the params of the channel's file
// distribution strategies (docs: contracts/file-distribution): what an
// operator gives a strategy that names an HTTP channel instance. The channel
// serves the strategy's file at its path: a GET there with no body gets it,
// one download each (httpserver's files.go).
//
// Every instance declares the same params, so nothing here may depend on
// one instance's settings.
package distribution

import (
	protocol "github.com/logoscore/logos-golang-protocol/protocol"
)

// The params' keys.
const (
	ParamPath        = "path"
	ParamContentType = "content_type"
	ParamHeaders     = "headers"
)

// MaxHeaders is the most response headers a strategy sets.
const MaxHeaders = 32

// HeaderNamePattern is a header's name: an HTTP token (RFC 9110, 5.1).
const HeaderNamePattern = "^[!#$%&'*+.^_`|~0-9A-Za-z-]+$"

// HeaderValuePattern is a header's value: no control character but tab, so
// no CR or LF (a value never ends its header to start another).
const HeaderValuePattern = `^[^\x00-\x08\x0a-\x1f\x7f]*$`

// DefaultContentType is the Content-Type a download goes with unless its
// strategy names another: any file, saved rather than shown.
const DefaultContentType = "application/octet-stream"

// contentTypePattern is a media type as a Content-Type header says it, with
// parameters: application/pdf, text/plain; charset=utf-8.
const contentTypePattern = `^[\w.+-]+/[\w.+-]+( *; *[\w.+-]+=[\w.+-]+)*$`

// pathPattern is a URL path: from "/", no query, fragment or whitespace (the
// channel matches the request's path alone).
const pathPattern = `^/[^?#\s]*$`

// Schema returns the distribution declaration. Every field has a number, as
// every field a channel declares has: a number stays its field's, a new
// field takes the next one and a removed field's is never given again
// (TestFieldNumbers pins them; 2 was save_as, the download's name: a
// download goes with none, and a client names it after the path).
func Schema() protocol.DistributionSchema {
	return protocol.DistributionSchema{
		Fields: []protocol.FieldSpec{
			{
				Key: ParamPath, Num: 1, Type: protocol.FieldString, Label: "Path", Order: 1,
				Format:   protocol.FormatPath,
				Required: true, Pattern: pathPattern, MaxLength: 1024,
				Placeholder: "/updates/setup.exe",
				Description: "Where the file is served: a GET with no body to exactly this path (case and trailing slash count, the query does not) gets it, one download each; other requests to it still carry minion messages. A client names the download after the path's last part, so end it with the file's name (setup.exe).",
			},
			{
				Key: ParamContentType, Num: 3, Type: protocol.FieldString, Label: "Content type", Order: 2,
				Format:  protocol.FormatMediaType,
				Default: DefaultContentType, Pattern: contentTypePattern, MaxLength: 255,
				Description: "The download's Content-Type. application/octet-stream (the default) has a browser save the file; a type it can show (application/pdf, image/png, text/plain) opens in it.",
			},
			{
				Key: ParamHeaders, Num: 4, Type: protocol.FieldStringMap, Label: "Response headers", Order: 3,
				KeyPattern: HeaderNamePattern, Pattern: HeaderValuePattern, MaxLength: 1024, MaxItems: MaxHeaders,
				Description: "Headers the download goes with, by name, one value each (several, comma-separated). The channel's own stay as they are: Content-Type (set above), Content-Length, Content-Encoding, Cache-Control and the hop-by-hop ones (Connection, Transfer-Encoding and the like) are not taken.",
			},
		},
		Summary: []string{ParamPath},
	}
}
