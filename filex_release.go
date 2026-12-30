package replify

import "github.com/polarixa/replify/pkg/sysx"

// SwapSymlink points the symbolic link at link to newTarget, as
// sysx.SwapSymlink does. It is atomic on Unix and NOT atomic on Windows.
// newTarget may not exist. A link path that holds something other than a
// symbolic link is left untouched and fails with 409.
func (FileSystem) SwapSymlink(link, newTarget string) (bool, *wrapper) {
	return fsAckb("SwapSymlink", sysx.SwapSymlink(link, newTarget))
}

// WithStaging runs fn with a new staging directory inside parent and removes it
// afterwards, also on a panic, as sysx.WithStaging does. An error of fn is kept
// as the cause of the response and sets its status like other errors.
func (FileSystem) WithStaging(parent string, fn func(staging string) error) (bool, *wrapper) {
	return fsAckb("WithStaging", sysx.WithStaging(parent, fn))
}
