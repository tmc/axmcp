package appstate

import (
	"context"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/tmc/apple/corefoundation"
	"github.com/tmc/apple/x/axuiautomation"
	"github.com/tmc/axmcp/internal/purego/cfhandle"
)

var webRangeType func() uintptr
var webElementType func() uintptr

func init() {
	h, err := purego.Dlopen("/System/Library/Frameworks/ApplicationServices.framework/ApplicationServices", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
	if err != nil {
		return
	}
	for _, b := range []struct {
		name string
		fn   any
	}{{"AXTextMarkerRangeGetTypeID", &webRangeType}, {"AXUIElementGetTypeID", &webElementType}} {
		if s, err := purego.Dlsym(h, b.name); err == nil {
			purego.RegisterFunc(b.fn, s)
		}
	}
}

type webRun struct {
	start, end                      int // UTF-16 offsets
	bold, italic, underline, strike bool
	link, attachment                string
}

// renderWebText transforms the styles observed in the controlled native oracle.
// Unsupported styles remain plain text. Invalid run boundaries fail closed.
func renderWebText(text string, runs []webRun) (string, error) {
	if len(text) > 65536 || len(runs) > 16384 {
		return "", ErrCaptureResourceLimit
	}
	if !utf8.ValidString(text) {
		return "", ErrContextTreeUnavailable
	}
	offsets := []int{0}
	for i, r := range text {
		if utf16.RuneLen(r) == 2 {
			offsets = append(offsets, -1)
		}
		offsets = append(offsets, i+utf8.RuneLen(r))
	}
	if len(offsets)-1 > 16384 {
		return "", ErrCaptureResourceLimit
	}
	var b strings.Builder
	end := 0
	for _, r := range runs {
		if r.start != end || r.end <= r.start || r.end >= len(offsets) || offsets[r.start] < 0 || offsets[r.end] < 0 {
			return "", ErrContextTreeUnavailable
		}
		part := text[offsets[r.start]:offsets[r.end]]
		if r.attachment != "" {
			if part != "\ufffc" {
				return "", ErrContextTreeUnavailable
			}
			part = r.attachment
		}
		if r.link != "" {
			part = "[" + part + "](" + webURL(r.link) + ")"
		}
		tail := ""
		if r.bold && !r.underline && strings.HasSuffix(part, "\n") {
			part = strings.TrimSuffix(part, "\n")
			tail = "\n"
		}
		// Native style tokens close in the same order as they open.
		open, close := "", ""
		for _, style := range []struct {
			enabled     bool
			open, close string
		}{{r.bold, "**", "**"}, {r.italic, "*", "*"}, {r.underline, "<u>", "</u>"}, {r.strike, "~~", "~~"}} {
			if style.enabled {
				open += style.open
				close += style.close
			}
		}
		part = open + part + close + tail
		if len(part) > 65536-b.Len() {
			return "", ErrCaptureResourceLimit
		}
		b.WriteString(part)
		end = r.end
	}
	if end != len(offsets)-1 {
		return "", ErrContextTreeUnavailable
	}
	return b.String(), nil
}

// webElementText reads a bounded attributed document, never aggregate AXValue.
// An unsupported provider returns ok=false so ordinary visible nodes can remain.
func webElementText(ctx context.Context, el *axuiautomation.Element) (text, selection string, focus *ContextNode, ok bool, err error) {
	if copyParameterizedAttribute == nil || contextCFTypeID == nil || webRangeType == nil || webElementType == nil {
		return "", "", nil, false, nil
	}
	lib, err := cfhandle.Open()
	if err != nil {
		return "", "", nil, false, err
	}
	parameter := func(name string, input uintptr) (uintptr, error) {
		if err := boundAXTimeout(ctx, el); err != nil {
			return 0, err
		}
		key := corefoundation.CFStringCreateWithCString(0, name, corefoundation.CFStringEncoding(corefoundation.KCFStringEncodingUTF8))
		defer lib.Release(uintptr(key))
		var v uintptr
		if copyParameterizedAttribute(el.Ref(), uintptr(key), input, &v) != 0 {
			lib.Release(v)
			return 0, nil
		}
		return v, nil
	}
	marker, err := parameter("AXTextMarkerRangeForUIElement", el.Ref())
	if err != nil {
		return "", "", nil, false, err
	}
	defer lib.Release(marker)
	if marker == 0 || contextCFTypeID(marker) != webRangeType() {
		return "", "", nil, false, nil
	}
	count, err := parameter("AXLengthForTextMarkerRange", marker)
	if err != nil {
		return "", "", nil, false, err
	}
	defer lib.Release(count)
	length, valid := webDocumentLength(count)
	if !valid {
		return "", "", nil, false, ErrCaptureResourceLimit
	}
	value, err := parameter("AXAttributedStringForTextMarkerRange", marker)
	if err != nil {
		return "", "", nil, false, err
	}
	defer lib.Release(value)
	if value == 0 || contextCFTypeID(value) != uintptr(corefoundation.CFAttributedStringGetTypeID()) {
		return "", "", nil, false, nil
	}
	attributed := corefoundation.CFAttributedStringRef(value)
	actualLength := corefoundation.CFAttributedStringGetLength(attributed)
	if actualLength < 0 || actualLength > 16384 {
		return "", "", nil, false, ErrCaptureResourceLimit
	}
	if actualLength != length {
		return "", "", nil, false, ErrContextTreeUnavailable
	}
	text = contextStringValue(uintptr(corefoundation.CFAttributedStringGetString(attributed)))
	if length > 0 && text == "" {
		return "", "", nil, false, ErrContextTreeUnavailable
	}
	var runs []webRun
	metadataBytes := 0
	for i := 0; i < int(length); {
		if err := ctx.Err(); err != nil {
			return "", "", nil, false, err
		}
		var span corefoundation.CFRange
		attrs := corefoundation.CFAttributedStringGetAttributes(attributed, i, &span)
		if span.Location != i || span.Length <= 0 || span.Length > int(length)-i || attrs == 0 || contextCFTypeID(uintptr(attrs)) != uintptr(corefoundation.CFDictionaryGetTypeID()) {
			return "", "", nil, false, ErrContextTreeUnavailable
		}
		get := func(dict corefoundation.CFDictionaryRef, name string) uintptr {
			key := corefoundation.CFStringCreateWithCString(0, name, corefoundation.CFStringEncoding(corefoundation.KCFStringEncodingUTF8))
			defer lib.Release(uintptr(key))
			return uintptr(corefoundation.CFDictionaryGetValue(dict, cfPointer(uintptr(key))))
		}
		truth := func(v uintptr) bool {
			return v != 0 && contextCFTypeID(v) == uintptr(corefoundation.CFBooleanGetTypeID()) && corefoundation.CFBooleanGetValue(corefoundation.CFBooleanRef(v))
		}
		r := webRun{start: i, end: i + span.Length, underline: truth(get(attrs, "AXUnderline")), strike: truth(get(attrs, "AXStrikethrough"))}
		font := get(attrs, "AXFont")
		if font != 0 && contextCFTypeID(font) == uintptr(corefoundation.CFDictionaryGetTypeID()) {
			r.bold = truth(get(corefoundation.CFDictionaryRef(font), "AXFontBold"))
			r.italic = truth(get(corefoundation.CFDictionaryRef(font), "AXFontItalic"))
		}
		for _, name := range []string{"AXLink", "AXAttachment"} {
			ref := get(attrs, name)
			if ref == 0 {
				continue
			}
			if contextCFTypeID(ref) != webElementType() {
				return "", "", nil, false, ErrContextTreeUnavailable
			}
			if err := webReferenceWithin(ctx, ref, el.Ref(), lib); err != nil {
				return "", "", nil, false, err
			}
			read := func(key string) (uintptr, error) { return webAttribute(ctx, ref, key, lib) }
			if name == "AXLink" {
				v, e := read("AXURL")
				if e != nil {
					return "", "", nil, false, e
				}
				r.link = contextURLValue(v)
				lib.Release(v)
			} else {
				var fields [4]string
				for j, key := range []string{"AXRoleDescription", "AXSubrole", "AXDescription", "AXRole"} {
					v, e := read(key)
					if e != nil {
						return "", "", nil, false, e
					}
					fields[j] = contextStringValue(v)
					lib.Release(v)
				}
				role := fields[0]
				if fields[1] == "AXSecureTextField" {
					role = "secure text field"
				}
				if role == "" {
					return "", "", nil, false, ErrContextTreeUnavailable
				}
				r.attachment = "[" + role
				if fields[2] != "" {
					r.attachment += ": " + fields[2]
				}
				r.attachment += "]"
				selected, focused, e := webAttachmentSelection(ctx, fields[3], fields[1], func(name string) (uintptr, error) { return selectionAttribute(ctx, ref, name, 0, lib) }, func(name string, marker uintptr) (uintptr, error) {
					return selectionAttribute(ctx, ref, name, marker, lib)
				}, lib)
				if e != nil {
					return "", "", nil, false, e
				}
				if focused && selected == "" && fields[3] == "AXTextField" {
					if focus != nil {
						return "", "", nil, false, ErrContextTreeUnavailable
					}
					focus, e = webAttachmentFocus(ctx, ref, fields, read, lib)
					if e != nil {
						return "", "", nil, false, e
					}
					metadataBytes += len(focus.Title) + len(focus.Description) + len(focus.RoleDescription) + len(focus.Value) + len(focus.Help) + len(focus.Placeholder) + len(focus.ValueDescription)
				}
				if selected != "" {
					if selection != "" && selection != selected {
						return "", "", nil, false, ErrContextTreeUnavailable
					}
					selection = selected
				}
			}
		}
		metadataBytes += len(r.link) + len(r.attachment)
		if metadataBytes+len(selection) > 65536 {
			return "", "", nil, false, ErrCaptureResourceLimit
		}
		runs = append(runs, r)
		i = r.end
	}
	text, err = renderWebText(text, runs)
	if err != nil {
		return "", "", nil, false, err
	}
	return text, selection, focus, true, ctx.Err()
}

func webBoundReference(ctx context.Context, ref uintptr) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	timeout := float32(axTimeout)
	if deadline, ok := ctx.Deadline(); ok {
		left := time.Until(deadline).Seconds()
		if left <= 0 {
			return context.DeadlineExceeded
		}
		if left < float64(timeout) {
			timeout = float32(left)
		}
	}
	if axSetMessagingTimeout == nil || axSetMessagingTimeout(ref, timeout) != 0 {
		return ErrContextTreeUnavailable
	}
	return nil
}

