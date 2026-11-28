package core

import (
	"context"
	"errors"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/tmc/axmcp/internal/appshot/testfixture"

	"github.com/tmc/apple/x/axuiautomation"
	"github.com/tmc/axmcp/internal/computeruse"
	"github.com/tmc/axmcp/internal/computeruse/appstate"
)

func TestCaptureTitlePresence(t *testing.T) {
	for _, tt := range []struct {
		name  string
		title *appstate.ContextTitle
		want  string
	}{
		{"legacy", nil, `Window: "AX Raw", App: Editor.`},
		{"CG title", &appstate.ContextTitle{Text: "CG Selected", Present: true}, `Window: "CG Selected", App: Editor.`},
		{"present empty", &appstate.ContextTitle{Present: true}, `Window: "", App: Editor.`},
		{"absent", &appstate.ContextTitle{Text: "ignored"}, `Window: "Unknown", App: Editor.`},
		{"desktop", &appstate.ContextTitle{Text: "Desktop", Present: true}, `Window: "Desktop", App: Editor.`},
		{"literal", &appstate.ContextTitle{Text: "a\"\\&<>\t\nb\x00", Present: true}, "Window: \"a\"\\&amp;&lt;&gt;\t\nb�\", App: Editor."},
	} {
		t.Run(tt.name, func(t *testing.T) {
			app := computeruse.AppInfo{PID: 1, Name: "Editor", BundleID: "dev.example.editor"}
			birth := ProcessStart{Seconds: 1}
			f := captureFunctions{processStart: func(int) (ProcessStart, error) { return birth, nil }, trusted: func() bool { return true }, capture: func(_ context.Context, got computeruse.AppInfo, _ uint32, _ *axuiautomation.Element, _ int, _ string) (appstate.ContextCapture, error) {
				if got != app {
					t.Fatalf("app=%+v want=%+v", got, app)
				}
				return appstate.ContextCapture{Window: computeruse.WindowInfo{WindowID: 7, Title: "AX Raw"}, Title: tt.title, Nodes: []appstate.ContextNode{{ElementNode: computeruse.ElementNode{Role: "AXStaticText", Value: "content", ParentIndex: -1}}}}, nil
			}}
			result, err := captureWith(t.Context(), app, 7, nil, birth, Options{Image: "omit"}, nil, f)
			if err != nil {
				t.Fatal(err)
			}
			want := `<appshot app="Editor" bundle-identifier="dev.example.editor" window-title="AX Raw">` + "\n" + tt.want + "\ntext content\n</appshot>"
			if result.Context != want || result.Window.Title != "AX Raw" {
				t.Fatalf("result=%+v want=%q", result, want)
			}
			checkTitleInputs(t, result, want)
		})
	}
}

func checkTitleInputs(t *testing.T, result Result, want string) {
	t.Helper()
	tool, err := ToolResult(result)
	if err != nil {
		t.Fatal(err)
	}
	for _, fallback := range []bool{false, true} {
		if fallback {
			tool.StructuredContent = nil
		}
		inputs, err := ModelInputs(tool)
		if err != nil || len(inputs) != 1 || inputs[0].Text != want {
			t.Fatalf("fallback=%v inputs=%+v err=%v", fallback, inputs, err)
		}
	}
}

func TestBuildTitleLegacy(t *testing.T) {
	now := time.Now()
	for _, title := range []string{"", "Legacy"} {
		result, err := Build(computeruse.AppInfo{Name: "Editor"}, computeruse.WindowInfo{Title: title}, ProcessStart{}, []Node{{ElementNode: computeruse.ElementNode{Role: "AXStaticText", Value: "content", ParentIndex: -1}}}, nil, nil, Options{Image: "omit"}, now, now)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(result.Context, `Window: "`+title+`", App: Editor.`) || result.Window.Title != title {
			t.Fatalf("result=%+v", result)
		}
		checkTitleInputs(t, result, result.Context)
	}
}

func TestPreambleTitleBudget(t *testing.T) {
	now := time.Now()
	for _, tt := range []struct {
		name, raw, title string
		code             string
	}{
		{"override excessive", "raw", strings.Repeat("x", 1025), "resource_limit"},
		{"raw excessive", strings.Repeat("x", 1025), "short", "resource_limit"},
		{"escaped excessive", "raw", strings.Repeat("&", 200), "resource_limit"},
		{"fits", "raw", strings.Repeat("x", 700), ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			result, err := build(computeruse.AppInfo{}, computeruse.WindowInfo{Title: tt.raw}, ProcessStart{}, []Node{{ElementNode: computeruse.ElementNode{Role: "AXStaticText", Value: "content", ParentIndex: -1}}}, nil, nil, Options{Image: "omit", MaxTextBytes: 1024}, now, now, tt.title)
			if ErrorCode(err) != tt.code {
				t.Fatalf("err=%v want=%s", err, tt.code)
			}
			if tt.code != "" && !reflect.DeepEqual(result, Result{}) {
				t.Fatal("failed build published content")
			}
		})
	}
}

