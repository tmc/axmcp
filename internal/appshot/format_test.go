package appshot

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/tmc/axmcp/internal/computeruse"
)

func TestFormat(t *testing.T) {
	nodes := []Node{{ElementNode: computeruse.ElementNode{Index: 0, ParentIndex: -1, Role: "AXWindow", Title: "<&\"", Value: "\xff\x01"}}, {ElementNode: computeruse.ElementNode{Index: 1, ParentIndex: 0, Role: "AXSecureTextField", Value: "never disclose"}, SecureValue: true}}
	o, _ := (Options{Image: "omit"}).Normalize()
	text, info, err := format(computeruse.AppInfo{Name: "a<&\""}, computeruse.WindowInfo{}, nil, nodes, o)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, `app="a&lt;&amp;&quot;"`) || strings.Contains(text, "never disclose") || strings.Contains(text, "\xff") || info.OmittedSecureValues != 1 {
		t.Fatalf("invalid output %q, %+v", text, info)
	}
	again, _, _ := format(computeruse.AppInfo{Name: "a<&\""}, computeruse.WindowInfo{}, nil, nodes, o)
	if text != again {
		t.Fatal("not deterministic")
	}
}
func TestBudgets(t *testing.T) {
	for _, tc := range []struct {
		name  string
		o     Options
		nodes []Node
		limit string
	}{{"nodes", Options{MaxNodes: 1}, []Node{{}, {}, {}}, "max_nodes"}, {"bytes", Options{MaxTextBytes: 1024}, []Node{{ElementNode: computeruse.ElementNode{Title: strings.Repeat("&", 1000)}}}, "max_text_bytes"}} {
		t.Run(tc.name, func(t *testing.T) {
			o, _ := tc.o.Normalize()
			s, i, e := format(computeruse.AppInfo{}, computeruse.WindowInfo{}, nil, tc.nodes, o)
			if e != nil || !i.Truncated || i.Limit != tc.limit || len(s) > o.MaxTextBytes || !strings.HasSuffix(s, "</appshot>") {
				t.Fatalf("%q %+v %v", s, i, e)
			}
		})
	}
}
func testPNG(t *testing.T) ([]byte, *computeruse.ScreenshotInfo) {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	d := b.Bytes()
	h := sha256.Sum256(d)
	return d, &computeruse.ScreenshotInfo{ImageID: fmt.Sprintf("%x", h), Width: 2, Height: 2, SourceKind: "window", TargetWindow: 7, GlobalRect: computeruse.CaptureRect{Width: 1, Height: 1}, ScaleX: 2, ScaleY: 2, Displays: []computeruse.DisplayInfo{{ID: 1, PixelWidth: 2, PixelHeight: 2, Bounds: computeruse.CaptureRect{Width: 1, Height: 1}}}}
}
func TestPNG(t *testing.T) {
	d, m := testPNG(t)
	if e := ValidatePNG(d, m); e != nil {
		t.Fatal(e)
	}
	for _, mutate := range []func(*computeruse.ScreenshotInfo){func(m *computeruse.ScreenshotInfo) { m.ImageID = "bad" }, func(m *computeruse.ScreenshotInfo) { m.Width++ }, func(m *computeruse.ScreenshotInfo) { m.ScaleX = 1 }} {
		n := *m
		mutate(&n)
		if ValidatePNG(d, &n) == nil {
			t.Fatal("accepted invalid metadata")
		}
	}
	if ValidatePNG(d[:len(d)-8], m) == nil {
		t.Fatal("accepted incomplete PNG")
	}
}
func TestPNGRejectsTrailingData(t *testing.T) {
	data, metadata := testPNG(t)
	for _, tc := range []struct {
		name string
		tail []byte
	}{
		{"byte", []byte{0}},
		{"text", []byte("private trailing marker")},
		{"second image", data},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := append(append([]byte(nil), data...), tc.tail...)
			m := *metadata
			m.ImageID = fmt.Sprintf("%x", sha256.Sum256(input))
			if err := ValidatePNG(input, &m); ErrorCode(err) != "image_unavailable" {
				t.Fatalf("trailing PNG data: %v", err)
			}
		})
	}
}