func webAttribute(ctx context.Context, ref uintptr, name string, lib *cfhandle.Library) (uintptr, error) {
	if err := webBoundReference(ctx, ref); err != nil {
		return 0, err
	}
	key := corefoundation.CFStringCreateWithCString(0, name, corefoundation.CFStringEncoding(corefoundation.KCFStringEncodingUTF8))
	defer lib.Release(uintptr(key))
	var value uintptr
	if axuiautomation.AXUIElementCopyAttributeValue(ref, uintptr(key), &value) != 0 {
		lib.Release(value)
		return 0, ctx.Err()
	}
	if err := ctx.Err(); err != nil {
		lib.Release(value)
		return 0, err
	}
	return value, nil
}

// References must lead back to the retained document; same PID alone is insufficient.
func webReferenceWithin(ctx context.Context, ref, web uintptr, lib *cfhandle.Library) error {
	current := ref
	lib.Retain(current)
	defer func() { lib.Release(current) }()
	for depth := 0; depth < 64; depth++ {
		if lib.Equal(current, web) {
			return nil
		}
		next, err := webAttribute(ctx, current, "AXParent", lib)
		if err != nil {
			lib.Release(next)
			return err
		}
		if next == 0 || contextCFTypeID(next) != webElementType() || lib.Equal(next, current) {
			lib.Release(next)
			return ErrContextTargetChanged
		}
		lib.Release(current)
		current = next
	}
	return ErrContextTargetChanged
}

