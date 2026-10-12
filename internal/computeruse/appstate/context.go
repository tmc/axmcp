package appstate

import (
	"context"
	"errors"
	"fmt"
	"math"

	"github.com/tmc/apple/coregraphics"
	"github.com/tmc/apple/x/axuiautomation"
	"github.com/tmc/axmcp/internal/computeruse"
)

// ContextNode contains capture-local data and a secure-plaintext omission marker.
type ContextNode struct {
	computeruse.ElementNode
	Subrole                string
	SecureValue            bool
	FloatValue             bool
	ValueType              computeruse.ValueType
	Focused                bool
	SelectedText           string
	WebFocus               *ContextNode
	WebDocument            bool
	RoleDescription        string
	RoleDescriptionPresent bool
	URL                    string
	Help                   string
	Placeholder            string
	ValueDescription       string
	scalarObservation      contextScalarObservation
	titleObservation       contextOptionalPayload
	descriptionObservation contextOptionalPayload
}

// ContextCapture owns no accessibility handles or action-session authority.
type ContextCapture struct {
	Window computeruse.WindowInfo
	// Title is capture-only optional title evidence; nil means it was not supplied.
	Title *ContextTitle
	Nodes []ContextNode
	// Presentation is supplied only after native transformation and rendering.
	Presentation     *ContextPresentation
	PNG              []byte
	Screenshot       *computeruse.ScreenshotInfo
	ImageUnavailable bool
}

var ErrContextTargetChanged = errors.New("context target changed")
var ErrContextWindowNotFound = errors.New("context window not found")
var ErrContextImageUnavailable = errors.New("context image unavailable")
var ErrContextTreeUnavailable = errors.New("context tree unavailable")

