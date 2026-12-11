package replify

import "sync/atomic"

// defaultScrubber is the process-wide scrubber, see [SetDefaultScrubber].
var defaultScrubber atomic.Pointer[Scrubber]

// SetDefaultScrubber installs a process-wide scrubber that every wrapper without its own scrubber
// uses at serialization time, as a safety net for a [wrapper.WithScrubber] someone forgot. Pass nil
// to remove it. A wrapper opts out with WithScrubber(nil) or WithoutScrubbing.
//
// It is global state: call it once at start-up. Tests that call it should restore the previous
// value (see [DefaultScrubber]) with t.Cleanup.
func SetDefaultScrubber(s *Scrubber) {
	defaultScrubber.Store(s)
}

// DefaultScrubber returns the scrubber installed by [SetDefaultScrubber], or nil.
func DefaultScrubber() *Scrubber {
	return defaultScrubber.Load()
}

// DefaultSensitiveKeys returns a conservative list of key names that commonly hold credentials. It
// is not used unless you pass it on: nothing is scrubbed by default.
//
//	replify.NewScrubberConfig().RedactKeys(replify.DefaultSensitiveKeys()...)
//
// The slice is a fresh copy on every call.
func DefaultSensitiveKeys() []string {
	return []string{
		"password", "passwd", "secret", "client_secret", "token", "access_token", "refresh_token",
		"id_token", "authorization", "proxy-authorization", "cookie", "set-cookie", "api_key",
		"x-api-key", "private_key",
	}
}
