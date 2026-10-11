package appstate

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/tmc/apple/corefoundation"
	"github.com/tmc/apple/x/axuiautomation"
	"github.com/tmc/axmcp/internal/purego/cfhandle"
	"os"
	"strings"
	"testing"
	"unsafe"
)

// The string, style ranges and expected body were independently recorded from
// WebKit AX and the OpenAI app preview. This is a controlled-page oracle.
func TestNativeWebDocument(t *testing.T) {
	var fixture struct {
		Text, Want string
		Runs       []struct {
			Start, End       int
			Bold, Underline  bool
			Link, Attachment string
		}
	}
	data, err := os.ReadFile("testdata/native_web_document.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	var runs []webRun
	for _, r := range fixture.Runs {
		runs = append(runs, webRun{start: r.Start, end: r.End, bold: r.Bold, underline: r.Underline, link: r.Link, attachment: r.Attachment})
	}
	got, err := renderWebText(fixture.Text, runs)
	if err != nil || got != fixture.Want {
		t.Fatalf("rendered native document differs:\ngot %q\nwant %q", got, fixture.Want)
	}
}

func TestWebRunBoundaries(t *testing.T) {
	for _, tt := range []struct {
		name, text string
		runs       []webRun
		want       string
		ok         bool
	}{
		{"supplementary", "a😀b", []webRun{{start: 0, end: 1}, {start: 1, end: 3, bold: true}, {start: 3, end: 4}}, "a**😀**b", true},
		{"split surrogate", "😀", []webRun{{start: 0, end: 1}, {start: 1, end: 2}}, "", false},
		{"gap", "ab", []webRun{{start: 1, end: 2}}, "", false},
		{"overlap", "ab", []webRun{{start: 0, end: 2}, {start: 1, end: 2}}, "", false},
		{"out of bounds", "a", []webRun{{start: 0, end: 2}}, "", false},
		{"negative", "a", []webRun{{start: -1, end: 1}}, "", false},
		{"zero run", "a", []webRun{{start: 0, end: 0}}, "", false},
		{"incomplete", "ab", []webRun{{start: 0, end: 1}}, "", false},
		{"invalid UTF8", string([]byte{0xff}), nil, "", false},
		{"attachment mismatch", "password", []webRun{{start: 0, end: 8, attachment: "[secure text field]"}}, "", false},
		{"attachment", "\ufffc", []webRun{{start: 0, end: 1, attachment: "[secure text field: Password]"}}, "[secure text field: Password]", true},
		{"oversized document", strings.Repeat("a", 16385), nil, "", false},
		{"output budget", "\ufffc", []webRun{{start: 0, end: 1, attachment: strings.Repeat("a", 65537)}}, "", false},
		{"empty", "", nil, "", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := renderWebText(tt.text, tt.runs)
			ok := err == nil
			if ok != tt.ok || got != tt.want {
				t.Fatalf("got %q,%v; want %q,%v", got, ok, tt.want, tt.ok)
			}
		})
	}
}

func TestWebDocumentLength(t *testing.T) {
	lib, err := cfhandle.Open()
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name  string
		value int64
		ok    bool
	}{{"zero", 0, true}, {"native", 127, true}, {"limit", 16384, true}, {"excessive", 16385, false}, {"negative", -1, false}} {
		t.Run(tt.name, func(t *testing.T) {
			v := corefoundation.CFNumberCreate(0, corefoundation.KCFNumberSInt64Type, unsafe.Pointer(&tt.value))
			defer lib.Release(uintptr(v))
			got, ok := webDocumentLength(uintptr(v))
			if ok != tt.ok || ok && got != int(tt.value) {
				t.Fatalf("got %d,%v", got, ok)
			}
		})
	}
	f := 127.0
	floating := corefoundation.CFNumberCreate(0, corefoundation.KCFNumberFloat64Type, unsafe.Pointer(&f))
	defer lib.Release(uintptr(floating))
	text := corefoundation.CFStringCreateWithCString(0, "127", corefoundation.CFStringEncoding(corefoundation.KCFStringEncodingUTF8))
	defer lib.Release(uintptr(text))
	for _, v := range []uintptr{0, uintptr(floating), uintptr(text)} {
		if _, ok := webDocumentLength(v); ok {
			t.Fatal("accepted unsupported count type")
		}
	}
}

