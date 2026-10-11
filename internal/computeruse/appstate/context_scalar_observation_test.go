package appstate

import (
	"context"
	"errors"
	"math"
	"strings"
	"testing"
	"unsafe"

	"github.com/tmc/apple/corefoundation"
	"github.com/tmc/apple/foundation"
	"github.com/tmc/apple/x/axuiautomation"
	"github.com/tmc/axmcp/internal/purego/cfhandle"
)

func observationTestFunctions(t *testing.T) *contextScalarObservationFunctions {
	t.Helper()
	f, err := loadContextScalarObservationFunctions()
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestScalarObservationSameCopy(t *testing.T) {
	lib, err := cfhandle.Open()
	if err != nil {
		t.Fatal(err)
	}
	old := contextValueCopy
	t.Cleanup(func() { contextValueCopy = old })
	empty := corefoundation.CFStringCreateWithCString(0, "", corefoundation.CFStringEncoding(corefoundation.KCFStringEncodingUTF8))
	defer lib.Release(uintptr(empty))
	text := corefoundation.CFStringCreateWithCString(0, "true", corefoundation.CFStringEncoding(corefoundation.KCFStringEncodingUTF8))
	defer lib.Release(uintptr(text))
	zero, two := int64(0), int64(2)
	n0 := corefoundation.CFNumberCreate(0, corefoundation.KCFNumberSInt64Type, unsafe.Pointer(&zero))
	defer lib.Release(uintptr(n0))
	n2 := corefoundation.CFNumberCreate(0, corefoundation.KCFNumberSInt64Type, unsafe.Pointer(&two))
	defer lib.Release(uintptr(n2))
	nan := math.NaN()
	nn := corefoundation.CFNumberCreate(0, corefoundation.KCFNumberFloat64Type, unsafe.Pointer(&nan))
	defer lib.Release(uintptr(nn))
	for _, tt := range []struct {
		name, role                             string
		ref                                    uintptr
		text                                   string
		payloadPresent, boolPresent, boolValue bool
	}{
		{"empty", "AXTextField", uintptr(empty), "", true, false, false}, {"literal", "AXTextField", uintptr(text), "true", true, false, false},
		{"false", "AXCheckBox", uintptr(corefoundation.KCFBooleanFalse), "off", true, true, false}, {"true", "AXCheckBox", uintptr(corefoundation.KCFBooleanTrue), "on", true, true, true},
		{"zero", "AXSlider", uintptr(n0), "0", true, true, false}, {"two", "AXCheckBox", uintptr(n2), "2", true, false, false}, {"nonfinite", "AXSlider", uintptr(nn), "", false, false, false},
		{"textarea boolean", "AXTextArea", uintptr(corefoundation.KCFBooleanFalse), "", false, true, false}, {"textarea number", "AXTextArea", uintptr(n0), "", false, true, false}, {"textarea string", "AXTextArea", uintptr(empty), "", true, false, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			copies := 0
			contextValueCopy = func(ref, key uintptr, out *uintptr) axuiautomation.AXError {
				copies++
				if ref != 321 || contextStringValue(key) != "AXValue" {
					t.Fatal("wrong copy identity")
				}
				lib.Retain(tt.ref)
				*out = tt.ref
				return 0
			}
			got, err := captureContextValue(context.Background(), 321, tt.role, "", lib)
			want := contextScalarObservation{payload: contextOptionalPayload{text: tt.text, present: tt.payloadPresent, status: scalarObserved}, boolean: contextOptionalBool{value: tt.boolValue, present: tt.boolPresent, status: scalarObserved}}
			if !tt.payloadPresent {
				want.payload.text = ""
			}
			if err != nil || copies != 1 || got.text != tt.text || got.observation != want {
				t.Fatalf("got=%+v err=%v copies=%d want=%+v", got, err, copies, want)
			}
		})
	}
}

