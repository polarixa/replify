// Package exutil holds the small helpers shared by the SSE examples: a development logger and a
// minimal Server-Sent Events client parser. It is not part of the replify API.
package exutil

import (
	"bufio"
	"io"
	"os"
	"strings"

	"github.com/polarixa/replify/pkg/slogger"
)

// SetupLogger installs the development logger: text formatter on stdout. Use
// slogger.NewJSONFormatter() in production.
func SetupLogger() {
	slogger.SetGlobalLogger(slogger.New(
		slogger.WithOutput(os.Stdout),
		slogger.WithLevel(slogger.DebugLevel),
	))
}

// Event is one message read from an SSE stream.
type Event struct {
	ID      string
	Name    string // the "event" field; empty means the default "message"
	Data    string // "data" lines joined with \n
	Comment string // set for comment-only messages such as keep-alives
}

// ReadEvents parses an SSE stream and calls fn for every complete message. It stops when the
// stream ends, a read fails, or fn returns false.
func ReadEvents(r io.Reader, fn func(Event) bool) error {
	var ev Event
	var data []string
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		if line == "" { // a blank line ends the message
			ev.Data = strings.Join(data, "\n")
			if ev != (Event{}) && !fn(ev) {
				return nil
			}
			ev, data = Event{}, nil
			continue
		}
		name, value, _ := strings.Cut(line, ":")
		value = strings.TrimPrefix(value, " ")
		switch name {
		case "": // a line that starts with ":" is a comment
			ev.Comment = value
		case "id":
			ev.ID = value
		case "event":
			ev.Name = value
		case "data":
			data = append(data, value)
		}
	}
	return sc.Err()
}
