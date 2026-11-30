package main

import (
	"context"
	"log"
	"log/slog"
	"os"
	"sync"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/tmc/axmcp/internal/buildversion"
	"github.com/tmc/axmcp/internal/macsigning"
	"github.com/tmc/macgo"
)

func main() {
	cfg := macsigning.NewAppConfig(macsigning.AppSpec{
		Name:               "ascriptmcp",
		BundleID:           "dev.tmc.ascriptmcp",
		CustomEntitlements: []string{"com.apple.security.automation.apple-events"},
	})
	if err := macgo.Start(cfg); err != nil {
		log.Fatalf("macgo: %v", err)
	}

	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn})))

	if isTTY() {
		runCLI()
	}

	server := mcp.NewServer(&mcp.Implementation{
		Name:    "ascriptmcp",
		Version: buildversion.String(),
	}, &mcp.ServerOptions{
		Capabilities: &mcp.ServerCapabilities{
			Tools: &mcp.ToolCapabilities{ListChanged: true},
		},
	})

	st := &state{server: server}
	st.registerMetaTools()

	if err := server.Run(context.Background(), &mcp.StdioTransport{}); err != nil {
		log.Printf("server error: %v", err)
	}
}

// state holds the server and tracks which apps have been exposed.
type state struct {
	server  *mcp.Server
	mu      sync.Mutex
	exposed map[string]bool // appName → exposed
}

func (st *state) registerMetaTools() {
	st.exposed = make(map[string]bool)
	registerListApps(st)
	registerExposeApp(st)
}
