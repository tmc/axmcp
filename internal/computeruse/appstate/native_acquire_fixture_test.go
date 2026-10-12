package appstate

import (
	"github.com/ebitengine/purego"
	"testing"
)

// acquireTestRetains uses a checked fixture binding independent of hierarchy tests.
func acquireTestRetains(t *testing.T, value uintptr) int {
	t.Helper()
	loader := contextTitleLoader{purego.Dlopen, purego.Dlsym, purego.RegisterFunc, purego.Dlclose}
	handle, err := loader.open("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := loader.close(handle); err != nil {
			t.Error(err)
		}
	}()
	var count func(uintptr) int
	if err := bindContextTitleFunction(loader, handle, "CFGetRetainCount", &count); err != nil {
		t.Fatal(err)
	}
	return count(value)
}
