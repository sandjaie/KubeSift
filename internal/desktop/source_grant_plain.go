//go:build !macappstore || !darwin

/*
Purpose: Preserve normal filesystem access in direct-download builds.
Used by: The native kubeconfig picker and source lifecycle.
Responsibilities: Keep macOS security-scoped grants specific to Store builds.
Important: Ordinary file permissions continue to apply.
*/
package desktop

func rememberSourceFile(id, path string) bool { return true }
func restoreSourceFile(id, path string) bool  { return false }
func forgetSourceFile(id string)              {}
