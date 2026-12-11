package replify

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync/atomic"
)

// Scrubbing. A [Scrubber] is a best-effort, defense-in-depth filter that redacts values by key name
// and by regular expression in the response fields a developer may fill with free-form data
// (debug and the issue message by default). It does not replace "never log secrets": it cannot
// catch a secret that is encoded, split across fields, held in an unexported struct field, or that
// matches no configured key or pattern.

// DefaultScrubPlaceholder is the text that replaces a redacted value unless
// [ScrubberConfig.WithRedactPlaceholder] sets another one. It is also what replaces any value the
// scrubber cannot process safely (a cycle, a limit, an unsupported type, a panic).
const DefaultScrubPlaceholder = "[REDACTED]"

// Default limits of a [Scrubber]. They bound the work done per serialization, so a hostile or
// accidental huge value cannot stall a response; a value that reaches a limit is replaced by the
// placeholder (fail closed).
const (
	defaultScrubMaxDepth       = 32
	defaultScrubMaxNodes       = 10_000
	defaultScrubMaxStringBytes = 64 << 10
)

// ScrubField selects a part of the response that a [Scrubber] processes. Combine values with |.
type ScrubField uint8

const (
	// ScrubDebug scrubs the debug map, including the "error_stack_trace" entry.
	ScrubDebug ScrubField = 1 << iota
	// ScrubIssue scrubs the issue message, which is the root-cause error text.
	ScrubIssue
	// ScrubMessage scrubs the top-level response message.
	ScrubMessage
	// ScrubMeta scrubs the meta object, including its custom fields.
	ScrubMeta
)

// defaultScrubScope is what a scrubber processes unless [ScrubberConfig.WithScope] says otherwise.
// The response body is deliberately not scrubbable: a legitimate API response may contain an email
// address, and rewriting it would corrupt the API.
const defaultScrubScope = ScrubDebug | ScrubIssue

// scrubberSeq numbers built scrubbers so that the response cache can tell them apart cheaply.
var scrubberSeq atomic.Uint64

// ScrubberConfig builds a [Scrubber]. It is a plain builder: configure it once, call
// [ScrubberConfig.Build], and share the returned *Scrubber. A ScrubberConfig is not safe for
// concurrent use; a built Scrubber is.
//
// Example:
//
//	scrubber := replify.NewScrubberConfig().
//	    RedactKeys("authorization", "password", "api_key").
//	    RedactRegex(`\b[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}\b`).
//	    WithRedactPlaceholder("[REDACTED]").
//	    MustBuild()
type ScrubberConfig struct {
	keys        []string   // normalized keys, exact match
	contains    []string   // normalized fragments, substring match
	patterns    []string   // compiled once, applied in order
	placeholder string     // what replaces a redacted value or a value that cannot be processed safely
	scope       ScrubField // what parts of the response are scrubbed
	maxDepth    int        // maximum nesting depth of a value, 0 means no limit
	maxNodes    int        // maximum number of nodes visited in a value, 0 means no limit
	maxString   int        // maximum size of a string value in bytes, 0 means no limit
}

// NewScrubberConfig returns an empty configuration: the placeholder is [DefaultScrubPlaceholder],
// the scope is debug and the issue message, and nothing is redacted until keys or patterns are
// added.
func NewScrubberConfig() *ScrubberConfig {
	return &ScrubberConfig{
		placeholder: DefaultScrubPlaceholder,
		scope:       defaultScrubScope,
		maxDepth:    defaultScrubMaxDepth,
		maxNodes:    defaultScrubMaxNodes,
		maxString:   defaultScrubMaxStringBytes,
	}
}

// RedactKeys adds key names whose value is replaced by the placeholder wherever the key appears,
// at any depth of a map or struct (by its JSON name). Matching ignores case and the separators
// "_", "-" and space, so "api_key", "api-key", "apiKey" and "API_KEY" are the same key. "X-API-Key"
// is a different key ("xapikey"): list it as well. When the value is a map or a slice, the whole
// subtree is replaced.
func (c *ScrubberConfig) RedactKeys(keys ...string) *ScrubberConfig {
	if c == nil {
		return c
	}
	c.keys = append(c.keys, keys...)
	return c
}

// RedactKeysContaining adds fragments: a key is redacted when its normalized form contains the
// normalized fragment, so "token" redacts "access_token" and "refreshToken". It matches more than
// [ScrubberConfig.RedactKeys] and can redact keys you did not intend, so use it deliberately.
func (c *ScrubberConfig) RedactKeysContaining(fragments ...string) *ScrubberConfig {
	if c == nil {
		return c
	}
	c.contains = append(c.contains, fragments...)
	return c
}

// RedactRegex adds regular expressions (RE2 syntax) applied to string values; each match, not the
// whole value, is replaced by the placeholder. Patterns run in the order they were added, each on
// the output of the previous one. An invalid pattern is reported by [ScrubberConfig.Build]; it is
// never ignored silently.
func (c *ScrubberConfig) RedactRegex(patterns ...string) *ScrubberConfig {
	if c == nil {
		return c
	}
	c.patterns = append(c.patterns, patterns...)
	return c
}

// WithRedactPlaceholder sets the text that replaces a redacted value. The default is
// [DefaultScrubPlaceholder].
func (c *ScrubberConfig) WithRedactPlaceholder(placeholder string) *ScrubberConfig {
	if c == nil {
		return c
	}
	c.placeholder = placeholder
	return c
}

// WithScope sets the parts of the response that are scrubbed, replacing the default (debug and the
// issue message). Passing no field keeps the current scope.
func (c *ScrubberConfig) WithScope(fields ...ScrubField) *ScrubberConfig {
	if c == nil || len(fields) == 0 {
		return c
	}
	var s ScrubField
	for _, f := range fields {
		s |= f
	}
	c.scope = s
	return c
}

