//go:build darwin && cgo

/*
Purpose: Adapt Security framework generic passwords.
Used by: The native AI configuration service.
Responsibilities: Serialize bound credentials inside Keychain only.
Important: Query one installation-specific account at a time.
*/
package ai

/*
#cgo LDFLAGS: -framework Foundation -framework Security
#include <stdlib.h>
int aiItem(int action,const char *service,const char *account,void *bytes,int size,void **out,int *length);
*/
import "C"
import (
	"encoding/json"
	"unsafe"
)

type keychain struct{ service string }

func NewVault() Vault { return keychain{namespace} }
func (k keychain) call(action int, ref string, data []byte) ([]byte, error) {
	if !opaque.MatchString(ref) {
		return nil, vaultError
	}
	s := C.CString(k.service)
	a := C.CString(ref)
	defer C.free(unsafe.Pointer(s))
	defer C.free(unsafe.Pointer(a))
	var buf, out unsafe.Pointer
	var size C.int
	if len(data) > 0 {
		buf = C.CBytes(data)
		defer C.free(buf)
	}
	code := C.aiItem(C.int(action), s, a, buf, C.int(len(data)), &out, &size)
	switch code {
	case 2:
		return nil, noDefaultKeychain
	case 3:
		return nil, lockedKeychain
	case 4:
		return nil, cancelledSave
	case 1:
		return nil, missing
	}
	if code != 0 {
		return nil, vaultError
	}
	if out == nil {
		return nil, nil
	}
	defer C.free(out)
	return C.GoBytes(out, size), nil
}
func (k keychain) Put(ref string, item Credential) error {
	data, e := json.Marshal(item)
	if e != nil {
		return vaultError
	}
	_, e = k.call(1, ref, data)
	return e
}
func (k keychain) Get(ref string) (Credential, error) {
	b, e := k.call(0, ref, nil)
	if e != nil {
		return Credential{}, e
	}
	var item Credential
	if json.Unmarshal(b, &item) != nil {
		return Credential{}, vaultError
	}
	return item, nil
}
func (k keychain) Delete(ref string) error { _, e := k.call(2, ref, nil); return e }