func TestScalarObservationStatusAndIndependence(t *testing.T) {
	lib, err := cfhandle.Open()
	if err != nil {
		t.Fatal(err)
	}
	oldCopy, oldLoad, oldClassifier := contextValueCopy, loadContextScalarObservationFunctions, loadContextValueTypeFunctions
	t.Cleanup(func() {
		contextValueCopy = oldCopy
		loadContextScalarObservationFunctions = oldLoad
		loadContextValueTypeFunctions = oldClassifier
	})
	s := corefoundation.CFStringCreateWithCString(0, "x", corefoundation.CFStringEncoding(corefoundation.KCFStringEncodingUTF8))
	defer lib.Release(uintptr(s))
	for _, tt := range []struct {
		status axuiautomation.AXError
		value  bool
		want   scalarObservationStatus
	}{{0, false, scalarObserved}, {contextAXNoValue, true, scalarObserved}, {contextAXAttributeUnsupported, true, scalarObserved}, {-25204, true, scalarUnavailable}} {
		contextValueCopy = func(_ uintptr, _ uintptr, out *uintptr) axuiautomation.AXError {
			if tt.value {
				lib.Retain(uintptr(s))
				*out = uintptr(s)
			}
			return tt.status
		}
		got, err := captureContextValue(context.Background(), 321, "AXTextField", "", lib)
		if err != nil || got.observation != (contextScalarObservation{payload: contextOptionalPayload{status: tt.want}, boolean: contextOptionalBool{status: tt.want}}) {
			t.Fatalf("got=%+v err=%v", got, err)
		}
	}
	contextValueCopy = func(_ uintptr, _ uintptr, out *uintptr) axuiautomation.AXError {
		lib.Retain(uintptr(s))
		*out = uintptr(s)
		return 0
	}
	loadContextValueTypeFunctions = func() (*contextValueTypeFunctions, error) { return nil, errors.New("classifier unavailable") }
	got, err := captureContextValue(context.Background(), 321, "AXTextField", "", lib)
	if err != nil || got.text != "x" || !got.observation.payload.present || got.observation.payload.status != scalarObserved || got.valueType.Known {
		t.Fatalf("independent classifier got=%+v err=%v", got, err)
	}
	loadContextScalarObservationFunctions = func() (*contextScalarObservationFunctions, error) { return nil, errors.New("binding unavailable") }
	got, err = captureContextValue(context.Background(), 321, "AXTextField", "", lib)
	if err != nil || got.text != "x" || got.observation.payload.status != scalarObserved || !got.observation.payload.present || got.observation.boolean.status != scalarUnavailable {
		t.Fatalf("got=%+v err=%v", got, err)
	}
	for _, r := range []struct{ role, subrole string }{{"AXSecureTextField", ""}, {"AXTextField", "AXSecureTextField"}, {"AXButton", ""}, {"AXWebArea", ""}} {
		got := contextScalar{}
		copies := 0
		contextValue(r.role, r.subrole, func() string {
			copies++
			got, _ = captureContextValue(context.Background(), 321, r.role, r.subrole, lib)
			return got.text
		})
		if copies != 0 || got.observation != (contextScalarObservation{}) {
			t.Fatalf("%s/%s read or fabricated evidence", r.role, r.subrole)
		}
	}
}

func TestScalarObservationRejectsNumberSubclass(t *testing.T) {
	f := observationTestFunctions(t)
	n := foundation.NewDecimalNumberWithString("1")
	if n.ID == 0 {
		t.Fatal("create decimal")
	}
	defer n.Release()
	got, err := f.boolean(context.Background(), uintptr(n.ID))
	if err != nil || got != (contextOptionalBool{status: scalarUnavailable}) {
		t.Fatalf("decimal got=%+v err=%v", got, err)
	}
}

