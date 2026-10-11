package computeruse

// ValueType records whether a captured AXValue was observed and present. A zero
// value is unqualified legacy metadata. Observed absence has Known true and
// Present false; a present value's type name may be empty.
type ValueType struct {
	Name    string `json:"name,omitempty"`
	Known   bool   `json:"known"`
	Present bool   `json:"present"`
}
