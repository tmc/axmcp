package main

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/spf13/cobra"
	"github.com/tmc/axmcp/internal/purego/coresim"
)

var iosCmd = &cobra.Command{
	Use:   "ios",
	Short: "Query iOS app content directly via CoreSimulator",
	Long: `Query actual iOS app accessibility tree from booted simulators.
Unlike 'ui' commands which query the Simulator.app macOS window,
'ios' commands query the actual iOS app content running inside the simulator.`,
}

var iosTreeCmd = &cobra.Command{
	Use:   "tree",
	Short: "Get iOS accessibility tree from booted simulator",
	Example: `  xc ios tree
  xc ios tree --udid 3E91FD96-BAF0-461E-8D77-9ACBAA8A0527`,
	RunE: func(cmd *cobra.Command, args []string) error {
		if !coresim.Available() {
			return errors.New("coreSimulator.framework not available")
		}

		udid, _ := cmd.Flags().GetString("udid")
		device, err := getIOSDevice(udid)
		if err != nil {
			return err
		}

		pid, _ := cmd.Flags().GetInt("pid")

		fmt.Printf("Querying iOS accessibility for: %s (%s)\n", device.Name(), device.UDID())

		var elements []*coresim.AccessibilityElement
		if pid != 0 {
			elements, err = device.GetAccessibilityElementsForPID(pid)
		} else {
			elements, err = device.GetAccessibilityElements()
		}

		if err != nil {
			return err
		}

		jsonData, _ := json.MarshalIndent(elements, "", "  ")
		fmt.Println(string(jsonData))
		return nil
	},
}

var iosHitTestCmd = &cobra.Command{
	Use:   "hit-test",
	Short: "Get iOS element at screen coordinates",
	Example: `  xc ios hit-test --x 200 --y 400
  xc ios hit-test --x 100 --y 300 --udid 3E91FD96-BAF0-461E-8D77-9ACBAA8A0527`,
	RunE: func(cmd *cobra.Command, args []string) error {
		if !coresim.Available() {
			return errors.New("coreSimulator.framework not available")
		}

		udid, _ := cmd.Flags().GetString("udid")
		x, _ := cmd.Flags().GetFloat64("x")
		y, _ := cmd.Flags().GetFloat64("y")

		if x == 0 && y == 0 {
			x, y = 200, 400 // Default to center-ish
		}

		device, err := getIOSDevice(udid)
		if err != nil {
			return err
		}

		fmt.Printf("Hit testing at (%.0f, %.0f) on: %s\n\n", x, y, device.Name())

		element, err := device.GetAccessibilityElementAtPoint(x, y, "")
		if err != nil {
			return err
		}

		if element == nil {
			fmt.Println("No element found at that position")
			return nil
		}

		jsonData, _ := json.MarshalIndent(map[string]interface{}{
			"point":   map[string]float64{"x": x, "y": y},
			"element": element,
		}, "", "  ")
		fmt.Println(string(jsonData))
		return nil
	},
}

var iosSimulatorsCmd = &cobra.Command{
	Use:   "simulators",
	Short: "List iOS simulators via CoreSimulator",
	Example: `  xc ios simulators
  xc ios simulators --state booted`,
	RunE: func(cmd *cobra.Command, args []string) error {
		if !coresim.Available() {
			return errors.New("coreSimulator.framework not available")
		}

		state, _ := cmd.Flags().GetString("state")

		set, err := coresim.DefaultSet()
		if err != nil {
			return err
		}

		devices := set.Devices()
		var result []map[string]interface{}

		for _, dev := range devices {
			devState := dev.State()
			stateStr := devState.String()

			if state != "" {
				if state == "booted" && devState != coresim.SimDeviceStateBooted {
					continue
				}
				if state == "shutdown" && devState != coresim.SimDeviceStateShutdown {
					continue
				}
			}

			result = append(result, map[string]interface{}{
				"udid":       dev.UDID(),
				"name":       dev.Name(),
				"state":      stateStr,
				"deviceType": dev.DeviceTypeIdentifier(),
				"runtimeId":  dev.RuntimeIdentifier(),
			})
		}

		fmt.Printf("Found %d simulators:\n\n", len(result))

		for _, dev := range result {
			status := "🔴"
			if dev["state"] == "Booted" {
				status = "🟢"
			}
			fmt.Printf("%s %-40s %s\n", status, dev["name"], dev["udid"])
		}
		return nil
	},
}