func TestScalarStringObservationMalformedAndCancellation(t *testing.T) {
	oldType, oldLength, oldBytes := contextCFTypeID, contextScalarStringLength, contextScalarStringBytes
	t.Cleanup(func() {
		contextCFTypeID = oldType
		contextScalarStringLength = oldLength
		contextScalarStringBytes = oldBytes
	})
	for _, tt := range []struct {
		name                    string
		length, converted, used int
		bytes                   string
		status                  scalarObservationStatus
		present                 bool
		cancelPhase             string
	}{
		{"empty", 0, 0, 0, "", scalarObserved, true, ""}, {"valid", 2, 2, 2, "ok", scalarObserved, true, ""}, {"invalid utf8", 2, 2, 2, "\xffx", scalarInvalid, false, ""}, {"zero fabricated", 2, 2, 0, "", scalarInvalid, false, ""},
		{"empty fabricated", 0, 0, 2, "ok", scalarInvalid, false, ""}, {"partial", 2, 1, 2, "ok", scalarInvalid, false, ""}, {"overcap", 16385, 0, 0, "", scalarInvalid, false, ""}, {"negative", -1, 0, 0, "", scalarInvalid, false, ""}, {"cancel type", 2, 2, 2, "ok", scalarWithheld, false, "type"}, {"cancel length", 2, 2, 2, "ok", scalarWithheld, false, "length"}, {"cancel bytes", 2, 2, 2, "ok", scalarWithheld, false, "bytes"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			cancelled := false
			check := func(phase string) {
				if tt.cancelPhase == phase {
					cancel()
					cancelled = true
				}
			}
			contextCFTypeID = func(uintptr) uintptr { check("type"); return uintptr(corefoundation.CFStringGetTypeID()) }
			contextScalarStringLength = func(corefoundation.CFStringRef) corefoundation.CFIndex {
				if cancelled {
					t.Fatal("length read after cancellation")
				}
				check("length")
				return tt.length
			}
			reads := 0
			contextScalarStringBytes = func(_ corefoundation.CFStringRef, _ corefoundation.CFRange, _ corefoundation.CFStringEncoding, _ byte, _ bool, buffer []byte, _ int, used *corefoundation.CFIndex) corefoundation.CFIndex {
				if cancelled {
					t.Fatal("bytes read after cancellation")
				}
				reads++
				copy(buffer, tt.bytes)
				*used = tt.used
				check("bytes")
				return tt.converted
			}
			text, payload, err := contextScalarStringObservation(ctx, 123)
			wantText := tt.bytes
			if tt.converted != tt.length || tt.used == 0 || tt.length < 0 || tt.length > 16384 || cancelled {
				wantText = ""
			}
			if text != wantText || payload.status != tt.status || payload.present != tt.present || !tt.present && payload.text != "" || cancelled && !errors.Is(err, context.Canceled) || !cancelled && err != nil {
				t.Fatalf("text=%q payload=%+v err=%v", text, payload, err)
			}
			if (tt.length < 0 || tt.length > 16384 || tt.cancelPhase == "type" || tt.cancelPhase == "length") && reads != 0 {
				t.Fatal("unexpected string bytes read")
			}
		})
	}
}

func TestScalarObservationClassSamples(t *testing.T) {
	for _, stage := range []string{"success", "nil sample", "nil class", "cancel create", "cancel class"} {
		t.Run(stage, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			creates, releases := 0, 0
			f := contextScalarObservationFunctions{cache: new(contextScalarClassCache), release: func(uintptr) { releases++ }}
			create := func() uintptr {
				creates++
				if stage == "nil sample" {
					return 0
				}
				if stage == "cancel create" {
					cancel()
				}
				return uintptr(creates)
			}
			f.createInteger = func(uintptr, int, *int64) uintptr { return create() }
			f.createDouble = func(uintptr, int, *float64) uintptr { return create() }
			f.objectClass = func(uintptr) uintptr {
				if ctx.Err() != nil {
					t.Fatal("class read after cancellation")
				}
				if stage == "nil class" {
					return 0
				}
				if stage == "cancel class" {
					cancel()
				}
				return 7
			}
			ordinary, err := f.ordinaryNumber(ctx, 123)
			if stage == "success" {
				if !ordinary || err != nil || creates != 9 || releases != 9 {
					t.Fatalf("ordinary=%t err=%v creates=%d releases=%d", ordinary, err, creates, releases)
				}
				f.ordinaryNumber(ctx, 123)
				if creates != 9 {
					t.Fatal("samples repeated after successful cache")
				}
			}
			if stage == "nil sample" && (ordinary || err != nil || releases != 0 || f.cache.classes != nil) {
				t.Fatal("nil sample admitted or cached")
			}
			if stage == "nil class" && (ordinary || err != nil || releases != 1 || f.cache.classes != nil) {
				t.Fatal("nil class admitted or leaked")
			}
			if strings.HasPrefix(stage, "cancel") && (ordinary || !errors.Is(err, context.Canceled) || releases != 1 || f.cache.classes != nil) {
				t.Fatalf("cancel ordinary=%t err=%v releases=%d", ordinary, err, releases)
			}
		})
	}
}