func TestPNGTrailingDataPublication(t *testing.T) {
	r := wireFixture(t)
	tool, err := ToolResult(r)
	if err != nil {
		t.Fatal(err)
	}
	r.PNG = append(r.PNG, []byte("private trailing marker")...)
	r.Image.Metadata.ImageID = fmt.Sprintf("%x", sha256.Sum256(r.PNG))
	if result, err := ToolResult(r); ErrorCode(err) != "image_unavailable" || result != nil {
		t.Fatalf("tool publication: result=%v error=%v", result, err)
	}
	data, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	tool.StructuredContent = nil
	tool.Content[0].(*mcp.TextContent).Text = string(data)
	tool.Content[2].(*mcp.ImageContent).Data = r.PNG
	if inputs, err := ModelInputs(tool); ErrorCode(err) != "image_unavailable" || inputs != nil {
		t.Fatalf("client publication: inputs=%v error=%v", inputs, err)
	}
	parent, err := os.MkdirTemp(filepath.Join(os.Getenv("HOME"), "tmp"), "appshot-png-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(parent)
	if err := Export(context.Background(), filepath.Join(parent, "capture"), r); ErrorCode(err) != "image_unavailable" {
		t.Fatalf("export publication: %v", err)
	}
	entries, err := os.ReadDir(parent)
	if err != nil || len(entries) != 0 {
		t.Fatalf("export leaked files: %v %v", entries, err)
	}
}

func TestBuildCopies(t *testing.T) {
	d, m := testPNG(t)
	r, e := Build(computeruse.AppInfo{}, computeruse.WindowInfo{WindowID: 7, Width: 1, Height: 1}, ProcessStart{}, []Node{{}}, d, m, Options{}, time.Now(), time.Now())
	if e != nil {
		t.Fatal(e)
	}
	d[0] = 0
	m.Displays[0].ID = 99
	if r.PNG[0] == 0 || r.Image.Metadata.Displays[0].ID == 99 {
		t.Fatal("mutable capture alias")
	}
	if !strings.Contains(r.Context, r.Image.Name) {
		t.Fatal("image name mismatch")
	}
}
func TestExport(t *testing.T) {
	base, e := os.MkdirTemp(filepath.Join(os.Getenv("HOME"), "tmp"), "appshot-test-")
	if e != nil {
		t.Fatal(e)
	}
	defer os.RemoveAll(base)
	dest := filepath.Join(base, "export")
	r, e := Build(computeruse.AppInfo{}, computeruse.WindowInfo{}, ProcessStart{}, []Node{{}}, nil, nil, Options{Image: "omit"}, time.Now(), time.Now())
	if e != nil {
		t.Fatal(e)
	}
	if e = Export(context.Background(), dest, r); e != nil {
		t.Fatal(e)
	}
	for _, p := range []string{dest, filepath.Join(dest, "context.txt"), filepath.Join(dest, "metadata.json")} {
		s, e := os.Stat(p)
		if e != nil {
			t.Fatal(e)
		}
		want := os.FileMode(0600)
		if s.IsDir() {
			want = 0700
		}
		if s.Mode().Perm() != want {
			t.Fatalf("%s mode %v", p, s.Mode())
		}
	}
	if Export(context.Background(), dest, r) == nil {
		t.Fatal("overwrote destination")
	}
	link := filepath.Join(base, "link")
	if e = os.Symlink(base, link); e != nil {
		t.Fatal(e)
	}
	if Export(context.Background(), filepath.Join(link, "new"), r) == nil {
		t.Fatal("followed symlink")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if Export(ctx, filepath.Join(base, "cancelled"), r) == nil {
		t.Fatal("ignored cancellation")
	}
	items, _ := os.ReadDir(base)
	for _, item := range items {
		if strings.HasPrefix(item.Name(), ".appshot-") {
			t.Fatal("staging leak")
		}
	}
}

func TestExportPublicationBoundary(t *testing.T) {
	for _, mode := range []string{"cancel", "reject", "destination appears"} {
		t.Run(mode, func(t *testing.T) {
			base, err := os.MkdirTemp(filepath.Join(os.Getenv("HOME"), "tmp"), "appshot-export-boundary-")
			if err != nil {
				t.Fatal(err)
			}
			defer os.RemoveAll(base)
			dest := filepath.Join(base, "capture")
			now := time.Now()
			r, err := Build(computeruse.AppInfo{}, computeruse.WindowInfo{}, ProcessStart{}, []Node{{}}, nil, nil, Options{Image: "omit"}, now, now)
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			checks := 0
			err = ExportChecked(ctx, dest, r, func(context.Context) error {
				checks++
				items, err := os.ReadDir(base)
				if err != nil {
					return err
				}
				if len(items) != 1 {
					t.Fatalf("expected private staging: %v", items)
				}
				if _, err := os.Stat(filepath.Join(base, items[0].Name(), "metadata.json")); err != nil {
					t.Fatalf("gate ran before preparation: %v", err)
				}
				switch mode {
				case "cancel":
					cancel()
				case "reject":
					return NewError("permission_denied", fmt.Errorf("revoked"))
				case "destination appears":
					return os.Mkdir(dest, 0700)
				}
				return nil
			})
			if err == nil || checks != 1 {
				t.Fatalf("err=%v checks=%d", err, checks)
			}
			items, err := os.ReadDir(base)
			if err != nil {
				t.Fatal(err)
			}
			want := 0
			if mode == "destination appears" {
				want = 1
				files, err := os.ReadDir(dest)
				if err != nil || len(files) != 0 {
					t.Fatalf("overwrote new destination: %v", err)
				}
			}
			if len(items) != want {
				t.Fatalf("staging leaked or unexpected destination: %v", items)
			}
		})
	}
}

func TestExportWriteFailureCleanup(t *testing.T) {
	for _, failed := range []string{"context.txt", "metadata.json", "image.png"} {
		t.Run(failed, func(t *testing.T) {
			base, err := os.MkdirTemp(filepath.Join(os.Getenv("HOME"), "tmp"), "appshot-write-failure-")
			if err != nil {
				t.Fatal(err)
			}
			defer os.RemoveAll(base)
			data, meta := testPNG(t)
			now := time.Now()
			shot, err := Build(computeruse.AppInfo{}, computeruse.WindowInfo{WindowID: 7, Width: 1, Height: 1}, ProcessStart{}, []Node{{}}, data, meta, Options{Image: "required"}, now, now)
			if err != nil {
				t.Fatal(err)
			}
			fault := errors.New("injected write failure")
			checked := false
			err = exportChecked(t.Context(), filepath.Join(base, "capture"), shot, func(context.Context) error { checked = true; return nil }, func(root *os.Root, name string, data []byte) error {
				if name != failed {
					return writeExportFile(root, name, data)
				}
				// Leave a partial file, as a failed write can, before returning.
				if err := writeExportFile(root, name, data[:len(data)/2]); err != nil {
					return err
				}
				return fault
			})
			if !errors.Is(err, fault) || checked {
				t.Fatalf("err=%v publication check=%t", err, checked)
			}
			items, err := os.ReadDir(base)
			if err != nil || len(items) != 0 {
				t.Fatalf("failure left staging or published data: %v %v", items, err)
			}
		})
	}
}

func TestConcurrentExportNoReplace(t *testing.T) {
	base, err := os.MkdirTemp(filepath.Join(os.Getenv("HOME"), "tmp"), "appshot-concurrent-export-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(base)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	const count = 8
	ready := make(chan struct{}, count)
	release := make(chan struct{})
	type outcome struct {
		id  string
		err error
	}
	results := make(chan outcome, count)
	dest := filepath.Join(base, "capture")
	for i := 0; i < count; i++ {
		now := time.Now()
		shot, err := Build(computeruse.AppInfo{Name: fmt.Sprintf("candidate-%d", i)}, computeruse.WindowInfo{}, ProcessStart{}, []Node{{}}, nil, nil, Options{Image: "omit"}, now, now)
		if err != nil {
			t.Fatal(err)
		}
		go func() {
			err := ExportChecked(ctx, dest, shot, func(ctx context.Context) error {
				ready <- struct{}{}
				select {
				case <-release:
					return nil
				case <-ctx.Done():
					return ctx.Err()
				}
			})
			results <- outcome{shot.AppshotID, err}
		}()
	}
	for i := 0; i < count; i++ {
		select {
		case <-ready:
		case <-ctx.Done():
			t.Fatal("exports did not reach publication boundary")
		}
	}
	close(release)
	winner := ""
	for i := 0; i < count; i++ {
		result := <-results
		if result.err == nil {
			if winner != "" {
				t.Fatal("multiple exporters replaced destination")
			}
			winner = result.id
		} else if !errors.Is(result.err, os.ErrExist) {
			t.Fatal(result.err)
		}
	}
	if winner == "" {
		t.Fatal("no export published")
	}
	data, err := os.ReadFile(filepath.Join(dest, "metadata.json"))
	if err != nil {
		t.Fatal(err)
	}
	var published Result
	if err := json.Unmarshal(data, &published); err != nil {
		t.Fatal(err)
	}
	if published.AppshotID != winner {
		t.Fatal("losing exporter replaced winner")
	}
	items, err := os.ReadDir(base)
	if err != nil || len(items) != 1 || items[0].Name() != "capture" {
		t.Fatalf("staging leak: %v %v", items, err)
	}
}

func TestEmptyTree(t *testing.T) {
	_, err := Build(computeruse.AppInfo{}, computeruse.WindowInfo{}, ProcessStart{}, nil, nil, nil, Options{Image: "omit"}, time.Now(), time.Now())
	if ErrorCode(err) != "tree_unavailable" {
		t.Fatalf("empty tree: %v", err)
	}
}

func TestNodeCountExcludesSentinel(t *testing.T) {
	o, _ := (Options{MaxNodes: 1}).Normalize()
	_, info, err := format(computeruse.AppInfo{}, computeruse.WindowInfo{}, nil, []Node{{}, {}}, o)
	if err != nil || info.NodeCount != 1 || !info.Truncated {
		t.Fatalf("%+v %v", info, err)
	}
}

func TestDisplayTopology(t *testing.T) {
	data, metadata := testPNG(t)
	metadata.Displays = append(metadata.Displays, metadata.Displays[0])
	if ValidatePNG(data, metadata) == nil {
		t.Fatal("accepted duplicated display identity")
	}
}

func TestForbiddenXMLRunes(t *testing.T) {
	for _, input := range []string{"\uFFFE", "\uFFFF", "\x00", "\xff"} {
		if got := normalized(input); got != "\uFFFD" {
			t.Errorf("normalized(%q) = %q", input, got)
		}
	}
	if got := normalized("a\nb\tc"); got != "a\nb\tc" {
		t.Fatalf("ordinary whitespace changed: %q", got)
	}
}

func TestExportParentReplacement(t *testing.T) {
	for _, reject := range []bool{false, true} {
		t.Run(fmt.Sprintf("reject=%t", reject), func(t *testing.T) {
			base, err := os.MkdirTemp(filepath.Join(os.Getenv("HOME"), "tmp"), "appshot-parent-replacement-")
			if err != nil {
				t.Fatal(err)
			}
			defer os.RemoveAll(base)
			parent := filepath.Join(base, "parent")
			moved := filepath.Join(base, "moved")
			other := filepath.Join(base, "other")
			for _, dir := range []string{parent, other} {
				if err := os.Mkdir(dir, 0700); err != nil {
					t.Fatal(err)
				}
			}
			now := time.Now()
			shot, err := Build(computeruse.AppInfo{}, computeruse.WindowInfo{}, ProcessStart{}, []Node{{}}, nil, nil, Options{Image: "omit"}, now, now)
			if err != nil {
				t.Fatal(err)
			}
			denied := errors.New("publication denied")
			err = ExportChecked(t.Context(), filepath.Join(parent, "capture"), shot, func(context.Context) error {
				if err := os.Rename(parent, moved); err != nil {
					return err
				}
				if err := os.Symlink(other, parent); err != nil {
					return err
				}
				if reject {
					return denied
				}
				return nil
			})
			if reject {
				if !errors.Is(err, denied) {
					t.Fatal(err)
				}
			} else if err != nil {
				t.Fatal(err)
			}
			items, err := os.ReadDir(other)
			if err != nil || len(items) != 0 {
				t.Fatalf("export followed replacement symlink: %v %v", items, err)
			}
			items, err = os.ReadDir(moved)
			want := 1
			if reject {
				want = 0
			}
			if err != nil || len(items) != want {
				t.Fatalf("pinned parent contents: %v %v", items, err)
			}
			if !reject {
				data, err := os.ReadFile(filepath.Join(moved, "capture", "context.txt"))
				if err != nil || string(data) != shot.Context {
					t.Fatalf("published attachment mismatch: %v", err)
				}
			}
		})
	}
}

func TestExportDestinationAppears(t *testing.T) {
	for _, kind := range []string{"file", "directory", "symlink"} {
		t.Run(kind, func(t *testing.T) {
			base, err := os.MkdirTemp(filepath.Join(os.Getenv("HOME"), "tmp"), "appshot-destination-")
			if err != nil {
				t.Fatal(err)
			}
			defer os.RemoveAll(base)
			dest := filepath.Join(base, "capture")
			target := filepath.Join(base, "target")
			marker := []byte("existing destination marker")
			if err := os.WriteFile(target, marker, 0600); err != nil {
				t.Fatal(err)
			}
			now := time.Now()
			shot, err := Build(computeruse.AppInfo{}, computeruse.WindowInfo{}, ProcessStart{}, []Node{{}}, nil, nil, Options{Image: "omit"}, now, now)
			if err != nil {
				t.Fatal(err)
			}
			var original os.FileInfo
			checks := 0
			err = ExportChecked(t.Context(), dest, shot, func(context.Context) error {
				checks++
				var err error
				switch kind {
				case "file":
					err = os.WriteFile(dest, marker, 0600)
				case "directory":
					err = os.Mkdir(dest, 0700)
				case "symlink":
					err = os.Symlink(target, dest)
				}
				if err != nil {
					return err
				}
				original, err = os.Lstat(dest)
				return err
			})
			if !errors.Is(err, os.ErrExist) || checks != 1 || original == nil {
				t.Fatalf("publication error=%v checks=%d", err, checks)
			}
			after, err := os.Lstat(dest)
			if err != nil || !os.SameFile(original, after) || after.Mode() != original.Mode() {
				t.Fatalf("destination replaced: %v", err)
			}
			if kind == "directory" {
				files, err := os.ReadDir(dest)
				if err != nil || len(files) != 0 {
					t.Fatalf("destination modified: %v", err)
				}
			} else {
				data, err := os.ReadFile(dest)
				if err != nil || !bytes.Equal(data, marker) {
					t.Fatalf("destination content modified: %v", err)
				}
			}
			if kind == "symlink" {
				link, err := os.Readlink(dest)
				if err != nil || link != target {
					t.Fatalf("symlink modified: %v", err)
				}
			}
			items, err := os.ReadDir(base)
			if err != nil || len(items) != 2 {
				t.Fatalf("staging leaked: %v %v", items, err)
			}
		})
	}
}

func TestFormatRoleDescription(t *testing.T) {
	for _, tc := range []struct {
		name, description, want string
		truncated               bool
	}{
		{"web area", "HTML content", `HTML content`, false},
		{"escaping", "HTML <& content", `HTML &lt;&amp; content`, false},
		{"absent", "", "AXWebArea", false},
		{"budget", strings.Repeat("x", 1025), "[accessibility tree truncated]", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o, err := (Options{Image: "omit", MaxTextBytes: 1024}).Normalize()
			if err != nil {
				t.Fatal(err)
			}
			text, info, err := format(computeruse.AppInfo{}, computeruse.WindowInfo{}, nil, []Node{{ElementNode: computeruse.ElementNode{Role: "AXWebArea", ParentIndex: -1}, RoleDescription: tc.description}}, o)
			if err != nil || !strings.Contains(text, tc.want) || info.Truncated != tc.truncated || len(text) > o.MaxTextBytes {
				t.Fatalf("text=%q info=%+v error=%v", text, info, err)
			}
		})
	}
}

func TestFormatURL(t *testing.T) {
	for _, tc := range []struct {
		name, url, want string
		truncated       bool
	}{
		{"URL", "https://example.invalid/?a=1&b=2", `URL: https://example.invalid/?a=1&amp;b=2`, false},
		{"budget", strings.Repeat("x", 1025), "[accessibility tree truncated]", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o, _ := (Options{Image: "omit", MaxTextBytes: 1024}).Normalize()
			text, info, err := format(computeruse.AppInfo{}, computeruse.WindowInfo{}, nil, []Node{{ElementNode: computeruse.ElementNode{Role: "AXWebArea", ParentIndex: -1}, URL: tc.url}}, o)
			if err != nil || !strings.Contains(text, tc.want) || info.Truncated != tc.truncated || len(text) > o.MaxTextBytes {
				t.Fatalf("text=%q info=%+v error=%v", text, info, err)
			}
		})
	}
}

func TestFormatDescriptiveAttributes(t *testing.T) {
	for _, field := range []string{"help", "placeholder", "value_description"} {
		for _, tc := range []struct {
			name, value       string
			secure, truncated bool
		}{
			{"escaping", "help <& \"hint\"", false, false},
			{"budget", strings.Repeat("x", 1025), false, true},
			{"secure", "secret-must-not-appear", true, false},
		} {
			t.Run(field+"/"+tc.name, func(t *testing.T) {
				n := Node{ElementNode: computeruse.ElementNode{Role: "AXTextField", ParentIndex: -1}, SecureValue: tc.secure}
				switch field {
				case "help":
					n.Help = tc.value
				case "placeholder":
					n.Placeholder = tc.value
				case "value_description":
					n.ValueDescription = tc.value
				}
				o, _ := (Options{Image: "omit", MaxTextBytes: 1024}).Normalize()
				text, info, err := format(computeruse.AppInfo{}, computeruse.WindowInfo{}, nil, []Node{n}, o)
				if err != nil || info.Truncated != tc.truncated || len(text) > o.MaxTextBytes {
					t.Fatalf("format=%q info=%+v error=%v", text, info, err)
				}
				if tc.secure {
					if strings.Contains(text, tc.value) || strings.Contains(text, field+"=") {
						t.Fatal("secure description leaked")
					}
				} else if !tc.truncated && !strings.Contains(text, map[string]string{"help": "Help", "placeholder": "Placeholder", "value_description": "Details"}[field]+": "+body(tc.value)) {
					t.Fatalf("missing escaped attribute: %q", text)
				}
			})
		}
	}
}

func TestFormatFloatValue(t *testing.T) {
	for _, tt := range []struct {
		name                   string
		value                  string
		floating, secure, want bool
	}{
		{"float zero", "0", true, false, true},
		{"string zero", "0", false, false, false},
		{"omitted", "", true, false, false},
		{"secure", "0", true, true, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			o, err := (Options{}).Normalize()
			if err != nil {
				t.Fatal(err)
			}
			n := Node{ElementNode: computeruse.ElementNode{Role: "AXSlider", ParentIndex: -1, Value: tt.value, Settable: true}, FloatValue: tt.floating, SecureValue: tt.secure}
			text, _, err := format(computeruse.AppInfo{}, computeruse.WindowInfo{}, nil, []Node{n}, o)
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Contains(text, `(settable, float)`); got != tt.want {
				t.Fatalf("float annotation=%t want=%t context=%q", got, tt.want, text)
			}
		})
	}
}
