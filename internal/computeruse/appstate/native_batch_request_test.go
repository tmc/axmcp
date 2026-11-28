package appstate

import (
	"errors"
	"reflect"
	"testing"
)

func TestNativeBatchRequestMembership(t *testing.T) {
	ctx, a, _ := batchAcquireFixture(t)
	for _, tt := range []struct {
		name    string
		p       []string
		special bool
		want    []string
	}{
		{"all", append(append([]string(nil), nativeBatchOrdinaryKeys[:]...), append([]string{"AXDOMClassList"}, nativeBatchExtraKeys[:]...)...), true, append(append([]string(nil), nativeBatchOrdinaryKeys[:]...), append([]string{"AXDOMClassList"}, nativeBatchExtraKeys[:]...)...)},
		{"independent extras", []string{"AXSelectedChildren", "AXVisibleRows", "AXSelectedCells"}, false, []string{"AXVisibleRows", "AXSelectedCells", "AXSelectedChildren"}},
		{"ordinary only", []string{"AXTitle", "AXChildren", "AXDOMClassList"}, false, []string{"AXTitle"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, e := a.selectRequest(ctx, tt.p, tt.special)
			if e != nil || !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("%v %v", got, e)
			}
		})
	}
	if _, e := a.selectRequest(ctx, []string{"AXTitle", "AXTitle"}, false); !errors.Is(e, ErrContextTreeUnavailable) {
		t.Fatal(e)
	}
}
func TestNativeBatchRequestPrivacy(t *testing.T) {
	for _, tt := range []struct {
		role, subrole, key string
		allowed            bool
	}{
		{"AXSecureTextField", "", "AXValue", false}, {"AXTextField", "AXSecureTextField", "AXValue", false},
		{"AXTextArea", "", "AXValue", false}, {"AXWebArea", "", "AXValue", false}, {"AXGroup", "", "AXValue", false},
		{"AXTextField", "", "AXValue", true}, {"AXLink", "", "AXURL", true}, {"AXButton", "", "AXURL", false},
		{"AXTextArea", "AXSecureTextField", "AXHelp", false},
		{"AXTextArea", "AXSecureTextField", "AXValueDescription", false},
		{"AXTextArea", "AXSecureTextField", "AXPlaceholderValue", false},
		{"AXGroup", "AXSecureTextField", "AXHelp", false},
		{"AXGroup", "AXSecureTextField", "AXValueDescription", false},
		{"AXGroup", "AXSecureTextField", "AXPlaceholderValue", false},
		{"AXSecureTextField", "", "AXHelp", true},
		{"AXSecureTextField", "", "AXValueDescription", true},
		{"AXSecureTextField", "", "AXPlaceholderValue", true},
		{"AXTextField", "AXSecureTextField", "AXHelp", true},
		{"AXTextField", "AXSecureTextField", "AXValueDescription", true},
		{"AXTextField", "AXSecureTextField", "AXPlaceholderValue", true},
		{"AXGroup", "", "AXHelp", true},
	} {
		t.Run(tt.role+tt.subrole+tt.key, func(t *testing.T) {
			ctx, a, origin := batchAcquireFixture(t)
			role, e := a.key(ctx, tt.role)
			if e != nil {
				t.Fatal(e)
			}
			defer a.cf.release(role)
			sub, e := a.key(ctx, tt.subrole)
			if e != nil {
				t.Fatal(e)
			}
			defer a.cf.release(sub)
			copies := 0
			a.ax.value = func(_ uintptr, key uintptr, out *uintptr) int32 {
				text, e := a.stringValue(ctx, key)
				if e != nil {
					t.Fatal(e)
				}
				var raw uintptr
				switch text.text {
				case "AXRole":
					raw = role
				case "AXSubrole":
					raw = sub
				default:
					t.Fatal("forbidden value copy")
				}
				copies++
				a.lease.f.retain(raw)
				*out = raw
				return 0
			}
			ref, e := a.lease.receiver(ctx, origin)
			if e != nil {
				t.Fatal(e)
			}
			_, err := a.privacy(ctx, ref, []string{tt.key})
			if (err == nil) != tt.allowed || copies != 2 {
				t.Fatalf("%v copies=%d", err, copies)
			}
		})
	}
}

func TestNativeBatchRequestSpecialGate(t *testing.T) {
	for _, name := range []string{"match", "mismatch", "PID error", "nil app", "nil bundle", "unsupported"} {
		t.Run(name, func(t *testing.T) {
			ctx, a, origin := batchAcquireFixture(t)
			bundle := "com.kishanbagaria.jack"
			if name == "mismatch" {
				bundle = "other"
			}
			raw, e := a.key(ctx, bundle)
			if e != nil {
				t.Fatal(e)
			}
			defer a.cf.release(raw)
			f := *a.adapter.functions
			a.adapter.functions = &f
			pidCalls, appCalls := 0, 0
			a.ax.pid = func(_ uintptr, pid *int32) int32 {
				pidCalls++
				*pid = 99
				if name == "PID error" {
					return -25204
				}
				return 0
			}
			f.pidObject = func(uintptr, uintptr, int32) uintptr {
				appCalls++
				if name == "nil app" {
					return 0
				}
				return 100
			}
			f.object = func(uintptr, uintptr) uintptr {
				if name == "nil bundle" {
					return 0
				}
				return raw
			}
			p := []string{"AXDOMClassList"}
			if name == "unsupported" {
				p = nil
			}
			ref, e := a.lease.receiver(ctx, origin)
			if e != nil {
				t.Fatal(e)
			}
			got, e := a.special(ctx, ref, p)
			if e != nil || got != (name == "match") {
				t.Fatalf("%v %v", got, e)
			}
			if name == "unsupported" && pidCalls != 0 || name == "PID error" && appCalls != 0 {
				t.Fatal("special failure crossed gate")
			}
		})
	}
}