func TestScalarObservationDatePresence(t *testing.T) {
	base := dateTestFunctions(t)
	empty := []byte{}
	ref := base.stringCreate(0, unsafe.SliceData(empty), 0, uint32(corefoundation.KCFStringEncodingUTF8), false)
	if ref == 0 {
		t.Fatal("create empty string")
	}
	defer base.release(ref)
	for _, tt := range []struct {
		name    string
		value   uintptr
		present bool
		status  scalarObservationStatus
	}{{"nil", 0, false, scalarUnavailable}, {"empty", ref, true, scalarObserved}, {"wrong type", uintptr(corefoundation.KCFBooleanFalse), false, scalarInvalid}} {
		got, err := base.stringObservation(context.Background(), tt.value)
		if err != nil || got.text != "" || got.present != tt.present || got.status != tt.status {
			t.Fatalf("%s got=%+v err=%v", tt.name, got, err)
		}
	}
	for _, phase := range []string{"nil alloc", "nil init", "nil result", "empty result"} {
		f := *base
		f.formatterClass = 10
		f.alloc = 1
		f.init = 2
		f.releaseSelector = 3
		releases, pops := 0, 0
		f.poolPush = func() uintptr { return 20 }
		f.poolPop = func(uintptr) { pops++ }
		f.void = func(uintptr, uintptr) { releases++ }
		f.object = func(_ uintptr, selector uintptr) uintptr {
			if selector == 1 {
				if phase == "nil alloc" {
					return 0
				}
				return 30
			}
			if phase == "nil init" {
				return 0
			}
			return 31
		}
		f.integerArg = func(uintptr, uintptr, int) {}
		f.objectArg = func(uintptr, uintptr, uintptr) uintptr {
			if phase == "nil result" {
				return 0
			}
			return ref
		}
		got, err := f.formatObservation(context.Background(), 99, 2)
		want := contextOptionalPayload{status: scalarUnavailable}
		if phase == "empty result" {
			want = contextOptionalPayload{present: true, status: scalarObserved}
		}
		wantReleases := 1
		if phase == "nil alloc" || phase == "nil init" {
			wantReleases = 0
		}
		if err != nil || got != want || releases != wantReleases || pops != 1 {
			t.Fatalf("%s got=%+v err=%v releases=%d pops=%d", phase, got, err, releases, pops)
		}
	}
}

func TestScalarObservationCancelBoundaries(t *testing.T) {
	base := observationTestFunctions(t)
	for _, phase := range []string{"type", "boolean type", "boolean value", "number type", "class", "number value"} {
		t.Run(phase, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			f := *base
			f.cache = &contextScalarClassCache{classes: map[uintptr]bool{7: true}}
			check := func(name string) {
				if ctx.Err() != nil {
					t.Fatalf("%s read after cancellation", name)
				}
				if phase == name {
					cancel()
				}
			}
			f.typeID = func(uintptr) uintptr {
				check("type")
				if phase == "boolean value" {
					return base.booleanType()
				}
				return base.numberType()
			}
			f.booleanType = func() uintptr { check("boolean type"); return base.booleanType() }
			f.booleanValue = func(uintptr) bool { check("boolean value"); return false }
			f.numberType = func() uintptr { check("number type"); return base.numberType() }
			f.objectClass = func(uintptr) uintptr { check("class"); return 7 }
			f.numberDouble = func(_ uintptr, _ int, out *float64) bool { check("number value"); *out = 0; return true }
			got, err := f.boolean(ctx, 123)
			if !errors.Is(err, context.Canceled) || got != (contextOptionalBool{}) {
				t.Fatalf("got=%+v err=%v", got, err)
			}
		})
	}
}

func TestScalarObservationBindingFailures(t *testing.T) {
	for _, phase := range []string{"open", "zero handle", "symbol", "zero symbol", "register"} {
		t.Run(phase, func(t *testing.T) {
			closed, symbols := 0, 0
			loader := contextTitleLoader{open: func(string, int) (uintptr, error) {
				if phase == "open" {
					return 0, errors.New("open")
				}
				if phase == "zero handle" {
					return 0, nil
				}
				return 7, nil
			}, close: func(uintptr) error { closed++; return nil }, symbol: func(uintptr, string) (uintptr, error) {
				symbols++
				if symbols == 3 && phase == "symbol" {
					return 0, errors.New("symbol")
				}
				if symbols == 3 && phase == "zero symbol" {
					return 0, nil
				}
				return uintptr(symbols), nil
			}, register: func(any, uintptr) {
				if phase == "register" {
					panic("register")
				}
			}}
			f, err := openContextScalarObservationFunctions(loader)
			wantClosed := 1
			if phase == "open" || phase == "zero handle" {
				wantClosed = 0
			}
			if f != nil || err == nil || closed != wantClosed {
				t.Fatalf("f=%v err=%v closes=%d", f, err, closed)
			}
		})
	}
}