// Parameterized AX calls are replaced at the boundary; the returned objects are
// real CF values. This verifies that rejecting bounds precedes document reads.
func TestWebReadBounds(t *testing.T) {
	lib, err := cfhandle.Open()
	if err != nil {
		t.Fatal(err)
	}
	app := axuiautomation.NewApplicationFromPID(int32(os.Getpid()))
	if app == nil {
		t.Fatal("create AX application")
	}
	defer app.Close()
	copyOriginal, rangeOriginal, timeoutOriginal := copyParameterizedAttribute, webRangeType, axSetMessagingTimeout
	defer func() {
		copyParameterizedAttribute = copyOriginal
		webRangeType = rangeOriginal
		axSetMessagingTimeout = timeoutOriginal
	}()
	axSetMessagingTimeout = func(uintptr, float32) int32 { return 0 }
	webRangeType = func() uintptr { return uintptr(corefoundation.CFStringGetTypeID()) }
	marker := corefoundation.CFStringCreateWithCString(0, "range", corefoundation.CFStringEncoding(corefoundation.KCFStringEncodingUTF8))
	defer lib.Release(uintptr(marker))
	for _, tt := range []struct {
		name                            string
		count                           int64
		actual                          int
		wrongCount, unsupported, cancel bool
		want                            error
		reads                           int
	}{
		{name: "valid", count: 5, actual: 5, reads: 3},
		{name: "oversized advertised", count: 16385, want: ErrCaptureResourceLimit, reads: 2},
		{name: "negative advertised", count: -1, want: ErrCaptureResourceLimit, reads: 2},
		{name: "wrong count type", wrongCount: true, want: ErrCaptureResourceLimit, reads: 2},
		{name: "changed length", count: 5, actual: 4, want: ErrContextTreeUnavailable, reads: 3},
		{name: "oversized returned", count: 5, actual: 16385, want: ErrCaptureResourceLimit, reads: 3},
		{name: "unsupported", unsupported: true, reads: 1},
		{name: "canceled", cancel: true, want: context.Canceled},
	} {
		t.Run(tt.name, func(t *testing.T) {
			count := corefoundation.CFNumberCreate(0, corefoundation.KCFNumberSInt64Type, unsafe.Pointer(&tt.count))
			defer lib.Release(uintptr(count))
			raw := corefoundation.CFStringCreateWithCString(0, strings.Repeat("a", tt.actual), corefoundation.CFStringEncoding(corefoundation.KCFStringEncodingUTF8))
			defer lib.Release(uintptr(raw))
			document := corefoundation.CFAttributedStringCreate(0, raw, 0)
			defer lib.Release(uintptr(document))
			calls := 0
			copyParameterizedAttribute = func(_ uintptr, key, input uintptr, out *uintptr) int32 {
				calls++
				switch contextStringValue(key) {
				case "AXTextMarkerRangeForUIElement":
					if tt.unsupported {
						return -25212
					}
					*out = uintptr(marker)
				case "AXLengthForTextMarkerRange":
					if input != uintptr(marker) {
						t.Fatal("wrong range")
					}
					*out = uintptr(count)
					if tt.wrongCount {
						*out = uintptr(raw)
					}
				case "AXAttributedStringForTextMarkerRange":
					if calls != 3 {
						t.Fatal("document read before length")
					}
					*out = uintptr(document)
				default:
					t.Fatal("unexpected AX parameter")
				}
				lib.Retain(*out)
				return 0
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if tt.cancel {
				cancel()
			}
			got, selection, focus, ok, err := webElementText(ctx, app.Root())
			if selection != "" || focus != nil {
				t.Fatal("unexpected selection")
			}
			if !errors.Is(err, tt.want) || calls != tt.reads {
				t.Fatalf("calls=%d err=%v; want calls=%d err=%v", calls, err, tt.reads, tt.want)
			}
			if tt.name == "valid" && (!ok || got != "aaaaa") {
				t.Fatalf("got %q,%v", got, ok)
			}
			if tt.name != "valid" && (ok || got != "") {
				t.Fatal("rejected document published")
			}
		})
	}
}

func TestWebOutputLimit(t *testing.T) {
	_, err := renderWebText("\ufffc", []webRun{{start: 0, end: 1, attachment: strings.Repeat("a", 65537)}})
	if !errors.Is(err, ErrCaptureResourceLimit) {
		t.Fatalf("output limit error=%v", err)
	}
	_, err = renderWebText(strings.Repeat("a", 16385), nil)
	if !errors.Is(err, ErrCaptureResourceLimit) {
		t.Fatalf("UTF-16 limit error=%v", err)
	}
}

func TestNativeWebStyles(t *testing.T) {
	var fixtures []struct {
		Name, Text, Want string
		Runs             []struct {
			Start, End                      int
			Bold, Italic, Underline, Strike bool
			Link                            string
		}
	}
	data, err := os.ReadFile("testdata/native_web_styles.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &fixtures); err != nil {
		t.Fatal(err)
	}
	for _, f := range fixtures {
		t.Run(f.Name, func(t *testing.T) {
			var runs []webRun
			for _, r := range f.Runs {
				runs = append(runs, webRun{start: r.Start, end: r.End, bold: r.Bold, italic: r.Italic, underline: r.Underline, strike: r.Strike, link: r.Link})
			}
			got, err := renderWebText(f.Text, runs)
			if err != nil || got != f.Want {
				t.Fatalf("native style document: err=%v\ngot %q\nwant %q", err, got, f.Want)
			}
		})
	}
}

func TestWebAttachmentSelection(t *testing.T) {
	lib, err := cfhandle.Open()
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name, role, subrole, text                    string
		focused, wrongFocus, wrongSelection, missing bool
		reads                                        int
		want                                         string
		err                                          error
	}{
		{name: "selected", role: "AXTextField", focused: true, text: "selected", reads: 2, want: "selected"},
		{name: "textarea", role: "AXTextArea", focused: true, text: "😀", reads: 2, want: "😀"},
		{name: "search", role: "AXSearchField", focused: true, text: "query", reads: 2, want: "query"},
		{name: "secure role", role: "AXSecureTextField", focused: true, text: "never disclose"},
		{name: "secure subrole", role: "AXTextField", subrole: "AXSecureTextField", focused: true, text: "never disclose"},
		{name: "unsupported role", role: "AXButton", focused: true, text: "never disclose"},
		{name: "unfocused", role: "AXTextField", reads: 1},
		{name: "wrong focus type", role: "AXTextField", wrongFocus: true, reads: 1},
		{name: "empty", role: "AXTextField", focused: true, reads: 2},
		{name: "missing", role: "AXTextField", focused: true, missing: true, reads: 2},
		{name: "wrong selection type", role: "AXTextField", focused: true, wrongSelection: true, reads: 2, err: ErrContextTreeUnavailable},
		{name: "UTF16 limit", role: "AXTextField", focused: true, text: strings.Repeat("😀", 8192), reads: 2, want: strings.Repeat("😀", 8192)},
		{name: "excessive", role: "AXTextField", focused: true, text: strings.Repeat("a", 16385), reads: 2, err: ErrCaptureResourceLimit},
	} {
		t.Run(tt.name, func(t *testing.T) {
			raw := corefoundation.CFStringCreateWithCString(0, tt.text, corefoundation.CFStringEncoding(corefoundation.KCFStringEncodingUTF8))
			defer lib.Release(uintptr(raw))
			calls := 0
			read := func(key string) (uintptr, error) {
				calls++
				var value uintptr
				switch key {
				case "AXFocused":
					value = uintptr(corefoundation.KCFBooleanFalse)
					if tt.focused {
						value = uintptr(corefoundation.KCFBooleanTrue)
					}
					if tt.wrongFocus {
						value = uintptr(raw)
					}
				case "AXSelectedText":
					value = uintptr(raw)
					if tt.wrongSelection {
						value = uintptr(corefoundation.KCFBooleanTrue)
					}
					if tt.missing {
						value = 0
					}
				default:
					t.Fatalf("unexpected read %s", key)
				}
				lib.Retain(value)
				return value, nil
			}
			got, focused, err := webAttachmentSelection(context.Background(), tt.role, tt.subrole, read, nil, lib)
			if focused != (tt.focused && tt.err == nil && tt.reads == 2) || got != tt.want || !errors.Is(err, tt.err) || calls != tt.reads {
				t.Fatalf("got %q err=%v reads=%d; want %q err=%v reads=%d", got, err, calls, tt.want, tt.err, tt.reads)
			}
		})
	}
	calls := 0
	_, _, err = webAttachmentSelection(context.Background(), "AXTextField", "", func(string) (uintptr, error) { calls++; return 0, context.Canceled }, nil, lib)
	if !errors.Is(err, context.Canceled) || calls != 1 {
		t.Fatalf("canceled err=%v reads=%d", err, calls)
	}
}

