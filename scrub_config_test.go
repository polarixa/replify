package replify

import (
	"strings"
	"sync"
	"testing"
)

func TestScrubberBuildDefaults(t *testing.T) {
	s, err := NewScrubberConfig().Build()
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if s.placeholder != DefaultScrubPlaceholder || DefaultScrubPlaceholder != "[REDACTED]" {
		t.Errorf("placeholder = %q", s.placeholder)
	}
	if s.scope != ScrubDebug|ScrubIssue {
		t.Errorf("default scope = %v, want debug and issue only (never the body)", s.scope)
	}
	if s.maxDepth != 32 || s.maxNodes != 10_000 || s.maxString != 64<<10 {
		t.Errorf("limits = %d %d %d", s.maxDepth, s.maxNodes, s.maxString)
	}
	if s.id == 0 {
		t.Error("a built scrubber must have a non-zero id")
	}
	s2 := NewScrubberConfig().MustBuild()
	if s2.id == s.id {
		t.Error("two built scrubbers must have different ids")
	}
}

func TestScrubberBuildInvalidPattern(t *testing.T) {
	s, err := NewScrubberConfig().RedactRegex(`ok`, `(unclosed`, `[bad`).Build()
	if err == nil || s != nil {
		t.Fatalf("Build = %v, %v; want an error and no scrubber", s, err)
	}
	for _, want := range []string{"#1", "#2"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q must name pattern %s", err, want)
		}
	}
	if _, err := (*ScrubberConfig)(nil).Build(); err == nil {
		t.Error("Build on a nil config must return an error")
	}
}

func TestScrubberMustBuildPanicsOnInvalid(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("MustBuild must panic on an invalid pattern")
		}
	}()
	NewScrubberConfig().RedactRegex(`(`).MustBuild()
}

func TestScrubberNilBuilderMethods(t *testing.T) {
	var c *ScrubberConfig
	if c.RedactKeys("a") != nil || c.RedactKeysContaining("a") != nil || c.RedactRegex("a") != nil ||
		c.WithRedactPlaceholder("x") != nil || c.WithScope(ScrubMeta) != nil || c.WithLimits(1, 1, 1) != nil {
		t.Error("builder methods on a nil config must return nil without panicking")
	}
}

func TestScrubberBuildIsImmutableSnapshot(t *testing.T) {
	cfg := NewScrubberConfig().RedactKeys("password")
	s := cfg.MustBuild()
	cfg.RedactKeys("token").RedactRegex(`x`).WithRedactPlaceholder("###")
	if s.sensitiveKey("token") || len(s.patterns) != 0 || s.placeholder != "[REDACTED]" {
		t.Error("changing the config after Build must not change the built scrubber")
	}
}

func TestNormalizeScrubKey(t *testing.T) {
	for _, k := range []string{"api_key", "api-key", "apiKey", "API_KEY", "Api Key", "APIKEY"} {
		if got := normalizeScrubKey(k); got != "apikey" {
			t.Errorf("normalize(%q) = %q, want apikey", k, got)
		}
	}
	if normalizeScrubKey("X-API-Key") != "xapikey" {
		t.Error("X-API-Key must normalize to xapikey")
	}
	if normalizeScrubKey("___") != "" {
		t.Error("a key of only separators normalizes to empty")
	}
}

func TestSensitiveKey(t *testing.T) {
	s := NewScrubberConfig().RedactKeys("api_key", "Password", "").RedactKeysContaining("token").MustBuild()
	yes := []string{"api_key", "api-key", "apiKey", "API_KEY", "password", "PASSWORD", "access_token", "refreshToken", "Token"}
	no := []string{"user", "keyapi", "pass", "", "message", "x-api-key"}
	for _, k := range yes {
		if !s.sensitiveKey(k) {
			t.Errorf("%q must be sensitive", k)
		}
	}
	for _, k := range no {
		if s.sensitiveKey(k) {
			t.Errorf("%q must not be sensitive", k)
		}
	}
}

func TestScrubStringOrderAndLiteralPlaceholder(t *testing.T) {
	s := NewScrubberConfig().RedactRegex(`secret-\d+`, `\[REDACTED\]x`).WithRedactPlaceholder("$1[REDACTED]").MustBuild()
	// $1 must not be expanded: the placeholder is literal.
	if got := s.scrubString("a secret-42 b"); got != "a $1[REDACTED] b" {
		t.Errorf("got %q", got)
	}
}

func TestScrubStringAboveCapIsReplaced(t *testing.T) {
	s := NewScrubberConfig().RedactRegex(`zzz`).WithLimits(0, 0, 10).MustBuild()
	if got := s.scrubString(strings.Repeat("a", 11)); got != "[REDACTED]" {
		t.Errorf("a string above the cap must be replaced, got %q", got)
	}
	if got := s.scrubString("short"); got != "short" {
		t.Errorf("got %q", got)
	}
}

func TestScrubberSharedAcrossGoroutines(t *testing.T) {
	s := NewScrubberConfig().RedactKeys("password").RedactRegex(`\d{4}`).MustBuild()
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				if !s.sensitiveKey("Password") || s.scrubString("pin 1234") != "pin [REDACTED]" {
					t.Error("shared scrubber returned a wrong result")
					return
				}
			}
		}()
	}
	wg.Wait()
}