// webDocumentLength accepts only bounded integer CFNumbers.
func webDocumentLength(value uintptr) (int, bool) {
	if value == 0 || contextCFTypeID == nil || contextCFTypeID(value) != uintptr(corefoundation.CFNumberGetTypeID()) {
		return 0, false
	}
	n := corefoundation.CFNumberRef(value)
	var length int64
	if corefoundation.CFNumberIsFloatType(n) || !corefoundation.CFNumberGetValue(n, corefoundation.KCFNumberSInt64Type, unsafe.Pointer(&length)) || length < 0 || length > 16384 {
		return 0, false
	}
	return int(length), true
}

// webURL shortens the HTTP schemes observed in native web documents.
func webURL(url string) string {
	if strings.HasPrefix(url, "https://") {
		return strings.TrimPrefix(url, "https://")
	}
	return strings.TrimPrefix(url, "http://")
}

// webAttachmentSelection reads only a focused, nonsecure textual attachment.
// The caller must first validate the reference's document ancestry.
func webAttachmentSelection(ctx context.Context, role, subrole string, read func(string) (uintptr, error), parameter func(string, uintptr) (uintptr, error), lib *cfhandle.Library) (string, bool, error) {
	if role == "AXSecureTextField" || subrole == "AXSecureTextField" {
		return "", false, nil
	}
	switch role {
	case "AXTextField", "AXSearchField", "AXTextArea":
	default:
		return "", false, nil
	}
	focused, err := read("AXFocused")
	defer lib.Release(focused)
	if err != nil {
		return "", false, err
	}
	if focused == 0 || contextCFTypeID(focused) != uintptr(corefoundation.CFBooleanGetTypeID()) || !corefoundation.CFBooleanGetValue(corefoundation.CFBooleanRef(focused)) {
		return "", false, nil
	}
	text, err := selectionText(ctx, read, parameter, lib)
	return text, err == nil, err
}

