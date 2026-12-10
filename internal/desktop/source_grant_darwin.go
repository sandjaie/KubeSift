//go:build macappstore

/*
Purpose: Retain user-selected read access across Mac App Store launches.
Used by: Kubeconfig source registration and restoration.
Responsibilities: Pass only native source identifiers and paths to Foundation.
Important: The renderer never receives bookmark data.
*/
package desktop

/*
#cgo LDFLAGS: -framework Foundation
#include <stdlib.h>
int ksSourceGrant(const char *id, const char *path, int save);
void ksForgetSourceGrant(const char *id);
*/
import "C"
import "unsafe"

func sourceGrant(id, path string, save C.int) bool {
	key, file := C.CString(id), C.CString(path)
	defer C.free(unsafe.Pointer(key))
	defer C.free(unsafe.Pointer(file))
	return C.ksSourceGrant(key, file, save) != 0
}

func rememberSourceFile(id, path string) bool { return sourceGrant(id, path, 1) }
func restoreSourceFile(id, path string) bool  { return sourceGrant(id, path, 0) }
func forgetSourceFile(id string) {
	key := C.CString(id)
	defer C.free(unsafe.Pointer(key))
	C.ksForgetSourceGrant(key)
}
