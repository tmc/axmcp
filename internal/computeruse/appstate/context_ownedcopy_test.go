package appstate

import (
	"context"
	"errors"
	"testing"

	"github.com/tmc/apple/x/axuiautomation"
	"github.com/tmc/axmcp/internal/purego/cfhandle"
)

func TestContextBorrowedStringDecode(t *testing.T) {
	value := optionalStringValue(t, "prefix\x00tail")
	lib, e := cfhandle.Open()
	if e != nil {
		t.Fatal(e)
	}
	lib.Retain(value)
	t.Cleanup(func() { lib.Release(value) })
	baseline := acquireTestRetains(t, value)
	original := contextStringCopy
	t.Cleanup(func() { contextStringCopy = original })
	contextStringCopy = func(uintptr, uintptr, *uintptr) axuiautomation.AXError { t.Fatal("decoder copied attribute"); return 0 }
	got, err := decodeContextOptionalString(t.Context(), value, 0)
	if err != nil || got.text != "prefix" || got.observation.text != "prefix\x00tail" || !got.observation.present || borrowedRetainCount(t, lib, value, baseline) != baseline {
		t.Fatal("borrowed string mutated ownership/projection", got, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got, err := decodeContextOptionalString(ctx, value, 0); !errors.Is(err, context.Canceled) || got != (contextStringRead{}) || borrowedRetainCount(t, lib, value, baseline) != baseline {
		t.Fatal("cancel borrowed decode", got, err)
	}
}
func TestContextBorrowedValueDecode(t *testing.T) {
	lib, err := cfhandle.Open()
	if err != nil {
		t.Fatal(err)
	}
	value := optionalStringValue(t, "value")
	lib.Retain(value)
	t.Cleanup(func() { lib.Release(value) })
	baseline := acquireTestRetains(t, value)
	original := contextValueCopy
	t.Cleanup(func() { contextValueCopy = original })
	contextValueCopy = func(uintptr, uintptr, *uintptr) axuiautomation.AXError { t.Fatal("decoder copied AXValue"); return 0 }
	got, err := decodeContextValue(t.Context(), 321, value, 0, "AXStaticText", "", lib)
	if err != nil || got.text != "value" || got.observation.payload.text != "value" || !got.observation.payload.present || borrowedRetainCount(t, lib, value, baseline) != baseline {
		t.Fatal("borrowed scalar mutated ownership", got, err)
	}
	got, err = decodeContextValue(t.Context(), 321, value, int32(contextAXNoValue), "AXStaticText", "", lib)
	if err != nil || got.observation.payload.present || got.observation.payload.status != scalarObserved || borrowedRetainCount(t, lib, value, baseline) != baseline {
		t.Fatal("owned error output decoded/released", got, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got, err = decodeContextValue(ctx, 321, value, 0, "AXStaticText", "", lib); !errors.Is(err, context.Canceled) || got != (contextScalar{}) || borrowedRetainCount(t, lib, value, baseline) != baseline {
		t.Fatal("cancel borrowed value", got, err)
	}
}

// Keep the external fixture ownership balanced when a release mutant is killed.
// The original count is still returned so the assertion observes the defect.
func borrowedRetainCount(t *testing.T, lib *cfhandle.Library, value uintptr, expected int) int {
	count := acquireTestRetains(t, value)
	if count == expected-1 {
		lib.Retain(value)
	}
	return count
}
