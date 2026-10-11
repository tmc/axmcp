package appstate

import (
	"context"
	"errors"
	"math"
	"strings"
	"testing"
	"unsafe"

	"github.com/tmc/apple/corefoundation"
	"github.com/tmc/apple/x/axuiautomation"
	"github.com/tmc/axmcp/internal/computeruse"
	"github.com/tmc/axmcp/internal/purego/cfhandle"
)

func TestCaptureContextValueTypes(t *testing.T) {
	lib, err := cfhandle.Open()
	if err != nil {
		t.Fatal(err)
	}
	old := contextValueCopy
	oldDate := contextDateCopy
	contextDateCopy = func(uintptr, uintptr, *uintptr) axuiautomation.AXError { return contextAXNoValue }
	t.Cleanup(func() { contextValueCopy = old; contextDateCopy = oldDate })
	integer := int64(7)
	floating := math.NaN()
	i := corefoundation.CFNumberCreate(0, corefoundation.KCFNumberSInt64Type, unsafe.Pointer(&integer))
	f := corefoundation.CFNumberCreate(0, corefoundation.KCFNumberFloat64Type, unsafe.Pointer(&floating))
	empty := corefoundation.CFStringCreateWithCString(0, "", corefoundation.CFStringEncoding(corefoundation.KCFStringEncodingUTF8))
	long := corefoundation.CFStringCreateWithCString(0, strings.Repeat("x", 16385), corefoundation.CFStringEncoding(corefoundation.KCFStringEncodingUTF8))
	date := corefoundation.CFDateCreate(0, 0)
	dateFunctions := dateTestFunctions(t)
	dateText, dateErr := dateFunctions.format(context.Background(), uintptr(date), 2)
	if dateErr != nil {
		t.Fatal(dateErr)
	}
	urlText := corefoundation.CFStringCreateWithCString(0, "https://example.invalid", corefoundation.CFStringEncoding(corefoundation.KCFStringEncodingUTF8))
	url := corefoundation.CFURLCreateWithString(0, urlText, 0)
	for _, ref := range []uintptr{uintptr(i), uintptr(f), uintptr(empty), uintptr(long), uintptr(date), uintptr(urlText), uintptr(url)} {
		if ref == 0 {
			t.Fatal("create CF fixture")
		}
		defer lib.Release(ref)
	}
	for _, tt := range []struct {
		name                      string
		ref                       uintptr
		role, subrole, text, kind string
		floating                  bool
	}{
		{"integer", uintptr(i), "AXSlider", "", "7", "integer", false},
		{"ordinary checkbox", uintptr(i), "AXCheckBox", "", "7", "integer", false},
		{"checkbox switch", uintptr(i), "AXCheckBox", "AXSwitch", "7", "boolean", false},
		{"checkbox toggle", uintptr(i), "AXCheckBox", "AXToggle", "7", "boolean", false},
		{"other switch", uintptr(i), "AXSwitch", "AXToggle", "7", "integer", false},
		{"textarea numeric", uintptr(i), "AXTextArea", "", "", "integer", false},
		{"empty string", uintptr(empty), "AXTextField", "", "", "string", false},
		{"oversized legacy string", uintptr(long), "AXTextField", "", "", "string", false},
		{"nonfinite float", uintptr(f), "AXSlider", "", "", "float", false},
		{"boolean", uintptr(corefoundation.KCFBooleanTrue), "AXCheckBox", "", "on", "boolean", false},
		{"date", uintptr(date), "AXTextField", "", dateText, "date", false},
		{"unknown", uintptr(url), "AXTextField", "", "", "unknown", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			calls := 0
			contextValueCopy = func(ref, key uintptr, out *uintptr) axuiautomation.AXError {
				calls++
				if ref != 123 || contextStringValue(key) != "AXValue" {
					t.Fatal("wrong acquisition identity")
				}
				lib.Retain(tt.ref)
				*out = tt.ref
				return 0
			}
			got, err := captureContextValue(context.Background(), 123, tt.role, tt.subrole, lib)
			want := computeruse.ValueType{Name: tt.kind, Known: true, Present: true}
			if err != nil || calls != 1 || got.text != tt.text || got.floating != tt.floating || got.valueType != want {
				t.Fatalf("got %+v, %v calls=%d want text=%q type=%+v", got, err, calls, tt.text, want)
			}
		})
	}
}

