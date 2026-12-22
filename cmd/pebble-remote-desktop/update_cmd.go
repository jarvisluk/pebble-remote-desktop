package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/jarvisluk/pebble-kit/paths"
	"github.com/jarvisluk/pebble-remote-desktop/internal/update"
)

func runUpdateCLI(args []string) int {
	fs := flag.NewFlagSet("update", flag.ContinueOnError)
	dataDir := fs.String("data-dir", paths.PebbleRemoteDesktopDataDir(), "Directory for state and update config")
	channel := fs.String("channel", "", "Override update channel (stable or prerelease)")
	manifestURL := fs.String("manifest-url", "", "Override update manifest URL")
	asJSON := fs.Bool("json", false, "Emit JSON output")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	sub := "status"
	if fs.NArg() > 0 {
		sub = fs.Arg(0)
	}
	mgr := update.NewManager(update.Options{
		StateDir:       expandHome(*dataDir),
		CurrentVersion: version,
		ManifestURL:    *manifestURL,
	})
	defer mgr.Close()

	printStatus := func(st update.Status) {
		if *asJSON {
			b, _ := json.MarshalIndent(st, "", "  ")
			fmt.Println(string(b))
			return
		}
		fmt.Printf("version=%s state=%s hasUpdate=%v channel=%s\n", st.CurrentVersion, st.State, st.HasUpdate, st.Config.Channel)
		if st.Latest != nil {
			fmt.Printf("latest=%s build=%d url=%s\n", st.Latest.Version, st.Latest.Build, st.Latest.EffectiveURL())
		}
		if st.Error != "" {
			fmt.Printf("error=%s (%s)\n", st.Error, st.ErrorCode)
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	switch sub {
	case "status":
		printStatus(mgr.Status())
		return 0
	case "check":
		st := mgr.CheckNow(ctx, *channel, "")
		printStatus(st)
		if st.State == update.StateError {
			return 1
		}
		return 0
	case "apply":
		st := mgr.CheckNow(ctx, *channel, "")
		if !st.HasUpdate {
			printStatus(st)
			return 0
		}
		applyCtx, applyCancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer applyCancel()
		st, err := mgr.StartApply(applyCtx, update.ApplyOptions{Channel: *channel})
		if err != nil {
			fmt.Fprintf(os.Stderr, "update apply failed: %v\n", err)
			return 1
		}
		printStatus(st)
		for update.IsApplyingState(st.State) {
			time.Sleep(250 * time.Millisecond)
			st = mgr.Status()
			if st.State == update.StateReadyToInstall && st.Drain == nil {
				break
			}
		}
		printStatus(st)
		if st.State == update.StateError {
			return 1
		}
		return 0
	default:
		fmt.Fprintf(os.Stderr, "unknown update subcommand %q (expected status, check, or apply)\n", sub)
		return 2
	}
}
