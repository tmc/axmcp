package axengine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/tmc/axmcp/internal/appshot"
	"github.com/tmc/axmcp/internal/computeruse"
)

// appshotDeadlineContext lets the publication callback expire its parent deadline
// after preparation, without racing a short timer against fixture setup or I/O.
// The derived request context must observe DeadlineExceeded before the callback
// returns successfully; its post-callback guard is what these tests exercise.
type appshotDeadlineContext struct {
	context.Context
	done chan struct{}
	once sync.Once
}

func (c *appshotDeadlineContext) Done() <-chan struct{} { return c.done }
func (c *appshotDeadlineContext) Err() error {
	select {
	case <-c.done:
		return context.DeadlineExceeded
	default:
		return nil
	}
}
func (c *appshotDeadlineContext) expire() { c.once.Do(func() { close(c.done) }) }

func appshotPublicationFixture(t *testing.T, policy string) appshot.Result {
	t.Helper()
	shot := appshotFixture(t)
	now := time.Now().UTC()
	var metadata *computeruse.ScreenshotInfo
	if policy != "omit" {
		metadata = &shot.Image.Metadata
	} else {
		shot.PNG = nil
	}
	result, err := appshot.Build(shot.App, shot.Window, shot.ProcessStart, []appshot.Node{{ElementNode: computeruse.ElementNode{Role: "AXWindow", ParentIndex: -1, Title: "private-publication-deadline-marker"}}}, shot.PNG, metadata, appshot.Options{Image: policy}, now, now)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func assertAppshotDeadlineError(t *testing.T, result *mcp.CallToolResult) {
	t.Helper()
	if result == nil || !result.IsError || len(result.Content) != 1 {
		t.Fatalf("deadline published attachment: %+v", result)
	}
	text, ok := result.Content[0].(*mcp.TextContent)
	if !ok || !strings.Contains(text.Text, "deadline_exceeded") || strings.Contains(text.Text, "private") || strings.Contains(text.Text, "<appshot") {
		t.Fatalf("unsanitized deadline error: %+v", result.Content)
	}
	data, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatal(err)
	}
	if len(fields) != 1 || fields["error"] == nil || bytes.Contains(data, []byte("private")) {
		t.Fatalf("deadline retained capture metadata: %s", data)
	}
}

func TestAXAppshotWireFinalDeadline(t *testing.T) {
	for _, policy := range []string{"auto", "required", "omit"} {
		t.Run(policy, func(t *testing.T) {
			shot := appshotPublicationFixture(t, policy)
			expired := &appshotDeadlineContext{Context: context.Background(), done: make(chan struct{})}
			defer expired.expire()
			captures, gates := 0, 0
			server := mcp.NewServer(&mcp.Implementation{Name: "test", Version: "1"}, nil)
			registerAXAppshotCapture(server, func(context.Context, axAppshotInput) (appshot.Result, error) { captures++; return shot, nil }, func(ctx context.Context, result appshot.Result) error {
				gates++
				if result.Context != shot.Context {
					t.Error("gate did not receive prepared capture")
				}
				expired.expire()
				<-ctx.Done()
				if !errors.Is(ctx.Err(), context.DeadlineExceeded) {
					t.Errorf("wrong termination: %v", ctx.Err())
				}
				return nil
			})
			type response struct {
				result *mcp.CallToolResult
				err    error
			}
			done := make(chan response, 1)
			server.AddReceivingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
				return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
					if method != "tools/call" {
						return next(ctx, method, req)
					}
					result, err := next(expired, method, req)
					var frozen mcp.CallToolResult
					data, freezeErr := json.Marshal(result)
					if freezeErr == nil {
						freezeErr = json.Unmarshal(data, &frozen)
					}
					if freezeErr != nil {
						err = freezeErr
					}
					done <- response{&frozen, err}
					return result, err
				}
			})
			st, ct := mcp.NewInMemoryTransports()
			ss, err := server.Connect(t.Context(), st, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer ss.Close()
			cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(t.Context(), ct, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer cs.Close()
			result, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: "ax_appshot", Arguments: map[string]any{"app": "Fixture", "image": policy}})
			if err != nil {
				t.Fatal(err)
			}
			assertAppshotDeadlineError(t, result)
			select {
			case completed := <-done:
				if completed.err != nil {
					t.Fatal(completed.err)
				}
				assertAppshotDeadlineError(t, completed.result)
			case <-time.After(5 * time.Second):
				t.Fatal("server did not finish deadline handler")
			}
			if captures != 1 || gates != 1 {
				t.Fatalf("captures=%d gates=%d", captures, gates)
			}
		})
	}
}