// webAttachmentFocus is limited to the observed nonsecure, empty-selection field.
// The caller has checked role, focus, selection, and document ancestry.
func webAttachmentFocus(ctx context.Context, ref uintptr, fields [4]string, read func(string) (uintptr, error), lib *cfhandle.Library) (*ContextNode, error) {
	if fields[3] != "AXTextField" || fields[1] == "AXSecureTextField" {
		return nil, ErrContextTreeUnavailable
	}
	n := &ContextNode{Subrole: fields[1], RoleDescription: fields[0], Focused: true}
	n.Role = fields[3]
	n.Description = fields[2]
	for _, f := range []struct {
		name string
		dst  *string
	}{
		{"AXTitle", &n.Title}, {"AXValue", &n.Value}, {"AXHelp", &n.Help},
		{"AXPlaceholderValue", &n.Placeholder}, {"AXValueDescription", &n.ValueDescription},
	} {
		v, err := read(f.name)
		if err != nil {
			lib.Release(v)
			return nil, err
		}
		if v != 0 {
			if contextCFTypeID(v) != uintptr(corefoundation.CFStringGetTypeID()) {
				lib.Release(v)
				return nil, ErrContextTreeUnavailable
			}
			length := corefoundation.CFStringGetLength(corefoundation.CFStringRef(v))
			if length < 0 || length > 16384 {
				lib.Release(v)
				return nil, ErrCaptureResourceLimit
			}
			*f.dst = contextStringValue(v)
			if length > 0 && *f.dst == "" {
				lib.Release(v)
				return nil, ErrContextTreeUnavailable
			}
		}
		lib.Release(v)
	}
	if err := webBoundReference(ctx, ref); err != nil {
		return nil, err
	}
	key := corefoundation.CFStringCreateWithCString(0, "AXValue", corefoundation.CFStringEncoding(corefoundation.KCFStringEncodingUTF8))
	defer lib.Release(uintptr(key))
	var settable bool
	if axuiautomation.AXUIElementIsAttributeSettable(ref, uintptr(key), &settable) == 0 {
		n.Settable = settable
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return n, nil
}

// cfPointer converts a Core Foundation reference to the unsafe.Pointer form
// that the generated bindings accept. The reference is not Go memory.
func cfPointer(ref uintptr) unsafe.Pointer {
	return *(*unsafe.Pointer)(unsafe.Pointer(&ref))
}