func TestScalarObservationSingleStringDecode(t *testing.T) {
	lib, err := cfhandle.Open()
	if err != nil {
		t.Fatal(err)
	}
	s := corefoundation.CFStringCreateWithCString(0, "shared", corefoundation.CFStringEncoding(corefoundation.KCFStringEncodingUTF8))
	defer lib.Release(uintptr(s))
	oldCopy, oldBytes := contextValueCopy, contextScalarStringBytes
	t.Cleanup(func() { contextValueCopy = oldCopy; contextScalarStringBytes = oldBytes })
	contextValueCopy = func(_ uintptr, _ uintptr, out *uintptr) axuiautomation.AXError {
		lib.Retain(uintptr(s))
		*out = uintptr(s)
		return 0
	}
	decodes := 0
	contextScalarStringBytes = func(value corefoundation.CFStringRef, r corefoundation.CFRange, encoding corefoundation.CFStringEncoding, loss byte, external bool, buffer []byte, capacity int, used *corefoundation.CFIndex) corefoundation.CFIndex {
		decodes++
		return oldBytes(value, r, encoding, loss, external, buffer, capacity, used)
	}
	got, err := captureContextValue(context.Background(), 321, "AXTextField", "", lib)
	if err != nil || decodes != 1 || got.text != "shared" || got.observation.payload.text != "shared" || unsafe.StringData(got.text) != unsafe.StringData(got.observation.payload.text) {
		t.Fatalf("got=%+v err=%v decodes=%d", got, err, decodes)
	}
}

func TestScalarObservationOriginalNumericConversion(t *testing.T) {
	lib, err := cfhandle.Open()
	if err != nil {
		t.Fatal(err)
	}
	integer := int64(1)
	i := corefoundation.CFNumberCreate(0, corefoundation.KCFNumberSInt64Type, unsafe.Pointer(&integer))
	defer lib.Release(uintptr(i))
	number := float64(1.25)
	f := corefoundation.CFNumberCreate(0, corefoundation.KCFNumberFloat64Type, unsafe.Pointer(&number))
	defer lib.Release(uintptr(f))
	oldCopy, oldInteger, oldDouble := contextValueCopy, contextScalarNumberInteger, contextScalarNumberDouble
	oldLoad := loadContextScalarObservationFunctions
	base := observationTestFunctions(t)
	t.Cleanup(func() {
		contextValueCopy = oldCopy
		contextScalarNumberInteger = oldInteger
		contextScalarNumberDouble = oldDouble
		loadContextScalarObservationFunctions = oldLoad
	})
	for _, tt := range []struct {
		name     string
		value    uintptr
		first    bool
		floating bool
		text     string
	}{{"integer first failure", uintptr(i), false, false, ""}, {"integer first success", uintptr(i), true, false, "1"}, {"float first failure", uintptr(f), false, true, ""}, {"float first success", uintptr(f), true, true, "1.25"}} {
		t.Run(tt.name, func(t *testing.T) {
			calls := 0
			checkedCalls := 0
			checked := *base
			checked.numberDouble = func(_ uintptr, _ int, out *float64) bool {
				checkedCalls++
				if tt.floating {
					*out = 1.25
				} else {
					*out = 1
				}
				return !tt.first
			}
			loadContextScalarObservationFunctions = func() (*contextScalarObservationFunctions, error) { return &checked, nil }
			contextScalarNumberInteger = func(_ uintptr, out *int64) bool {
				calls++
				*out = 1
				if calls == 1 {
					return tt.first
				}
				return !tt.first
			}
			contextScalarNumberDouble = func(_ uintptr, out *float64) bool {
				calls++
				*out = 1.25
				if calls == 1 {
					return tt.first
				}
				return !tt.first
			}
			contextValueCopy = func(_ uintptr, _ uintptr, out *uintptr) axuiautomation.AXError {
				lib.Retain(tt.value)
				*out = tt.value
				return 0
			}
			got, err := captureContextValue(context.Background(), 321, "AXSlider", "", lib)
			want := contextOptionalPayload{text: tt.text, present: tt.first, status: scalarObserved}
			if err != nil || calls != 1 || checkedCalls != 1 || got.text != tt.text || got.floating != (tt.floating && tt.first) || got.observation.payload != want {
				t.Fatalf("got=%+v err=%v calls=%d checked=%d want=%+v", got, err, calls, checkedCalls, want)
			}
		})
	}
}