func TestWebAttachmentFocusGuards(t *testing.T) {
	lib, err := cfhandle.Open()
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name, role, subrole string
		wrongType           bool
		text                string
		want                error
		reads               int
	}{
		{name: "secure", role: "AXTextField", subrole: "AXSecureTextField", want: ErrContextTreeUnavailable},
		{name: "unsupported", role: "AXButton", want: ErrContextTreeUnavailable},
		{name: "wrong type", role: "AXTextField", wrongType: true, want: ErrContextTreeUnavailable, reads: 1},
		{name: "UTF16 bound", role: "AXTextField", text: strings.Repeat("😀", 8193), want: ErrCaptureResourceLimit, reads: 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			raw := corefoundation.CFStringCreateWithCString(0, tt.text, corefoundation.CFStringEncoding(corefoundation.KCFStringEncodingUTF8))
			defer lib.Release(uintptr(raw))
			calls := 0
			n, err := webAttachmentFocus(t.Context(), 0, [4]string{"text field", tt.subrole, "", tt.role}, func(string) (uintptr, error) {
				calls++
				v := uintptr(raw)
				if tt.wrongType {
					v = uintptr(corefoundation.KCFBooleanTrue)
				}
				lib.Retain(v)
				return v, nil
			}, lib)
			if n != nil || !errors.Is(err, tt.want) || calls != tt.reads {
				t.Fatalf("node=%v err=%v reads=%d", n, err, calls)
			}
		})
	}
}
