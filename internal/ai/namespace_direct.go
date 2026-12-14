//go:build !macappstore && !aitest

/*
Purpose: Isolate direct Keychain records.
Used by: The native AI configuration service.
Responsibilities: Choose the service at compile time.
Important: Distribution channels never share this namespace.
*/
package ai

const namespace = "io.github.sandjaie.KubeSift.ai.direct"
