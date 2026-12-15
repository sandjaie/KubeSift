//go:build darwin && cgo

/*
Purpose: Verify synthetic Keychain items.
Used by: Phase 2A.1 regression tests.
Responsibilities: Exercise exact add, reopen and cleanup.
Important: Use only synthetic fixtures and isolated storage.
*/
package ai

import (
	"github.com/sandjaie/KubeSift/internal/model"
	"os"
	"testing"
)

func TestKeychainRoundTrip(t *testing.T) {
	if os.Getenv("KUBESIFT_TEST_AI_KEYCHAIN") != "1" {
		t.Skip("opt in")
	}
	service := "io.github.sandjaie.KubeSift.tests." + model.ID()
	v := keychain{service}
	for i := 0; i < 2; i++ {
		ref := model.ID()
		item := Credential{Secret: "synthetic-fixture", Ref: ref, Installation: model.ID(), ProfileID: model.ID(), Endpoint: claude}
		if err := v.Put(ref, item); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { v.Delete(ref) })
		if got, err := (keychain{service}).Get(ref); err != nil || got != item {
			t.Fatal("read")
		}
		if v.Delete(ref) != nil {
			t.Fatal("delete")
		}
		if _, err := v.Get(ref); err != missing {
			t.Fatal("cleanup")
		}
	}
}
