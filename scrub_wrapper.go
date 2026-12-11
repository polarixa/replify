package replify

// WithScrubber attaches a [Scrubber] to the wrapper. Sensitive values in the fields the scrubber
// covers (debug and the issue message by default) are redacted whenever the wrapper is serialized
// or printed: JSON and its variants, Respond, every Write method, String, Error and the Doc and
// Dump methods. The wrapper's stored data is never modified, and the response body is never
// scrubbed.
//
// A scrubber set here wins over the process-wide one from [SetDefaultScrubber]. A nil scrubber
// turns scrubbing off for this wrapper, the default scrubber included.
//
// Scrubbing is best effort and defense in depth. It does not replace "never log secrets"; see
// [Scrubber] for what it cannot catch. The accessors that return the caller's own data
// ([wrapper.Debugging], [wrapper.Cause] and the JSONDebugging family) are not scrubbed.
//
// Example:
//
//	w := replify.New().
//	    WithScrubber(scrubber).
//	    WithDebuggingKV("raw_request", reqHeaders).        // Authorization is redacted
//	    WithDebuggingKV("user_email", "john@example.com"). // the email is redacted
//	    WriteJSON(rw)
//
// Pooling: [wrapper.Release] clears the scrubber reference, so a recycled wrapper never keeps it.
func (w *wrapper) WithScrubber(s *Scrubber) *wrapper {
	if !w.Available() {
		return w
	}
	w.scrubber = s
	w.noScrub = s == nil
	return w
}

// WithoutScrubbing turns scrubbing off for this wrapper, including the scrubber installed by
// [SetDefaultScrubber]. It is the same as WithScrubber(nil).
func (w *wrapper) WithoutScrubbing() *wrapper {
	return w.WithScrubber(nil)
}

// activeScrubber returns the scrubber that applies to w, or nil when there is none: the wrapper's
// own, else the process-wide default unless the wrapper opted out.
func (w *wrapper) activeScrubber() *Scrubber {
	if w.scrubber != nil {
		return w.scrubber
	}
	if w.noScrub {
		return nil
	}
	return defaultScrubber.Load()
}

// scrubberID identifies the active scrubber in the response cache key; 0 means none.
func (w *wrapper) scrubberID() uint64 {
	if s := w.activeScrubber(); s != nil {
		return s.id
	}
	return 0
}

// The helpers below give the output paths that do not go through Respond (String, the Doc methods
// and everything built on them) the same scrubbed view as build. Each returns the stored value
// itself when the scrubber does not cover that field, so a wrapper without a scrubber pays nothing.

// scrubbedDebug returns the debug map as it must be shown: a scrubbed copy, never the stored map
// modified. If scrubbing fails as a whole, the result is a single placeholder entry.
func (w *wrapper) scrubbedDebug() map[string]any {
	sc := w.activeScrubber()
	if !sc.has(ScrubDebug) {
		return w.Debugging()
	}
	if m, ok := sc.scrubValue(w.debug).(map[string]any); ok {
		return m
	}
	return map[string]any{"debug": sc.placeholder}
}

// scrubbedMessage returns the response message as it must be shown.
func (w *wrapper) scrubbedMessage() string {
	msg := w.Message()
	if sc := w.activeScrubber(); sc.has(ScrubMessage) {
		return sc.scrubText(msg)
	}
	return msg
}

// scrubbedIssueString returns the text form of the issue as it must be shown.
func (w *wrapper) scrubbedIssueString() string {
	s := w.issue.String()
	if sc := w.activeScrubber(); sc.has(ScrubIssue) {
		return sc.scrubText(s)
	}
	return s
}

// scrubbedMetaString returns the text form of the meta as it must be shown.
func (w *wrapper) scrubbedMetaString() string {
	sc := w.activeScrubber()
	if !sc.has(ScrubMeta) {
		return w.meta.String()
	}
	return jsonpass(sc.scrubValue(w.meta.Respond()))
}

// scrubbedCustomFields returns the meta custom fields as they must be shown.
func (w *wrapper) scrubbedCustomFields() map[string]any {
	cf := w.Meta().CustomFields()
	if sc := w.activeScrubber(); sc.has(ScrubMeta) {
		if m, ok := sc.scrubValue(cf).(map[string]any); ok {
			return m
		}
		return map[string]any{"custom_fields": sc.placeholder}
	}
	return cf
}