// WithLimits bounds the work done for one value: the nesting depth, the number of nodes visited,
// and the size in bytes of a single string. A value that reaches a limit is replaced by the
// placeholder. A value of zero or less keeps the default (32, 10000 and 64 KiB).
func (c *ScrubberConfig) WithLimits(maxDepth, maxNodes, maxStringBytes int) *ScrubberConfig {
	if c == nil {
		return c
	}
	if maxDepth > 0 {
		c.maxDepth = maxDepth
	}
	if maxNodes > 0 {
		c.maxNodes = maxNodes
	}
	if maxStringBytes > 0 {
		c.maxString = maxStringBytes
	}
	return c
}

// WithMaxDepth sets the maximum nesting depth of a value. A value that reaches the limit is
// replaced by the placeholder. A value of zero or less keeps the default (32).
func (c *ScrubberConfig) WithMaxDepth(maxDepth int) *ScrubberConfig {
	if c == nil || maxDepth <= 0 {
		return c
	}
	c.maxDepth = maxDepth
	return c
}

// WithMaxNodes sets the maximum number of nodes visited in a value.
// A value that reaches the limit is replaced by the placeholder.
// A value of zero or less keeps the default (10000).
func (c *ScrubberConfig) WithMaxNodes(maxNodes int) *ScrubberConfig {
	if c == nil || maxNodes <= 0 {
		return c
	}
	c.maxNodes = maxNodes
	return c
}

// WithMaxStringBytes sets the maximum size of a string value in bytes.
// A value that reaches the limit is replaced by the placeholder.
// A value of zero or less keeps the default (64 KiB).
func (c *ScrubberConfig) WithMaxStringBytes(maxStringBytes int) *ScrubberConfig {
	if c == nil || maxStringBytes <= 0 {
		return c
	}
	c.maxString = maxStringBytes
	return c
}

// Build validates the configuration, compiles the regular expressions once, and returns an
// immutable [Scrubber] that is safe for concurrent use. Later changes to the config do not affect
// it. It returns an error that lists every invalid pattern.
func (c *ScrubberConfig) Build() (*Scrubber, error) {
	if c == nil {
		return nil, errors.New("replify: scrubber config is nil")
	}
	s := &Scrubber{
		placeholder: c.placeholder,
		scope:       c.scope,
		maxDepth:    c.maxDepth,
		maxNodes:    c.maxNodes,
		maxString:   c.maxString,
		id:          scrubberSeq.Add(1),
	}
	if s.scope == 0 {
		s.scope = defaultScrubScope
	}
	if len(c.keys) > 0 {
		s.keys = make(map[string]struct{}, len(c.keys))
		for _, k := range c.keys {
			if n := normalizeScrubKey(k); n != "" {
				s.keys[n] = struct{}{}
			}
		}
	}
	for _, f := range c.contains {
		if n := normalizeScrubKey(f); n != "" {
			s.contains = append(s.contains, n)
		}
	}
	var errs []error
	for i, p := range c.patterns {
		re, err := regexp.Compile(p)
		if err != nil {
			errs = append(errs, fmt.Errorf("replify: scrubber pattern #%d is invalid: %w", i, err))
			continue
		}
		s.patterns = append(s.patterns, re)
	}
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	return s, nil
}

// MustBuild is [ScrubberConfig.Build] that panics on an invalid configuration. Use it for a
// package-level scrubber, so a bad pattern fails at start-up and never at request time.
func (c *ScrubberConfig) MustBuild() *Scrubber {
	s, err := c.Build()
	if err != nil {
		panic(err)
	}
	return s
}

// Scrubber redacts sensitive values in the debug and issue fields of a response, as configured by
// a [ScrubberConfig]. It is immutable once built and safe for concurrent use by many wrappers and
// goroutines. A nil *Scrubber scrubs nothing.
//
// Scrubbing is best effort. It cannot catch a secret that is encoded (for example base64), split
// across several fields, held in an unexported struct field, or that matches no configured key or
// pattern. It does not replace "never log secrets".
type Scrubber struct {
	keys        map[string]struct{} // normalized keys, exact match
	contains    []string            // normalized fragments, substring match
	patterns    []*regexp.Regexp    // compiled once, applied in order
	placeholder string              // what replaces a redacted value or a value that cannot be processed safely
	scope       ScrubField          // what parts of the response are scrubbed
	maxDepth    int                 // maximum nesting depth of a value, 0 means no limit
	maxNodes    int                 // maximum number of nodes visited in a value, 0 means no limit
	maxString   int                 // maximum size of a string value in bytes, 0 means no limit
	id          uint64              // identity for the response cache, never 0
}

// sensitiveKey reports whether key must be redacted.
func (s *Scrubber) sensitiveKey(key string) bool {
	if len(s.keys) == 0 && len(s.contains) == 0 {
		return false
	}
	n := normalizeScrubKey(key)
	if n == "" {
		return false
	}
	if _, ok := s.keys[n]; ok {
		return true
	}
	for _, f := range s.contains {
		if strings.Contains(n, f) {
			return true
		}
	}
	return false
}

// scrubString applies the patterns in order. A string above the size cap is replaced entirely,
// because it cannot be scanned in bounded time.
func (s *Scrubber) scrubString(v string) string {
	if len(s.patterns) == 0 {
		return v
	}
	if len(v) > s.maxString {
		return s.placeholder
	}
	for _, re := range s.patterns {
		if re.FindStringIndex(v) != nil {
			v = re.ReplaceAllLiteralString(v, s.placeholder)
		}
	}
	return v
}

// has reports whether the scrubber processes the given field.
func (s *Scrubber) has(f ScrubField) bool {
	return s != nil && s.scope&f != 0
}
