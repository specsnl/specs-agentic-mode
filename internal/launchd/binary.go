package launchd

import "os"

// Binary is the program the agent runs, for telling when an upgrade or a new
// build replaced it.
type Binary struct {
	path string

	// running is the file at the start; nil when it couldn't be read.
	running os.FileInfo

	// seen is the other file the last Replaced found; nil without one.
	seen os.FileInfo
}

// RunningBinary is the binary at path, which this process was started from.
func RunningBinary(path string) *Binary {
	return &Binary{path: path, running: stat(path)}
}

// Replaced reports whether another program is ready at the path: found
// unchanged by two calls in a row, so a build still being written doesn't
// count. In the middle of a Homebrew upgrade the link is missing, and launchd
// would find nothing to start; that doesn't count either.
func (b *Binary) Replaced() bool {
	now := stat(b.path)
	if now == nil || b.running == nil || same(b.running, now) {
		b.seen = nil

		return false
	}

	before := b.seen
	b.seen = now

	return before != nil && same(before, now) && now.Mode().IsRegular() && now.Mode()&0o111 != 0
}

// stat follows links; nil when there is no file.
func stat(path string) os.FileInfo {
	info, err := os.Stat(path)
	if err != nil {
		return nil
	}

	return info
}

func same(a, b os.FileInfo) bool {
	return os.SameFile(a, b) && a.Size() == b.Size() && a.ModTime().Equal(b.ModTime())
}