// CaptureContextWindow captures an exact retained window, or resolves a window
// once by ID (zero means focused). It never launches or activates an application.
// info is the caller-resolved application identity, not an authorization grant.
// expected remains owned by the caller. All internally obtained handles are released.
func CaptureContextWindow(ctx context.Context, info computeruse.AppInfo, windowID uint32, expected *axuiautomation.Element, maxNodes int, imageMode string) (ContextCapture, error) {
	var out ContextCapture
	if info.PID <= 0 || info.PID > math.MaxInt32 || maxNodes < 1 {
		return out, fmt.Errorf("invalid context capture options")
	}
	pid := int32(info.PID)
	app := axuiautomation.NewApplicationFromPID(pid)
	if app == nil {
		return out, ErrContextWindowNotFound
	}
	defer app.Close()
	if err := boundAXTimeout(ctx, app.Root()); err != nil {
		return out, err
	}
	if expected == nil && windowID == 0 {
		focused := app.FocusedElement()
		for depth := 0; focused != nil && depth < 64; depth++ {
			if err := boundAXCalls(ctx, focused, 2); err != nil {
				focused.Release()
				return out, err
			}
			if focused.Role() == "AXWindow" {
				expected = focused
				defer focused.Release()
				focused = nil
				break
			}
			parent := focused.Parent()
			focused.Release()
			focused = parent
		}
		if focused != nil {
			focused.Release()
		}
		if expected == nil {
			return out, ErrContextWindowNotFound
		}
	}

	windows := app.WindowList()
	defer releaseContextElements(windows)
	index := -1
	var err error
	if expected != nil {
		index, err = matchingWindowIndex(windows, expected)
	} else {
		ids := make([]uint32, len(windows))
		for i, w := range windows {
			if w != nil {
				if err := boundAXTimeout(ctx, w); err != nil {
					return out, err
				}
				ids[i] = w.WindowID()
			}
		}
		index, err = exactWindowIndex(ids, windowID)
	}
	if err != nil {
		if expected != nil {
			return out, errors.Join(ErrContextTargetChanged, err)
		}
		return out, errors.Join(ErrContextWindowNotFound, err)
	}
	window := windows[index]
	before, err := windowCaptureGeometry(ctx, window)
	if err != nil {
		return out, err
	}
	if before.window == 0 {
		return out, ErrContextWindowNotFound
	}
	if err := boundAXTimeout(ctx, window); err != nil {
		return out, err
	}
	title, err := contextTitleRead(ctx, window.Ref(), before.window, pid, info.BundleID)
	if err != nil {
		return out, err
	}
	out.Title = &title
	out.Window = computeruse.WindowInfo{WindowID: before.window, Title: title.Text, X: int(math.Round(before.rect.X)), Y: int(math.Round(before.rect.Y)), Width: int(math.Round(before.rect.Width)), Height: int(math.Round(before.rect.Height))}
	if imageMode != "omit" {
		if !coregraphics.CGPreflightScreenCaptureAccess() {
			err = ErrContextImageUnavailable
		} else {
			out.PNG, out.Screenshot, err = captureWindow(ctx, window)
		}
		if err != nil {
			if ctx.Err() != nil {
				return ContextCapture{}, ctx.Err()
			}
			if imageMode == "required" || errors.Is(err, ErrCaptureUnstable) || errors.Is(err, ErrCaptureResourceLimit) {
				return ContextCapture{}, errors.Join(ErrContextImageUnavailable, err)
			}
			out.ImageUnavailable = true
		}
	}
	if out.Screenshot != nil {
		out.Window.ScreenshotWidth = out.Screenshot.Width
		out.Window.ScreenshotHeight = out.Screenshot.Height
		if err := checkCaptureGeometry(out.Screenshot, before); err != nil {
			return ContextCapture{}, errors.Join(ErrContextTargetChanged, err)
		}
	}
	if err := boundAXCalls(ctx, app.Root(), 1); err != nil {
		return ContextCapture{}, err
	}
	focused := app.FocusedElement()
	if focused != nil {
		defer focused.Release()
	}
	identities, err := newContextIdentities(maxNodes + 1)
	if err != nil {
		return ContextCapture{}, err
	}
	defer identities.close()
	lib := identities.lib
	var walk func(*axuiautomation.Element, int, int, computeruse.CaptureRect) error
	walk = func(el *axuiautomation.Element, parent, depth int, viewport computeruse.CaptureRect) error {
		if depth > 128 {
			return ErrCaptureResourceLimit
		}
		if len(out.Nodes) > maxNodes {
			return nil
		}
		if el == nil {
			return ErrContextTreeUnavailable
		}
		hash, seen, err := identities.lookup(ctx, el.Ref())
		if err != nil || seen {
			return err
		}
		// Reserve one additional attribute call for a date value's components.
		if err := boundAXCalls(ctx, el, 17); err != nil {
			return err
		}
		if el.BoolAttribute("AXHidden") {
			return nil
		}
		role, subrole := el.Role(), el.Subrole()
		frame := el.Frame()
		if depth > 0 && !contextIntersects(viewport, computeruse.CaptureRect{X: frame.Origin.X, Y: frame.Origin.Y, Width: frame.Size.Width, Height: frame.Size.Height}) {
			return nil
		}
		if role == "AXScrollArea" {
			r := computeruse.CaptureRect{X: frame.Origin.X, Y: frame.Origin.Y, Width: frame.Size.Width, Height: frame.Size.Height}
			x, y := math.Max(viewport.X, r.X), math.Max(viewport.Y, r.Y)
			viewport = computeruse.CaptureRect{X: x, Y: y, Width: math.Min(viewport.X+viewport.Width, r.X+r.Width) - x, Height: math.Min(viewport.Y+viewport.Height, r.Y+r.Height) - y}
		}
		if role == "" {
			return ErrContextTreeUnavailable
		}
		if err := identities.admit(ctx, el.Ref(), hash); err != nil {
			return err
		}
		var scalar contextScalar
		var valueErr error
		value, secure := contextValue(role, subrole, func() string {
			if role == "AXWebArea" {
				return ""
			}
			scalar, valueErr = captureContextValue(ctx, el.Ref(), role, subrole, lib)
			return scalar.text
		})
		if valueErr != nil {
			return valueErr
		}
		secureField := secure && contextSecureTextField(role, subrole)
		if secureField {
			value = contextElementSecureMask(el)
		}
		focusedNode := len(out.Nodes) < maxNodes && focused != nil && lib != nil && lib.Equal(el.Ref(), focused.Ref())
		var selectionErr error
		selectedText := contextSelectedText(role, secure, focusedNode, func() string {
			read := func(name string) (uintptr, error) { return selectionAttribute(ctx, el.Ref(), name, 0, lib) }
			parameter := func(name string, marker uintptr) (uintptr, error) {
				return selectionAttribute(ctx, el.Ref(), name, marker, lib)
			}
			text, err := selectionText(ctx, read, parameter, lib)
			selectionErr = err
			return text
		})
		if selectionErr != nil {
			return selectionErr
		}
		webDocument := false
		var webFocus *ContextNode
		if !secure && role == "AXWebArea" {
			var err error
			value, selectedText, webFocus, webDocument, err = webElementText(ctx, el)
			if err != nil {
				return err
			}
			if !webDocument {
				value = visibleElementText(ctx, el)
			}
		}
		// Visible-range reads set their own per-call timeout. Restore a shared
		// budget for the remaining attributes and child-list requests.
		if err := boundAXCalls(ctx, el, 12); err != nil {
			return err
		}
		roleDescription, roleDescriptionPresent, err := contextRoleDescription(ctx, el.Ref(), lib)
		if err != nil {
			return err
		}
		observation := scalar.observation
		if len(out.Nodes) >= maxNodes {
			observation = contextScalarObservation{}
		}
		titleRead, err := readContextOptionalString(ctx, el.Ref(), "AXTitle", lib)
		if err != nil {
			return err
		}
		descriptionRead, err := readContextOptionalString(ctx, el.Ref(), "AXDescription", lib)
		if err != nil {
			return err
		}
		n := ContextNode{ElementNode: computeruse.ElementNode{Index: len(out.Nodes), ParentIndex: parent, Role: role, Title: titleRead.text, Description: descriptionRead.text, Identifier: el.Identifier(), Enabled: el.IsEnabled(), Settable: (!secure || secureField) && el.IsAttributeSettable("AXValue")}, Subrole: subrole, SecureValue: secure, FloatValue: scalar.floating, ValueType: scalar.valueType, scalarObservation: observation, titleObservation: titleRead.observation, descriptionObservation: descriptionRead.observation, Focused: focusedNode, SelectedText: selectedText, RoleDescription: roleDescription, RoleDescriptionPresent: roleDescriptionPresent}
		if !secure && (role == "AXWebArea" || role == "AXLink") {
			n.URL = contextElementURL(el)
		}
		if !secure || secureField {
			n.Help = contextElementString(el, "AXHelp")
			n.Placeholder = contextElementString(el, "AXPlaceholderValue")
			n.ValueDescription = contextElementString(el, "AXValueDescription")
		}
		n.WebDocument = webDocument
		n.WebFocus = webFocus
		n.Value = value
		out.Nodes = append(out.Nodes, n)
		if err := ctx.Err(); err != nil {
			return err
		}
		if len(out.Nodes) > maxNodes {
			return nil
		}
		if webDocument {
			return nil
		}
		if el.ChildCount() > 10001 {
			return ErrCaptureResourceLimit
		}
		children := el.Children()
		defer releaseContextElements(children)
		if len(children) > 10001 {
			return ErrCaptureResourceLimit
		}
		for _, child := range children {
			if child != nil && len(out.Nodes) <= maxNodes {
				if err := walk(child, n.Index, depth+1, viewport); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if err := walk(window, -1, 0, before.rect); err != nil {
		return ContextCapture{}, err
	}
	if len(out.Nodes) == 0 {
		return ContextCapture{}, ErrContextTreeUnavailable
	}
	after, err := windowCaptureGeometry(ctx, window)
	if err != nil {
		return ContextCapture{}, err
	}
	if !before.equal(after) {
		return ContextCapture{}, ErrContextTargetChanged
	}
	if err := boundAXTimeout(ctx, app.Root()); err != nil {
		return ContextCapture{}, err
	}
	current := app.WindowList()
	_, err = matchingWindowIndex(current, window)
	releaseContextElements(current)
	if err != nil {
		return ContextCapture{}, errors.Join(ErrContextTargetChanged, err)
	}
	if err := boundAXTimeout(ctx, window); err != nil {
		return ContextCapture{}, err
	}
	if !window.Exists() {
		return ContextCapture{}, ErrContextTargetChanged
	}
	if err := ctx.Err(); err != nil {
		return ContextCapture{}, err
	}
	return out, nil
}

func releaseContextElements(elements []*axuiautomation.Element) {
	for _, el := range elements {
		if el != nil {
			el.Release()
		}
	}
}

// contextValue classifies secure controls before invoking the generic value accessor.
func contextValue(role, subrole string, read func() string) (string, bool) {
	if role == "AXSecureTextField" || subrole == "AXSecureTextField" {
		return "", true
	}
	switch role {
	case "AXTextArea", "AXStaticText", "AXTextField", "AXSearchField", "AXCheckBox", "AXRadioButton", "AXSwitch", "AXSlider", "AXScrollBar", "AXSplitter", "AXValueIndicator", "AXComboBox":
		return read(), false
	}
	return "", false
}

func contextIntersects(a, b computeruse.CaptureRect) bool {
	return finiteRect(b) && b.X < a.X+a.Width && a.X < b.X+b.Width && b.Y < a.Y+a.Height && a.Y < b.Y+b.Height
}
