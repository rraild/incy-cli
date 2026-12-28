//go:build !windows

package cli

// INCY Desktop is Windows-only; on other platforms there is no GUI process to
// guard against while the database is updated.
func guiRunning() bool { return false }
