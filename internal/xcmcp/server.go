package xcmcp

import (
	"context"
	"flag"
	"log"
	"log/slog"
	"os"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/tmc/apple/appkit"
	"github.com/tmc/axmcp/internal/buildversion"
	"github.com/tmc/axmcp/internal/ui"
	"github.com/tmc/axmcp/internal/xcmcp/resources"
)

// Options configures the xcmcp server.
type Options struct {
	enableAll            bool
	enableApp            bool
	enableUI             bool
	enableDevice         bool
	enableDebugging      bool
	enableIOS            bool
	enableSimExtras      bool
	enablePhysical       bool
	enableVideo          bool
	enableCrash          bool
	enableFS             bool
	enableDeps           bool
	enableResources      bool
	enableASC            bool
	enableXcode          bool
	waitForXcode         time.Duration
	xcodeToolsPrefix     string
	xcodeOnly            bool
	subscribeBuildErrors bool
}

// RegisterFlags registers server flags and sets their defaults.
func (opts *Options) RegisterFlags(fs *flag.FlagSet) {
	fs.BoolVar(&opts.enableAll, "enable-all", false, "Enable all optional toolsets at startup")
	fs.BoolVar(&opts.enableApp, "enable-app-tools", false, "Enable app management tools at startup")
	fs.BoolVar(&opts.enableUI, "enable-ui-tools", false, "Enable UI automation tools at startup")
	fs.BoolVar(&opts.enableDevice, "enable-device-tools", false, "Enable simulator device control tools at startup")
	fs.BoolVar(&opts.enableDebugging, "enable-debugging-tools", false, "Enable LLDB debugging tools at startup")
	fs.BoolVar(&opts.enableIOS, "enable-ios-tools", false, "Enable iOS-specific tools at startup")
	fs.BoolVar(&opts.enableSimExtras, "enable-sim-extras", false, "Enable simulator extras (open URL, add media, container path) at startup")
	fs.BoolVar(&opts.enablePhysical, "enable-physical-device-tools", false, "Enable physical device management tools at startup")
	fs.BoolVar(&opts.enableVideo, "enable-video-tools", false, "Enable video recording tools at startup")
	fs.BoolVar(&opts.enableCrash, "enable-crash-tools", false, "Enable crash reporting tools at startup")
	fs.BoolVar(&opts.enableFS, "enable-fs-tools", false, "Enable file system tools at startup")
	fs.BoolVar(&opts.enableDeps, "enable-dependency-tools", false, "Enable dependency management tools at startup")
	fs.BoolVar(&opts.enableResources, "enable-resources", true, "Enable resource management")
	fs.BoolVar(&opts.enableASC, "enable-asc-tools", false, "Enable App Store Connect and altool tools at startup")
	fs.BoolVar(&opts.enableXcode, "enable-xcode-tools", true, "Enable Xcode tools via xcrun mcpbridge")
	fs.DurationVar(&opts.waitForXcode, "wait-for-xcode", 0, "Max time to wait for Xcode bridge tools before accepting MCP connections (0 to disable)")
	fs.StringVar(&opts.xcodeToolsPrefix, "xcode-tools-prefix", "", "Optional prefix for proxied Xcode tool names")
	fs.BoolVar(&opts.xcodeOnly, "xcode-only", false, "Only register Xcode bridge tools, skip all native xcmcp tools")
	fs.BoolVar(&opts.subscribeBuildErrors, "subscribe-build-errors", false, "Expose Xcode build errors as a subscribable resource")
}

