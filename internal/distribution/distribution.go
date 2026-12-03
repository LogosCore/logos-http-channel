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
	ParamSaveAs      = "save_as"
	ParamContentType = "content_type"
)

// DefaultContentType is the Content-Type a download goes with unless its
// strategy names another: any file, saved rather than shown.
const DefaultContentType = "application/octet-stream"

// contentTypePattern is a media type as a Content-Type header says it, with
// parameters: application/pdf, text/plain; charset=utf-8.
const contentTypePattern = `^[\w.+-]+/[\w.+-]+( *; *[\w.+-]+=[\w.+-]+)*$`

// pathPattern is a URL path: from "/", no query, fragment or whitespace (the
// channel matches the request's path alone).
const pathPattern = `^/[^?#\s]*$`

// saveAsPattern is a file name: no directory, nothing that breaks a header.
const saveAsPattern = `^[^/\\\r\n]*$`

// Schema returns the distribution declaration. Every field has a number, as
// every field a channel declares has: a number stays its field's, a new
// field takes the next one and a removed field's is never given again
// (TestFieldNumbers pins them).
func Schema() protocol.DistributionSchema {
	return protocol.DistributionSchema{
		Fields: []protocol.FieldSpec{
			{
				Key: ParamPath, Num: 1, Type: protocol.FieldString, Label: "Path", Order: 1,
				Format:   protocol.FormatPath,
				Required: true, Pattern: pathPattern, MaxLength: 1024,
				Placeholder: "/updates/setup.exe",
				Description: "Where the channel serves the file, on every address it is reached at: a GET to this path with no body gets the file, one download each, while the strategy is active; anything else gets the 404 any failure gets. Matched exactly, case and trailing slash included, without the query. Other requests to it (a body, another method, a WebSocket) still carry minion messages.",
			},
			{
				Key: ParamSaveAs, Num: 2, Type: protocol.FieldString, Label: "Saved as", Order: 2,
				Pattern: saveAsPattern, MaxLength: 255,
				Placeholder: "setup.exe",
				Description: "The name a browser saves the download under (Content-Disposition). Empty: the file's own name.",
			},
			{
				Key: ParamContentType, Num: 3, Type: protocol.FieldString, Label: "Content type", Order: 3,
				Format:  protocol.FormatMediaType,
				Default: DefaultContentType, Pattern: contentTypePattern, MaxLength: 255,
				Description: "The download's Content-Type: application/octet-stream (the default) has a browser save any file; a type it can show (application/pdf, image/png, text/plain) may be opened in the browser instead.",
			},
		},
		Summary: []string{ParamPath},
	}
}