func TestCaptureContextValueStatusAndOwnership(t *testing.T) {
	lib, err := cfhandle.Open()
	if err != nil {
		t.Fatal(err)
	}
	old := contextValueCopy
	t.Cleanup(func() { contextValueCopy = old })
	// Mutable strings provide a dynamic retain-count control rather than an immortal literal.
	s := corefoundation.CFStringCreateMutable(0, 0)
	if s == 0 {
		t.Fatal("create string")
	}
	defer lib.Release(uintptr(s))
	count := titleRetainCount(t)
	before := count(uintptr(s))
	for _, tt := range []struct {
		name   string
		status axuiautomation.AXError
		value  bool
		known  bool
	}{
		{"success nil", 0, false, true}, {"no value", contextAXNoValue, false, true}, {"unsupported", contextAXAttributeUnsupported, false, true},
		{"no value retained", contextAXNoValue, true, true}, {"unsupported retained", contextAXAttributeUnsupported, true, true},
		{"cannot complete", -25204, true, false}, {"invalid", -25202, true, false}, {"not implemented", -25208, true, false}, {"parameter unsupported", -25213, true, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			calls := 0
			contextValueCopy = func(ref, key uintptr, out *uintptr) axuiautomation.AXError {
				calls++
				if tt.value {
					lib.Retain(uintptr(s))
					*out = uintptr(s)
				}
				return tt.status
			}
			got, err := captureContextValue(context.Background(), 1, "AXTextField", "", lib)
			if err != nil || calls != 1 || got.text != "" || got.valueType != (computeruse.ValueType{Known: tt.known}) || count(uintptr(s)) != before {
				t.Fatalf("got %+v err=%v calls=%d retained=%d want=%d", got, err, calls, count(uintptr(s)), before)
			}
		})
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	contextValueCopy = func(uintptr, uintptr, *uintptr) axuiautomation.AXError { t.Fatal("read after cancellation"); return 0 }
	if got, err := captureContextValue(ctx, 1, "AXTextField", "", lib); !errors.Is(err, context.Canceled) || got != (contextScalar{}) {
		t.Fatalf("got %+v %v", got, err)
	}
	ctx, cancel = context.WithCancel(context.Background())
	contextValueCopy = func(ref, key uintptr, out *uintptr) axuiautomation.AXError {
		lib.Retain(uintptr(s))
		*out = uintptr(s)
		cancel()
		return 0
	}
	if got, err := captureContextValue(ctx, 1, "AXTextField", "", lib); !errors.Is(err, context.Canceled) || got != (contextScalar{}) || count(uintptr(s)) != before {
		t.Fatalf("got %+v %v retained=%d", got, err, count(uintptr(s)))
	}
}

func TestContextValueTypeEligibility(t *testing.T) {
	for _, tt := range []struct {
		role, subrole string
		reads         int
		secure        bool
	}{
		{"AXSecureTextField", "", 0, true}, {"AXTextField", "AXSecureTextField", 0, true}, {"AXGroup", "", 0, false}, {"AXWebArea", "", 0, false}, {"AXTextArea", "", 1, false}, {"AXCheckBox", "AXSwitch", 1, false},
	} {
		calls := 0
		_, secure := contextValue(tt.role, tt.subrole, func() string { calls++; return "x" })
		if calls != tt.reads || secure != tt.secure {
			t.Fatalf("%s/%s reads=%d secure=%t", tt.role, tt.subrole, calls, secure)
		}
	}
}

