package replify

import (
	"strings"
	"sync"
	"testing"
)

func TestDefaultSensitiveKeysIsOptIn(t *testing.T) {
	// Nothing is scrubbed unless the keys are passed on.
	plain := NewScrubberConfig().MustBuild()
	if plain.sensitiveKey("password") {
		t.Error("the preset must not be applied by default")
	}
	withPreset := NewScrubberConfig().RedactKeys(DefaultSensitiveKeys()...).MustBuild()
	for _, k := range []string{"password", "Authorization", "set-cookie", "x-api-key", "client_secret"} {
		if !withPreset.sensitiveKey(k) {
			t.Errorf("preset must redact %q", k)
		}
	}
	a := DefaultSensitiveKeys()
	a[0] = "mutated"
	if DefaultSensitiveKeys()[0] == "mutated" {
		t.Error("DefaultSensitiveKeys must return a fresh slice")
	}
}

// useDefaultScrubber installs s as the process-wide scrubber for one test and restores the
// previous one afterwards, so tests stay isolated.
func useDefaultScrubber(t *testing.T, s *Scrubber) {
	t.Helper()
	prev := DefaultScrubber()
	SetDefaultScrubber(s)
	t.Cleanup(func() { SetDefaultScrubber(prev) })
}

func TestDefaultScrubberAppliesToNewAndAcquire(t *testing.T) {
	useDefaultScrubber(t, testScrubber())
	for name, w := range map[string]*wrapper{"New": New(), "Acquire": Acquire()} {
		out := w.OK().WithDebuggingKV("password", "hunter2").WithDebuggingKV("e", "a@b.io").JSON()
		if strings.Contains(out, "hunter2") || strings.Contains(out, "a@b.io") {
			t.Errorf("%s: the default scrubber was not applied: %s", name, out)
		}
		if w.pool != nil {
			w.Release()
		}
	}
}

func TestDefaultScrubberOwnScrubberWins(t *testing.T) {
	useDefaultScrubber(t, NewScrubberConfig().RedactKeys("password").MustBuild())
	own := NewScrubberConfig().RedactKeys("note").WithRedactPlaceholder("<own>").MustBuild()
	out := New().OK().WithScrubber(own).WithDebuggingKV("password", "p").WithDebuggingKV("note", "n").JSON()
	dbg := decodeEnvelope(t, out)["debug"].(map[string]any)
	if dbg["password"] != "p" || dbg["note"] != "<own>" {
		t.Errorf("the wrapper's own scrubber must replace the default, not add to it: %v", dbg)
	}
}

func TestDefaultScrubberOptOut(t *testing.T) {
	useDefaultScrubber(t, testScrubber())
	for name, w := range map[string]*wrapper{
		"WithoutScrubbing":  New().WithoutScrubbing(),
		"WithScrubber(nil)": New().WithScrubber(nil),
	} {
		if out := w.OK().WithDebuggingKV("password", "hunter2").JSON(); !strings.Contains(out, "hunter2") {
			t.Errorf("%s must opt out of the default scrubber: %s", name, out)
		}
	}
	// Attaching a scrubber after opting out turns scrubbing back on.
	w := New().OK().WithoutScrubbing().WithScrubber(testScrubber()).WithDebuggingKV("password", "hunter2")
	if strings.Contains(w.JSON(), "hunter2") {
		t.Error("WithScrubber after WithoutScrubbing must scrub again")
	}
}

func TestDefaultScrubberChangesInvalidateTheCache(t *testing.T) {
	w := New().OK().WithDebuggingKV("password", "hunter2")
	if !strings.Contains(w.JSON(), "hunter2") {
		t.Fatal("setup: nothing is scrubbed without a default scrubber")
	}
	useDefaultScrubber(t, testScrubber())
	if strings.Contains(w.JSON(), "hunter2") {
		t.Error("a response cached before SetDefaultScrubber was served afterwards")
	}
	SetDefaultScrubber(nil)
	if !strings.Contains(w.JSON(), "hunter2") {
		t.Error("SetDefaultScrubber(nil) must remove the default")
	}
	if DefaultScrubber() != nil {
		t.Error("DefaultScrubber must be nil after SetDefaultScrubber(nil)")
	}
}

func TestDefaultScrubberClearedOnRelease(t *testing.T) {
	w := Acquire().WithoutScrubbing()
	w.Release()
	if w.noScrub || w.scrubber != nil {
		t.Error("Release must clear the scrubber and the opt-out")
	}
}

func TestDefaultScrubberConcurrentSetAndUse(t *testing.T) {
	useDefaultScrubber(t, nil)
	a, b := testScrubber(), NewScrubberConfig().RedactKeys("password").MustBuild()
	var wg sync.WaitGroup
	stop := make(chan struct{})
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			default:
				if i%2 == 0 {
					SetDefaultScrubber(a)
				} else {
					SetDefaultScrubber(b)
				}
			}
		}
	}()
	var users sync.WaitGroup
	for g := 0; g < 8; g++ {
		users.Add(1)
		go func() {
			defer users.Done()
			for i := 0; i < 100; i++ {
				w := Acquire().OK().WithDebuggingKV("password", "hunter2")
				_ = w.JSON() // must be race free; the output depends on which scrubber is installed
				w.Release()
			}
		}()
	}
	users.Wait()
	close(stop)
	wg.Wait()
}
