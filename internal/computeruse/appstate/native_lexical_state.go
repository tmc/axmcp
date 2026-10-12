package appstate

import (
	"context"
	"slices"

	"github.com/tmc/axmcp/internal/appshotlex"
)

// nativeCopyLexicalState admits current lexical state alongside its row. The
// caller has admitted row strings into size; matching scalar storage is shared.
// Nil state belongs to generic fixtures, not a qualified native render profile.
func nativeCopyLexicalState(ctx context.Context, n nativeItem, b *nativeStage0Budget, size *nativeTreeSize, copyData bool) (out *appshotlex.NativeState, err error) {
	if ctx == nil {
		return nil, ErrContextTreeUnavailable
	}
	defer func() {
		if e := ctx.Err(); e != nil {
			out, err = nil, e
		}
	}()
	if err = ctx.Err(); err != nil || n.lexical == nil {
		return nil, err
	}
	if b == nil || !b.valid() || size == nil {
		return nil, ErrCaptureResourceLimit
	}
	s := n.lexical
	if err = appshotlex.ValidateState(*s); err != nil {
		return nil, ErrContextTreeUnavailable
	}
	if len(s.SecondaryActions) > b.limits.maxNodes || len(s.SecondaryActions) > b.limits.maxTemporaryNodes {
		return nil, ErrCaptureResourceLimit
	}
	if err = b.spend(ctx, 1); err != nil {
		return nil, err
	}
	if s.Selected != n.selected || s.Selectable != n.selectable || s.Disclosing != n.disclosing || s.ValueSettable != n.valueSettable {
		return nil, ErrContextTreeUnavailable
	}
	kind, e := nativeLexicalRoleKind(ctx, n.row.Role, b)
	if e != nil {
		return nil, e
	}
	group, e := nativeLexicalTextEqual(ctx, n.row.Role, "AXGroup", b)
	if e != nil {
		return nil, e
	}
	static, e := nativeLexicalTextEqual(ctx, n.row.Role, "AXStaticText", b)
	if e != nil {
		return nil, e
	}
	if s.Kind != kind || s.Group != group || s.StaticText != static {
		return nil, ErrContextTreeUnavailable
	}
	for _, field := range []struct {
		text     appshotlex.Text
		row      string
		optional *nativeOptionalString
		coherent bool
	}{
		{s.RoleDescription, n.row.RoleDescription, nil, false},
		{s.Title, n.row.Title, &n.title, true},
		{s.Description, n.row.Description, &n.description, true},
		{s.Help, n.row.Help, nil, false},
		{s.Value, n.row.Value, &n.value, true},
		{s.ValueDescription, n.row.ValueDescription, nil, false},
		{s.Placeholder, n.row.Placeholder, nil, true},
		{s.Identifier, n.row.Identifier, nil, false},
		{s.ValueType, n.row.ValueType.Name, nil, false},
	} {
		if field.optional != nil && field.text.Present != field.optional.present {
			return nil, ErrContextTreeUnavailable
		}
		equal, e := nativeLexicalTextEqual(ctx, field.text.Value, field.row, b)
		if e != nil {
			return nil, e
		}
		if field.coherent && !equal {
			return nil, ErrContextTreeUnavailable
		}
		if !equal {
			if e = nativeCountStrings(ctx, []string{field.text.Value}, b, size); e != nil {
				return nil, e
			}
		}
	}
	// Completed detail is distinct from the original absolute URL metadata.
	if err = nativeCountStrings(ctx, []string{s.URLDetail.Value}, b, size); err != nil {
		return nil, err
	}
	if err = nativeCountStrings(ctx, s.SecondaryActions, b, size); err != nil {
		return nil, err
	}
	if !copyData {
		return n.lexical, nil
	}
	if err = b.reserve(ctx, &b.temporaryNodes, 1, b.limits.maxTemporaryNodes); err != nil {
		return nil, err
	}
	if err = b.reserve(ctx, &b.temporaryNodes, len(s.SecondaryActions), b.limits.maxTemporaryNodes); err != nil {
		return nil, err
	}
	out = new(appshotlex.NativeState)
	*out = *s
	out.SecondaryActions = slices.Clone(s.SecondaryActions)
	return out, nil
}

// Even equal/shared or different-length operands fund both conservative scans.
func nativeLexicalTextEqual(ctx context.Context, a, b string, budget *nativeStage0Budget) (bool, error) {
	if len(a) > budget.limits.maxTextBytes || len(b) > budget.limits.maxTextBytes {
		return false, ErrCaptureResourceLimit
	}
	if err := budget.spend(ctx, len(a)); err != nil {
		return false, err
	}
	if err := budget.spend(ctx, len(b)); err != nil {
		return false, err
	}
	return a == b, nil
}

func nativeLexicalRoleKind(ctx context.Context, role string, b *nativeStage0Budget) (uint8, error) {
	for i, name := range [...]string{"AXButton", "AXCheckBox", "AXMenu", "AXMenuBar", "AXMenuBarItem", "AXMenuButton", "AXMenuItem", "AXRadioGroup", "AXRow", "AXGenericElement"} {
		equal, err := nativeLexicalTextEqual(ctx, role, name, b)
		if err != nil {
			return 0, err
		}
		if equal {
			return uint8(i), nil
		}
	}
	return 10, nil
}

func nativeSetTitle(n *nativeItem, v nativeOptionalString) {
	n.title, n.row.Title = v, v.text
	if n.lexical != nil {
		n.lexical.Title = appshotlex.Text{Value: v.text, Present: v.present}
	}
}

func nativeSetDescription(n *nativeItem, v nativeOptionalString) {
	n.description, n.row.Description = v, v.text
	if n.lexical != nil {
		n.lexical.Description = appshotlex.Text{Value: v.text, Present: v.present}
	}
}

func nativeSetValue(n *nativeItem, v nativeOptionalString) {
	n.value, n.row.Value = v, v.text
	if n.lexical != nil {
		n.lexical.Value = appshotlex.Text{Value: v.text, Present: v.present}
	}
}