func TestCaptureTitleFailureGuards(t *testing.T) {
	for _, stage := range []string{"capture cancel", "late approval"} {
		t.Run(stage, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			birth := ProcessStart{Seconds: 1}
			f := captureFunctions{processStart: func(int) (ProcessStart, error) { return birth, nil }, trusted: func() bool { return true }, capture: func(context.Context, computeruse.AppInfo, uint32, *axuiautomation.Element, int, string) (appstate.ContextCapture, error) {
				if stage == "capture cancel" {
					cancel()
				}
				return appstate.ContextCapture{Title: &appstate.ContextTitle{Text: "private title", Present: true}, Nodes: []appstate.ContextNode{{ElementNode: computeruse.ElementNode{Role: "AXWindow", ParentIndex: -1}}}}, nil
			}}
			calls := 0
			result, err := captureWith(ctx, computeruse.AppInfo{PID: 1}, 1, nil, birth, Options{Image: "omit"}, func(context.Context, computeruse.AppInfo) error {
				calls++
				if calls == 2 {
					return NewError("approval_required", errors.New("revoked"))
				}
				return nil
			}, f)
			code := "approval_required"
			if stage == "capture cancel" {
				code = "cancelled"
			}
			if ErrorCode(err) != code || !reflect.DeepEqual(result, Result{}) {
				t.Fatalf("result=%+v err=%v", result, err)
			}
		})
	}
}

func TestCaptureTitleInvalidPID(t *testing.T) {
	for _, pid := range []int{-1, 0, math.MaxInt32 + 1} {
		f := captureFunctions{processStart: func(int) (ProcessStart, error) { t.Fatal("process read for invalid PID"); return ProcessStart{}, nil }, trusted: func() bool { t.Fatal("trust read for invalid PID"); return false }, capture: func(context.Context, computeruse.AppInfo, uint32, *axuiautomation.Element, int, string) (appstate.ContextCapture, error) {
			t.Fatal("provider for invalid PID")
			return appstate.ContextCapture{}, nil
		}}
		result, err := captureWith(t.Context(), computeruse.AppInfo{PID: pid}, 1, nil, ProcessStart{}, Options{Image: "omit"}, func(context.Context, computeruse.AppInfo) error { t.Fatal("access for invalid PID"); return nil }, f)
		if ErrorCode(err) != "invalid_argument" || !reflect.DeepEqual(result, Result{}) {
			t.Fatalf("PID=%d result=%+v err=%v", pid, result, err)
		}
	}
}

func TestCaptureTitleCopiedBeforeResize(t *testing.T) {
	birth := ProcessStart{Seconds: 1}
	title := &appstate.ContextTitle{Text: "selected title", Present: true}
	pixels, metadata := testfixture.PNG(t)
	f := captureFunctions{processStart: func(int) (ProcessStart, error) { return birth, nil }, trusted: func() bool { return true }, screenTrusted: func() bool { return true }, capture: func(context.Context, computeruse.AppInfo, uint32, *axuiautomation.Element, int, string) (appstate.ContextCapture, error) {
		return appstate.ContextCapture{Title: title, Window: computeruse.WindowInfo{WindowID: 7, Title: "raw title", Width: 1, Height: 1}, Nodes: []appstate.ContextNode{{ElementNode: computeruse.ElementNode{Role: "AXWindow", ParentIndex: -1}}}, PNG: pixels, Screenshot: metadata}, nil
	}, resize: func(ctx context.Context, data []byte, info *computeruse.ScreenshotInfo) ([]byte, *computeruse.ScreenshotInfo, error) {
		title.Text = "changed during resize"
		title.Present = false
		return captureResizeIdentity(ctx, data, info)
	}}
	result, err := captureWith(t.Context(), computeruse.AppInfo{PID: 1, Name: "Editor"}, 7, nil, birth, Options{Image: "required"}, nil, f)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(result.Context, `Window: "selected title", App: Editor.`) || result.Window.Title != "raw title" {
		t.Fatalf("result=%+v", result)
	}
}
