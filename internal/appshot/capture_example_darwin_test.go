package appshot_test

import (
	"context"
	"fmt"
	"os"

	"github.com/tmc/axmcp/internal/appshot"
	"github.com/tmc/axmcp/internal/computeruse"
)

func ExampleCapture() {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := appshot.Capture(ctx, "com.example.app", 0, appshot.Options{Image: "omit"}, nil)
	fmt.Println(appshot.ErrorCode(err))
	// Output: cancelled
}

func ExampleCaptureWindow() {
	_, err := appshot.CaptureWindow(context.Background(), computeruse.AppInfo{}, nil, appshot.ProcessStart{}, appshot.Options{}, nil)
	fmt.Println(appshot.ErrorCode(err))
	// Output: window_not_found
}

func ExampleReadProcessStart() {
	start, err := appshot.ReadProcessStart(os.Getpid())
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println(start.Seconds > 0)
	// Output: true
}
