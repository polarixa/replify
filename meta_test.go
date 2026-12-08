package replify

import "testing"

// TestMeta_Equal_NilReceiver is a regression test ensuring Equal on a nil
// receiver returns false instead of panicking.
func TestMeta_Equal_NilReceiver(t *testing.T) {
	t.Parallel()

	var m *meta
	if m.Equal(Meta().WithLocale("en_US")) {
		t.Fatal("nil.Equal(non-nil) = true, want false")
	}
	if !m.Equal(nil) {
		t.Fatal("nil.Equal(nil) = false, want true")
	}
}
