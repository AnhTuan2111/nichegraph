//go:build windows

package store

// validatePrivateFile does nothing on Windows: Unix permission bits do not apply, and the default path lies under the
// user's own profile (%AppData%), which Windows already keeps from other users.
func validatePrivateFile(string) error {
	return nil
}
