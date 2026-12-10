// Package wm holds webhooks-mcp's caps, limits and timings: the one place a literal TTL, cap or limit may live.
package wm

import "time"

// The values and names of the legacy constants.py; the kit owns the token, JWKS and MCP connection limits.
const (
	EventTTL                    = 7 * 24 * time.Hour
	MaxBodyBytes                = 262_144
	MaxEventsPerName            = 1000
	InlinePayloadBytes          = 4096
	WaitMaxSeconds              = 25
	SweepIntervalSeconds        = 3600
	WaitResultLimit             = 100
	MaxStoreBytes               = 1_073_741_824
	IngestMaxConcurrentRequests = 32
	KeepAliveSeconds            = 5
	GracefulShutdownSeconds     = 5
	ListNamesLimit              = 500
	ListMaxLimit                = 100
	MaxIdempotencyKeyChars      = 255
	MintedPrefix                = "minted."
	MaxLabelChars               = 32
	RowOverheadBytes            = 1024
	MaxEventNameChars           = 128
	MintedSuffixChars           = 12
)

// list_events' default page size, 20, is the proto's py_default on page_size (webhooks_mcp.proto), the one place the
// compat wire fills it from; TestAbsentPageSizeIs20ExplicitZeroIs1 pins it.

// Measured on the preparatory image (OQ-5): the deepest nesting a body may have, the most digits an integer may have.
const (
	MaxJSONDepth     = 9994
	MaxJSONIntDigits = 4300
)

// IngestReadHeaderSeconds bounds a request's headers on the ingest listener, as the kit bounds its own listeners'.
const IngestReadHeaderSeconds = 10