func TestAppshotCLIFinalTerminationMatrix(t *testing.T) {
	for _, policy := range []string{"auto", "required", "omit"} {
		for _, termination := range []string{"deadline", "cancellation"} {
			for _, boundary := range []string{"stdout", "rename", "stdout after export"} {
				t.Run(policy+"/"+termination+"/"+boundary, func(t *testing.T) {
					base := appshotTestDir(t, "cli-")
					dest := filepath.Join(base, "capture")
					shot := appshotPublicationFixture(t, policy)
					expired := &appshotDeadlineContext{Context: context.Background(), done: make(chan struct{})}
					defer expired.expire()
					ctx, cancel := context.WithCancel(t.Context())
					defer cancel()
					if termination == "deadline" {
						ctx = expired
					}
					targetGate := 1
					if boundary == "stdout after export" {
						targetGate = 2
					}
					captures, gates := 0, 0
					cmd := appshotCommand(func(context.Context, axAppshotInput) (appshot.Result, error) { captures++; return shot, nil }, func(ctx context.Context, result appshot.Result) error {
						gates++
						if result.Context != shot.Context {
							t.Error("gate did not receive prepared capture")
						}
						if gates == targetGate {
							if termination == "deadline" {
								expired.expire()
							} else {
								cancel()
							}
							<-ctx.Done()
						}
						return nil
					})
					args := []string{"--app", "Fixture", "--image", policy}
					if boundary != "stdout" {
						args = append(args, "--output", dest)
					}
					cmd.SetArgs(args)
					var stdout bytes.Buffer
					cmd.SetOut(&stdout)
					err := cmd.ExecuteContext(ctx)
					want := "cancelled"
					if termination == "deadline" {
						want = "deadline_exceeded"
					}
					if appshot.ErrorCode(err) != want || stdout.Len() != 0 || captures != 1 || gates != targetGate {
						t.Fatalf("error=%v stdout=%d captures=%d gates=%d", err, stdout.Len(), captures, gates)
					}
					entries, err := os.ReadDir(base)
					if err != nil {
						t.Fatal(err)
					}
					if boundary != "stdout after export" {
						if len(entries) != 0 {
							t.Fatalf("unpublished export/staging retained: %v", entries)
						}
						return
					}
					if len(entries) != 1 || entries[0].Name() != "capture" {
						t.Fatalf("published export removed or staging retained: %v", entries)
					}
					contextBytes, err := os.ReadFile(filepath.Join(dest, "context.txt"))
					if err != nil || string(contextBytes) != shot.Context {
						t.Fatalf("published context changed: %v", err)
					}
					metadataBytes, err := os.ReadFile(filepath.Join(dest, "metadata.json"))
					if err != nil {
						t.Fatal(err)
					}
					envelope := struct {
						appshot.Result
						ImageFile string `json:"image_file,omitempty"`
					}{Result: shot}
					if policy != "omit" {
						envelope.ImageFile = "image.png"
					}
					wantMetadata, err := json.MarshalIndent(envelope, "", "  ")
					if err != nil {
						t.Fatal(err)
					}
					if !bytes.Equal(bytes.TrimSpace(metadataBytes), wantMetadata) {
						t.Fatal("published metadata changed")
					}
					exported, err := os.ReadDir(dest)
					if err != nil {
						t.Fatal(err)
					}
					wantFiles := 2
					if policy != "omit" {
						wantFiles++
						pixels, err := os.ReadFile(filepath.Join(dest, "image.png"))
						if err != nil || !bytes.Equal(pixels, shot.PNG) {
							t.Fatalf("published PNG changed: %v", err)
						}
					}
					if len(exported) != wantFiles {
						t.Fatalf("artifact count=%d want %d", len(exported), wantFiles)
					}
				})
			}
		}
	}
}
