package appshotlex

import (
	"errors"
	"strconv"
	"strings"
)

// Text distinguishes absent from present-empty constructor text.
type Text struct {
	Value   string
	Present bool
}

// Range is an optional signed closed range.
type Range struct {
	Lower, Upper int64
	Present      bool
}

// NativeState contains current constructor scalars before Unicode preparation.
type NativeState struct {
	Context, Kind                                                                            uint8
	Group, StaticText                                                                        bool
	RoleDescription                                                                          Text
	Title, Description, Help, Value, ValueDescription, Placeholder, Identifier               Text
	ValueType                                                                                Text
	Selected, Selectable, Enabled, Disclosable, Disclosing, ValueSettable, SentByCurrentUser bool
	Rows, Columns                                                                            Range
	SecondaryActions                                                                         []string
	URLDetail                                                                                Text
}

// PayloadKind identifies a source payload slot in getter order.
type PayloadKind uint8

// Payload slots follow the native getter order.
const (
	Title PayloadKind = iota
	Description
	Rows
	Columns
	URL
	Help
	Value
	Details
	Placeholder
	Identifier
	SecondaryActions
)

// PayloadFact preserves original spelling and qualified Swift comparison facts.
// FirstEqual is the earliest equal candidate index, or this candidate itself.
// SortClass is Character count below 101 or Foundation Swift LF containment.
type PayloadFact struct {
	Kind       PayloadKind
	Text       string
	FirstEqual int
	SortClass  bool
}

// NativeNode is the immutable result of qualified preparation after transforms.
type NativeNode struct {
	State                                 NativeState
	Payload                               []PayloadFact
	ValueTypeIsString, IdentifierExcluded bool
}

// ErrInvalid reports malformed scalar or prepared state.
var ErrInvalid = errors.New("invalid native lexical state")

// ValidateState checks scalar shape, not provenance or capture resource limits.
func ValidateState(s NativeState) error {
	if s.Context > 2 || s.Kind > 10 || s.Group && s.StaticText || (s.Group || s.StaticText) && s.Kind != 10 {
		return ErrInvalid
	}
	for _, t := range []Text{s.RoleDescription, s.Title, s.Description, s.Help, s.Value, s.ValueDescription, s.Placeholder, s.Identifier, s.ValueType, s.URLDetail} {
		if !t.Present && t.Value != "" {
			return ErrInvalid
		}
	}
	for _, r := range []Range{s.Rows, s.Columns} {
		if !r.Present && (r.Lower != 0 || r.Upper != 0) {
			return ErrInvalid
		}
	}
	return nil
}

// Candidates returns source-order payloads before Unicode deduplication and sort.
// excluded must be the qualified Swift Identifier prefix result.
func Candidates(s NativeState, excluded bool) ([]PayloadFact, error) {
	if err := ValidateState(s); err != nil {
		return nil, err
	}
	var out []PayloadFact
	allocate := func() {
		if out == nil {
			out = make([]PayloadFact, 0, 11)
		}
	}
	add := func(k PayloadKind, t Text) {
		if t.Present && t.Value != "" {
			allocate()
			out = append(out, PayloadFact{Kind: k, Text: t.Value, FirstEqual: len(out)})
		}
	}
	span := func(k PayloadKind, r Range) {
		if r.Present && r.Lower >= 0 && r.Lower < r.Upper {
			add(k, Text{strconv.FormatInt(r.Lower, 10) + "-" + strconv.FormatInt(r.Upper, 10), true})
		}
	}
	add(Title, s.Title)
	add(Description, s.Description)
	span(Rows, s.Rows)
	span(Columns, s.Columns)
	add(URL, s.URLDetail)
	add(Help, s.Help)
	add(Value, s.Value)
	add(Details, s.ValueDescription)
	add(Placeholder, s.Placeholder)
	if !excluded {
		add(Identifier, s.Identifier)
	}
	if len(s.SecondaryActions) > 0 {
		allocate()
		out = append(out, PayloadFact{Kind: SecondaryActions, Text: strings.Join(s.SecondaryActions, ", "), FirstEqual: len(out)})
	}
	return out, nil
}

// Validate checks prepared shape. It cannot authenticate Swift facts; capture's
// private preparer is responsible for equality, prefix and Character semantics.
func Validate(n NativeNode) error {
	c, err := Candidates(n.State, n.IdentifierExcluded)
	if err != nil {
		return err
	}
	if !n.State.ValueType.Present && n.ValueTypeIsString || len(c) != len(n.Payload) {
		return ErrInvalid
	}
	for i, p := range n.Payload {
		if p.Kind != c[i].Kind || p.Text != c[i].Text || p.FirstEqual < 0 || p.FirstEqual > i || n.Payload[p.FirstEqual].FirstEqual != p.FirstEqual {
			return ErrInvalid
		}
	}
	return nil
}

// Row renders the source lexical row before subset detail or indentation.
// Empty output means render omission; descendants are admitted independently.
func Row(n NativeNode) (string, error) {
	if err := Validate(n); err != nil {
		return "", err
	}
	s := n.State
	header := ""
	if s.RoleDescription.Present {
		switch s.Kind {
		case 4, 6, 7:
		case 8:
			header = "row"
		case 9:
			header = s.RoleDescription.Value
			if header == "" {
				header = "element"
			}
		case 10:
			header = s.RoleDescription.Value
			if s.Group {
				header = "container"
			}
		default:
			header = s.RoleDescription.Value
		}
	} else {
		switch s.Kind {
		case 4, 6, 7:
		case 3:
			header = "menu bar"
		default:
			if s.Context != 2 {
				header = "unknown"
			}
		}
	}
	var mods []string
	if s.Selectable && !s.Selected && s.Context == 0 {
		mods = append(mods, "selectable")
	}
	if s.Selected {
		mods = append(mods, "selected")
	}
	if !s.Enabled && s.Context != 2 && !s.Group && !s.StaticText {
		mods = append(mods, "disabled")
	}
	if s.Disclosable {
		if s.Disclosing {
			mods = append(mods, "expanded")
		} else {
			mods = append(mods, "collapsed")
		}
	}
	if s.ValueType.Present && s.ValueSettable {
		mods = append(mods, "settable")
		if !n.ValueTypeIsString {
			mods = append(mods, s.ValueType.Value)
		}
	}
	if s.SentByCurrentUser {
		mods = append(mods, "sent by me")
	}
	modifier := ""
	if len(mods) > 0 {
		modifier = "(" + strings.Join(mods, ", ") + ")"
	}
	var payload []PayloadFact
	for _, class := range []bool{false, true} {
		for i, p := range n.Payload {
			if p.FirstEqual == i && p.SortClass == class {
				payload = append(payload, p)
			}
		}
	}
	value := ""
	if len(payload) == 1 && payload[0].Kind != SecondaryActions {
		value = payload[0].Text
	} else {
		labels := []string{"", "Description", "Rows", "Columns", "URL", "Help", "Value", "Details", "Placeholder", "ID", "Secondary Actions"}
		var parts []string
		for _, p := range payload {
			v := p.Text
			if label := labels[p.Kind]; label != "" {
				v = label + ": " + v
			}
			parts = append(parts, v)
		}
		value = strings.Join(parts, ", ")
	}
	var parts []string
	for _, p := range []string{header, modifier, value} {
		if p != "" {
			parts = append(parts, p)
		}
	}
	return strings.Join(parts, " "), nil
}