var iosDeviceInfoCmd = &cobra.Command{
	Use:   "device-info",
	Short: "Get detailed info about a simulator",
	Example: `  xc ios device-info
  xc ios device-info --udid 3E91FD96-BAF0-461E-8D77-9ACBAA8A0527`,
	RunE: func(cmd *cobra.Command, args []string) error {
		if !coresim.Available() {
			return errors.New("coreSimulator.framework not available")
		}

		udid, _ := cmd.Flags().GetString("udid")
		device, err := getIOSDevice(udid)
		if err != nil {
			return err
		}

		info := map[string]interface{}{
			"udid":       device.UDID(),
			"name":       device.Name(),
			"state":      device.State().String(),
			"deviceType": device.DeviceTypeIdentifier(),
			"runtimeId":  device.RuntimeIdentifier(),
		}

		jsonData, _ := json.MarshalIndent(info, "", "  ")
		fmt.Println(string(jsonData))
		return nil
	},
}

func init() {
	rootCmd.AddCommand(iosCmd)
	// iOS command group
	iosCmd.AddCommand(iosTreeCmd)
	iosCmd.AddCommand(iosHitTestCmd)
	iosCmd.AddCommand(iosSimulatorsCmd)
	iosCmd.AddCommand(iosDeviceInfoCmd)

	// iOS flags
	iosTreeCmd.Flags().String("udid", "", "Simulator UDID (uses first booted if not specified)")
	iosTreeCmd.Flags().Int("pid", 0, "Target Process ID (skips HitTest)")
	iosHitTestCmd.Flags().String("udid", "", "Simulator UDID (uses first booted if not specified)")
	iosHitTestCmd.Flags().Float64("x", 0, "X coordinate in screen points")
	iosHitTestCmd.Flags().Float64("y", 0, "Y coordinate in screen points")
	iosSimulatorsCmd.Flags().String("state", "", "Filter by state: 'booted', 'shutdown', or empty for all")
	iosDeviceInfoCmd.Flags().String("udid", "", "Simulator UDID (uses first booted if not specified)")
}

// getIOSDevice returns a simulator device by UDID, or the first booted device if no UDID specified.
func getIOSDevice(udid string) (coresim.SimDevice, error) {
	if udid != "" && udid != "booted" {
		device, found := coresim.FindDeviceByUDID(udid)
		if !found {
			return coresim.SimDevice{}, fmt.Errorf("simulator with UDID %s not found", udid)
		}
		return device, nil
	}

	// Use first booted device
	booted := coresim.ListBootedDevices()
	if len(booted) == 0 {
		return coresim.SimDevice{}, fmt.Errorf("no booted simulators found")
	}
	return booted[0], nil
}

func findElementCenterByID(device coresim.SimDevice, id string, pid int) (float64, float64, bool) {
	var roots []*coresim.AccessibilityElement
	var err error

	if pid != 0 {
		roots, err = device.GetAccessibilityElementsForPID(pid)
	} else {
		roots, err = device.GetAccessibilityElements()
	}

	if err != nil {
		fmt.Printf("Error fetching tree: %v\n", err)
		return 0, 0, false
	}

	var found *coresim.AccessibilityElement
	var search func([]*coresim.AccessibilityElement)
	search = func(elements []*coresim.AccessibilityElement) {
		if found != nil {
			return
		}
		for _, el := range elements {
			if el.AXIdentifier == id || el.AXLabel == id {
				found = el
				return
			}
			if len(el.AXChildren) > 0 {
				search(el.AXChildren)
			}
		}
	}
	search(roots)

	if found != nil {
		x := found.AXFrame["x"]
		y := found.AXFrame["y"]
		w := found.AXFrame["w"]
		h := found.AXFrame["h"]
		if w > 0 && h > 0 {
			return x + w/2, y + h/2, true
		}
		// Fallback if frame invalid?
		fmt.Printf("Warning: Element '%s' found but has invalid frame %v\n", id, found.AXFrame)
	}
	return 0, 0, false
}
