//go:build macappstore && !aitest

/*
Purpose: Isolate store Keychain records.
Used by: The native AI configuration service.
Responsibilities: Choose the service at compile time.
Important: Distribution channels never share this namespace.
*/
package ai

const namespace = "io.github.sandjaie.KubeSift.ai.store"