// Run serves MCP over stdio and runs the AppKit event loop on the main thread.
func (opts Options) Run() {
	initFileLog()

	// Initialize AppKit to satisfy LaunchServices
	app := appkit.GetNSApplicationClass().SharedApplication()

	if opts.enableAll {
		opts.enableApp = true
		opts.enableUI = true
		opts.enableDevice = true
		opts.enableDebugging = true
		opts.enableIOS = true
		opts.enableSimExtras = true
		opts.enablePhysical = true
		opts.enableVideo = true
		opts.enableCrash = true
		opts.enableFS = true
		opts.enableDeps = true
		opts.enableResources = true
		opts.enableASC = true
		opts.enableXcode = true
	}

	var buildErrors *buildErrorPoller
	if opts.subscribeBuildErrors {
		buildErrors = newBuildErrorPoller("xcmcp://xcode/build-errors")
	}

	// Create server options based on flags
	serverOpts := &mcp.ServerOptions{
		Instructions:      serverInstructions(opts.enableXcode || opts.xcodeOnly, opts.xcodeToolsPrefix),
		Logger:            slog.Default(),
		CompletionHandler: completionHandler,
		RootsListChangedHandler: func(_ context.Context, req *mcp.RootsListChangedRequest) {
			slog.Debug("client roots changed", "session", req.Session.ID())
		},
		Capabilities: &mcp.ServerCapabilities{
			Tools: &mcp.ToolCapabilities{ListChanged: true},
		},
		SupportedProtocolVersions: handshakeProtocolVersions(),
	}

	if opts.enableResources || opts.subscribeBuildErrors {
		serverOpts.Capabilities.Resources = &mcp.ResourceCapabilities{Subscribe: true}
	}
	serverOpts.Capabilities.AddExtension(skillsExtension, nil)
	if opts.subscribeBuildErrors {
		serverOpts.SubscribeHandler = buildErrors.subscribe
		serverOpts.UnsubscribeHandler = buildErrors.unsubscribe
	}

	// Create server
	server := mcp.NewServer(&mcp.Implementation{
		Name:    "xcmcp",
		Version: buildversion.String(),
	}, serverOpts)

	// Detect context (Phase 2)
	// For now, we assume CWD is the root, or use a flag in future
	ctx := &resources.Context{
		ProjectRoot: ".",
	}

	// Register resources (Phase 2)
	if opts.enableResources {
		resources.Register(server, ctx)
		registerSkillResources(server)
	}

	// The xcode bridge toolset must be declared before registerToolsetTools
	// so it appears in list_toolsets / enable_toolset descriptions.
	addXcodeBridgeToolset(opts.xcodeToolsPrefix, buildErrors, opts.waitForXcode > 0)
	if opts.enableXcode || opts.xcodeOnly {
		_ = globalToolsets.enable(server, "xcode")
	}

	// Register native xcmcp tools (skipped with --xcode-only)
	if !opts.xcodeOnly {
		registerCoreTools(server)
		registerSkillTools(server)
		// list_toolsets + enable_toolset — declares all optional categories.
		registerToolsetTools(server)

		// Pre-enable toolsets selected via flags (same toolsets are also
		// available for dynamic enable via enable_toolset at runtime).
		for _, pair := range []struct {
			flag bool
			name string
		}{
			{opts.enableApp, "app"},
			{opts.enableUI, "ui"},
			{opts.enableDevice, "device"},
			{opts.enableDebugging, "debugging"},
			{opts.enableIOS, "ios"},
			{opts.enableSimExtras, "simulator_extras"},
			{opts.enablePhysical, "physical_device"},
			{opts.enableVideo, "video"},
			{opts.enableCrash, "crash"},
			{opts.enableFS, "filesystem"},
			{opts.enableDeps, "dependency"},
			{opts.enableASC, "asc"},
		} {
			if pair.flag {
				_ = globalToolsets.enable(server, pair.name)
			}
		}
	}

	log.Println("Starting xcmcp server...")

	// Create transport
	transport := SkillsTransport(&mcp.StdioTransport{})

	// Run server in goroutine to allow main thread to handle RunLoop.
	// When --wait-for-xcode is set, delay accepting connections until
	// the bridge tools have been discovered so the initial tools/list
	// response includes all Xcode tools.
	go func() {
		if opts.waitForXcode > 0 {
			log.Printf("Waiting up to %v for Xcode bridge tools...", opts.waitForXcode)
			done := make(chan struct{})
			go func() { xcodeReady.Wait(); close(done) }()
			select {
			case <-done:
				log.Println("Xcode bridge ready, starting MCP server")
			case <-time.After(opts.waitForXcode):
				log.Println("Xcode bridge timeout, starting MCP server without bridge tools")
			}
		}
		if err := server.Run(context.TODO(), transport); err != nil {
			log.Printf("Server error: %v", err)
		}
		ui.WaitForWindows()
		os.Exit(0)
	}()
	//

	// Check Accessibility Trust
	ui.CheckTrust()

	// Run the RunLoop — must be on the main thread and must start promptly
	// so that AppKit can pump events (including the Xcode permission dialog).
	app.Run()
}
