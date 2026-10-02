// This file is appended to capture_darwin.go by appshot-capture-probe.py.
// It is not part of the production package or its public API.

type AppshotCaptureProbe struct {
	Mode                    string
	Cancel                  context.CancelFunc
	AX, Screen              bool
	Captures, ScreenQueries int
}

func (p *AppshotCaptureProbe) Capture(ctx context.Context, options Options, fixture Result) (Result, error) {
	p.AX = p.Mode != "initial AX"
	p.Screen = p.Mode != "initial screen"
	options, err := options.Normalize()
	if err != nil {
		return Result{}, err
	}
	return captureWith(ctx, fixture.App, fixture.Window.WindowID, nil, fixture.ProcessStart, options, nil, captureFunctions{
		processStart:  func(int) (ProcessStart, error) { return fixture.ProcessStart, nil },
		trusted:       func() bool { return p.AX },
		screenTrusted: func() bool { p.ScreenQueries++; return p.Screen },
		capture: func(ctx context.Context, _ int32, _ uint32, _ *axuiautomation.Element, _ int, imagePolicy string) (appstate.ContextCapture, error) {
			if imagePolicy != options.Image {
				return appstate.ContextCapture{}, fmt.Errorf("capture image policy mismatch")
			}
			p.Captures++
			raw := appstate.ContextCapture{Window: fixture.Window, Nodes: []appstate.ContextNode{{ElementNode: computeruse.ElementNode{Role: "AXWindow", ParentIndex: -1, Title: "private-probe-marker"}}}}
			if options.Image != "omit" && p.Screen && p.Mode != "text history" {
				raw.PNG, raw.Screenshot = fixture.PNG, &fixture.Image.Metadata
			}
			if p.Mode == "capture AX" {
				p.AX = false
			}
			if p.Mode == "capture screen" {
				p.Screen = false
			}
			if p.Mode == "capture cancellation" {
				p.Cancel()
			}
			if p.Mode == "capture deadline" {
				<-ctx.Done()
			}
			return raw, nil
		},
	})
}
