//go:build !darwin || !cgo

/*
Purpose: Fail closed without macOS Keychain.
Used by: The native AI configuration service.
Responsibilities: Report unavailable credentials.
Important: No plaintext fallback.
*/
package ai

type unavailable struct{}

func NewVault() Vault                              { return unavailable{} }
func (unavailable) Put(string, Credential) error   { return vaultError }
func (unavailable) Get(string) (Credential, error) { return Credential{}, vaultError }
func (unavailable) Delete(string) error            { return vaultError }
