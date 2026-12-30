//go:build server || (!windows && (!darwin || !cgo || !macauth))

package deviceauth

func available() bool           { return false }
func quickAvailable() bool      { return false }
func verify(string) bool        { return false }
func store([]byte, string) bool { return false }
func load([]byte, string) bool  { return false }
func remove() bool              { return false }
