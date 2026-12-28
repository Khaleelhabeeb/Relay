package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
	"unicode"

	"github.com/mattn/go-isatty"
	"github.com/spf13/cobra"

	"github.com/khaleelhabeeb/relay/admin"
	"github.com/khaleelhabeeb/relay/internal/store"
)

func newEventsWatchCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "watch",
		Short: "Show the last 10 events and follow changes to the newest 100 every two seconds",
		Args:  cobra.NoArgs,
		RunE: withTool(func(ctx context.Context, env *toolEnv, _ []string) error {
			ctx, stop := signal.NotifyContext(ctx, syscall.SIGINT, syscall.SIGTERM)
			defer stop()
			f, ok := env.out.(*os.File)
			terminal := ok && isatty.IsTerminal(f.Fd())
			color := terminal && os.Getenv("NO_COLOR") == "" && os.Getenv("TERM") != "dumb"
			if terminal {
				fmt.Fprintln(env.out, "Watching webhook events · Ctrl+C to stop")
			}
			ticker := time.NewTicker(2 * time.Second)
			defer ticker.Stop()
			var previous map[string]store.EventActivity
			for {
				events, err := env.store.RecentActivity(ctx, 100)
				if ctx.Err() != nil {
					return nil
				}
				if err != nil {
					return err
				}
				previous, err = printActivity(env.out, events, previous, time.Now(), color)
				if err != nil {
					return err
				}
				select {
				case <-ctx.Done():
					return nil
				case <-ticker.C:
				}
			}
		}),
	}
}

func printActivity(w io.Writer, events []store.EventActivity, previous map[string]store.EventActivity, now time.Time, color bool) (map[string]store.EventActivity, error) {
	current := make(map[string]store.EventActivity, len(events))
	for i := len(events) - 1; i >= 0; i-- {
		e := events[i]
		current[e.ID] = e
		old, seen := previous[e.ID]
		if (previous == nil && i >= 10) || (seen && old == e) {
			continue
		}
		at := now
		if !seen {
			at = time.UnixMilli(e.ReceivedMS)
		}
		status, code := activityStatus(e, now)
		if e.Duplicates > 0 {
			status += fmt.Sprintf("  duplicates=%d", e.Duplicates)
		}
		if color {
			status = "\033[" + code + "m" + status + "\033[0m"
		}
		if _, err := fmt.Fprintf(w, "%s  %-12s  %-28s → %-12s  %s  %s\n",
			at.Format("15:04:05"), watchField(e.Provider), watchField(e.EventType),
			watchField(dash(e.Application)), status, e.ID); err != nil {
			return nil, err
		}
	}
	return current, nil
}

// Event types can come from webhook data. Keep terminal controls out of the stream.
func watchField(s string) string {
	return strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return '?'
		}
		return r
	}, s)
}

func activityStatus(e store.EventActivity, now time.Time) (string, string) {
	if e.Dismissed {
		return "dismissed", "90"
	}
	switch e.Delivery {
	case admin.DeliveryDelivered:
		if e.DurationMS >= 0 {
			return fmt.Sprintf("✓ delivered %dms", e.DurationMS), "32"
		}
		return "✓ delivered", "32"
	case admin.DeliveryExhausted:
		return "✗ exhausted", "31"
	case admin.DeliveryInFlight:
		return "sending", "36"
	case admin.DeliveryPending:
		if e.Attempts > 0 {
			wait := time.UnixMilli(e.NextAttemptMS).Sub(now).Round(time.Second)
			if wait > 0 {
				return "↻ retry in " + wait.String(), "33"
			}
			return "↻ retry queued", "33"
		}
		return "queued", "36"
	}
	switch e.Confirmation {
	case admin.ConfirmationPending:
		return "confirmation pending", "33"
	case admin.ConfirmationFailed, admin.ConfirmationRejected:
		return "✗ confirmation " + e.Confirmation, "31"
	}
	if e.Routing == admin.StatusUnresolved || e.Routing == admin.StatusAmbiguous {
		return "⚠ " + e.Routing, "33"
	}
	return e.Routing, "36"
}
