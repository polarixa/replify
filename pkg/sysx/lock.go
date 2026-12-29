package sysx

import "errors"

// ErrLocked reports that a file lock is held by someone else.
var ErrLocked = errors.New("sysx: file is locked")