func TestCaptureContextValueClassifierFailureAndCancellation(t *testing.T) {
	lib, err := cfhandle.Open()
	if err != nil {
		t.Fatal(err)
	}
	oldCopy, oldLoad := contextValueCopy, loadContextValueTypeFunctions
	t.Cleanup(func() { contextValueCopy = oldCopy; loadContextValueTypeFunctions = oldLoad })
	s := corefoundation.CFStringCreateWithCString(0, "payload", corefoundation.CFStringEncoding(corefoundation.KCFStringEncodingUTF8))
	defer lib.Release(uintptr(s))
	contextValueCopy = func(ref, key uintptr, out *uintptr) axuiautomation.AXError {
		lib.Retain(uintptr(s))
		*out = uintptr(s)
		return 0
	}
	loadContextValueTypeFunctions = func() (*contextValueTypeFunctions, error) { return nil, errors.New("unavailable binding") }
	got, err := captureContextValue(context.Background(), 1, "AXTextField", "", lib)
	if err != nil || got.text != "payload" || got.valueType != (computeruse.ValueType{}) {
		t.Fatalf("got %+v %v", got, err)
	}
	f, err := oldLoad()
	if err != nil {
		t.Fatal(err)
	}
	for _, phase := range []string{"type", "number", "boolean", "string", "date", "float"} {
		t.Run(phase, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			copyF := *f
			switch phase {
			case "type":
				copyF.typeID = func(uintptr) uintptr { cancel(); return 1 }
			case "number":
				copyF.numberType = func() uintptr { cancel(); return 1 }
			case "boolean":
				copyF.booleanType = func() uintptr { cancel(); return 1 }
			case "string":
				copyF.stringType = func() uintptr { cancel(); return 1 }
			case "date":
				copyF.typeID = func(uintptr) uintptr { return 999 }
				copyF.dateType = func() uintptr { cancel(); return 1 }
			case "float":
				copyF.typeID = func(uintptr) uintptr { return f.numberType() }
				copyF.numberFloat = func(uintptr) bool { cancel(); return true }
			}
			loadContextValueTypeFunctions = func() (*contextValueTypeFunctions, error) { return &copyF, nil }
			got, err := captureContextValue(ctx, 1, "AXTextField", "", lib)
			if !errors.Is(err, context.Canceled) || got != (contextScalar{}) {
				t.Fatalf("got %+v %v", got, err)
			}
		})
	}
}

func TestContextValueTypeBindings(t *testing.T) {
	for _, stage := range []string{"success", "open", "zero handle", "symbol", "zero symbol", "register"} {
		t.Run(stage, func(t *testing.T) {
			closed, registered, symbols := 0, 0, 0
			loader := contextTitleLoader{
				open: func(string, int) (uintptr, error) {
					if stage == "open" {
						return 0, errors.New("open")
					}
					if stage == "zero handle" {
						return 0, nil
					}
					return 7, nil
				},
				symbol: func(handle uintptr, name string) (uintptr, error) {
					symbols++
					if handle != 7 {
						t.Fatal("wrong handle")
					}
					if symbols == 4 && stage == "symbol" {
						return 0, errors.New("symbol")
					}
					if symbols == 4 && stage == "zero symbol" {
						return 0, nil
					}
					return uintptr(symbols), nil
				},
				register: func(any, uintptr) {
					registered++
					if registered == 4 && stage == "register" {
						panic("register")
					}
				},
				close: func(handle uintptr) error {
					if handle != 7 {
						t.Fatal("wrong close")
					}
					closed++
					return nil
				},
			}
			f, err := openContextValueTypeFunctions(loader)
			if stage == "success" {
				if err != nil || f == nil || closed != 0 || registered != 6 {
					t.Fatalf("f=%v err=%v closed=%d registered=%d", f, err, closed, registered)
				}
				return
			}
			wantClose := 1
			if stage == "open" || stage == "zero handle" {
				wantClose = 0
			}
			if err == nil || f != nil || closed != wantClose {
				t.Fatalf("f=%v err=%v closed=%d want=%d", f, err, closed, wantClose)
			}
		})
	}
}
