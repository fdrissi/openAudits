//go:build race

package packed

// The race detector makes each buffer twice when it grows, which the program itself does not.
func init() { buffers = 2 }
