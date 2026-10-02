// This file is appended to cmd/axmcp/appshot_test.go by the probe script.

func TestAppshotCaptureTransportProbe(t *testing.T) {
	for _, mode := range []string{"initial AX", "initial screen", "capture AX", "capture screen", "text history", "capture cancellation", "capture deadline"} {
		for _, policy := range []string{"auto", "required", "omit"} {
			if mode == "text history" && policy == "required" {
				continue
			}
			for _, transport := range []string{"MCP", "CLI stdout", "CLI export"} {
				t.Run(mode+"/"+policy+"/"+transport, func(t *testing.T) {
					fixture := appshotFixture(t)
					probe := &appshot.AppshotCaptureProbe{Mode: mode}
					capture := func(ctx context.Context, in axAppshotInput) (appshot.Result, error) {
						if mode == "capture cancellation" {
							var cancel context.CancelFunc
							ctx, cancel = context.WithCancel(ctx)
							defer cancel()
							probe.Cancel = cancel
						}
						shot, err := probe.Capture(ctx, in.options(), fixture)
						if mode == "capture cancellation" || mode == "capture deadline" {
							want := "cancelled"
							if mode == "capture deadline" {
								want = "deadline_exceeded"
							}
							if appshot.ErrorCode(err) != want || shot.Context != "" || shot.Image != nil || len(shot.PNG) != 0 {
								t.Errorf("shared capture returned terminated content: code=%q context=%d pixels=%d", appshot.ErrorCode(err), len(shot.Context), len(shot.PNG))
							}
						}
						return shot, err
					}
					gates := 0
					access := func(ctx context.Context, shot appshot.Result) error {
						gates++
						if mode == "text history" {
							probe.Screen = false
						}
						return checkAppshotPublication(ctx, shot, func(context.Context, computeruse.AppInfo) error {
							if !probe.AX {
								return appshot.NewError("permission_denied", fmt.Errorf("private-probe-access"))
							}
							return nil
						}, func() bool { probe.ScreenQueries++; return probe.Screen })
					}
					denied := mode == "initial AX" || mode == "capture AX" || (mode == "initial screen" && policy == "required") || (mode == "capture screen" && policy != "omit") || (mode == "text history" && policy == "auto")
					code := "permission_denied"
					timeout := 1000
					if mode == "capture cancellation" {
						denied = true
						code = "cancelled"
					}
					if mode == "capture deadline" {
						denied = true
						code = "deadline_exceeded"
						timeout = 10
					}
					if transport == "MCP" {
						server := mcp.NewServer(&mcp.Implementation{Name: "probe", Version: "1"}, nil)
						registerAXAppshotCapture(server, capture, access)
						st, ct := mcp.NewInMemoryTransports()
						ss, err := server.Connect(t.Context(), st, nil)
						if err != nil {
							t.Fatal(err)
						}
						defer ss.Close()
						cs, err := mcp.NewClient(&mcp.Implementation{Name: "probe", Version: "1"}, nil).Connect(t.Context(), ct, nil)
						if err != nil {
							t.Fatal(err)
						}
						defer cs.Close()
						result, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: "ax_appshot", Arguments: map[string]any{"app": "Fixture", "image": policy, "timeout_ms": timeout}})
						if err != nil || result == nil || result.IsError != denied {
							t.Fatalf("result=%+v error=%v", result, err)
						}
						if denied {
							if len(result.Content) != 1 {
								t.Fatal("denial returned captured blocks")
							}
							text, ok := result.Content[0].(*mcp.TextContent)
							if !ok || !strings.Contains(text.Text, code) || strings.Contains(text.Text, "private") {
								t.Fatal("denial leaked context")
							}
							data, err := json.Marshal(result.StructuredContent)
							if err != nil {
								t.Fatal(err)
							}
							var fields map[string]json.RawMessage
							if err := json.Unmarshal(data, &fields); err != nil {
								t.Fatal(err)
							}
							if len(fields) != 1 || fields["error"] == nil {
								t.Fatal("denial returned capture metadata")
							}
						} else {
							inputs, err := appshot.ModelInputs(result)
							if err != nil || len(inputs) != 1 || !strings.Contains(inputs[0].Text, "private-probe-marker") {
								t.Fatalf("text success=%+v error=%v", inputs, err)
							}
							data, err := json.Marshal(result.StructuredContent)
							if err != nil {
								t.Fatal(err)
							}
							var shot appshot.Result
							if err := json.Unmarshal(data, &shot); err != nil {
								t.Fatal(err)
							}
							if policy == "auto" && (len(shot.Warnings) != 1 || shot.Warnings[0] != "image_unavailable") {
								t.Fatal("auto fallback lost warning")
							}
							if policy == "omit" && len(shot.Warnings) != 0 {
								t.Fatal("omit returned warning")
							}
						}
					} else {
						base, err := os.MkdirTemp(filepath.Join(os.Getenv("HOME"), "tmp"), "appshot-capture-probe-")
						if err != nil {
							t.Fatal(err)
						}
						defer os.RemoveAll(base)
						dest := filepath.Join(base, "capture")
						cmd := appshotCommand(capture, access)
						args := []string{"--app", "Fixture", "--image", policy, "--timeout-ms", fmt.Sprint(timeout)}
						if transport == "CLI export" {
							args = append(args, "--output", dest)
						}
						var stdout bytes.Buffer
						cmd.SetOut(&stdout)
						cmd.SetArgs(args)
						err = cmd.ExecuteContext(t.Context())
						if (err != nil) != denied {
							t.Fatalf("error=%v denied=%v", err, denied)
						}
						if denied {
							if appshot.ErrorCode(err) != code || stdout.Len() != 0 {
								t.Fatal("denial published stdout")
							}
						} else {
							var shot appshot.Result
							if err := json.Unmarshal(stdout.Bytes(), &shot); err != nil {
								t.Fatal(err)
							}
							if !strings.Contains(shot.Context, "private-probe-marker") || shot.Image != nil {
								t.Fatal("incorrect text success")
							}
							if policy == "auto" && (len(shot.Warnings) != 1 || shot.Warnings[0] != "image_unavailable") {
								t.Fatal("auto fallback lost warning")
							}
							if policy == "omit" && len(shot.Warnings) != 0 {
								t.Fatal("omit returned warning")
							}
						}
						items, err := os.ReadDir(base)
						if err != nil {
							t.Fatal(err)
						}
						want := 0
						if !denied && transport == "CLI export" {
							want = 1
						}
						if len(items) != want {
							t.Fatal("denial published or staging leaked")
						}
					}
					wantCaptures := 1
					if mode == "initial AX" || (mode == "initial screen" && policy == "required") {
						wantCaptures = 0
					}
					if probe.Captures != wantCaptures {
						t.Fatalf("captures=%d, want %d", probe.Captures, wantCaptures)
					}
					if policy == "omit" && probe.ScreenQueries != 0 {
						t.Fatal("omit queried screen")
					}
					if (mode == "capture cancellation" || mode == "capture deadline") && gates != 0 {
						t.Fatal("cancelled capture reached publication gate")
					}
					if mode == "text history" && gates == 0 {
						t.Fatal("did not reach publication gate")
					}
				})
			}
		}
	}
}
