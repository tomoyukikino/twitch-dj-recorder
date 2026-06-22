package app

import (
	"context"
	"flag"
	"fmt"
	"io"
	"time"

	"github.com/tomoyukikino/twitch-dj-recorder/internal/config"
	"github.com/tomoyukikino/twitch-dj-recorder/internal/discovery"
	"github.com/tomoyukikino/twitch-dj-recorder/internal/recorder"
)

func Run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		usage(stdout)
		return 0
	}

	switch args[0] {
	case "discover":
		return runDiscover(ctx, args[1:], stdout, stderr)
	case "watch":
		return runWatch(ctx, args[1:], stdout, stderr)
	case "run":
		return runLoop(ctx, args[1:], stdout, stderr)
	case "record-channel":
		return runRecordChannel(ctx, args[1:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "unknown command: %s\n\n", args[0])
		usage(stderr)
		return 2
	}
}

func runDiscover(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("discover", flag.ContinueOnError)
	fs.SetOutput(stderr)
	configPath := fs.String("config", "config.json", "config file path")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	cfg, err := config.Load(*configPath)
	if err != nil {
		fmt.Fprintf(stderr, "load config: %v\n", err)
		return 1
	}
	events, err := discovery.Client{}.Discover(ctx, cfg, time.Now())
	if err != nil {
		fmt.Fprintf(stderr, "discover: %v\n", err)
		return 1
	}

	existing, err := discovery.LoadEvents(cfg.State.EventsPath)
	if err != nil {
		fmt.Fprintf(stderr, "load events: %v\n", err)
		return 1
	}
	merged := discovery.MergeEvents(existing, events)
	if err := discovery.SaveEvents(cfg.State.EventsPath, merged); err != nil {
		fmt.Fprintf(stderr, "save events: %v\n", err)
		return 1
	}

	fmt.Fprintf(stdout, "found %d events, saved %d total to %s\n", len(events), len(merged), cfg.State.EventsPath)
	for _, event := range events {
		fmt.Fprintf(stdout, "- %.2f %s %s %s\n", event.Confidence, event.StartTime.Format(time.RFC3339), event.Channel, event.Title)
	}
	return 0
}

func runWatch(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("watch", flag.ContinueOnError)
	fs.SetOutput(stderr)
	configPath := fs.String("config", "config.json", "config file path")
	once := fs.Bool("once", false, "check once and exit")
	dryRun := fs.Bool("dry-run", false, "print streamlink commands without recording")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	cfg, err := config.Load(*configPath)
	if err != nil {
		fmt.Fprintf(stderr, "load config: %v\n", err)
		return 1
	}
	if *dryRun {
		cfg.Recording.DryRun = true
	}
	manager := recorder.Manager{Config: cfg, Stdout: stdout, Stderr: stderr}

	for {
		events, err := discovery.LoadEvents(cfg.State.EventsPath)
		if err != nil {
			fmt.Fprintf(stderr, "load events: %v\n", err)
			return 1
		}
		if err := manager.RecordDueEvents(ctx, time.Now(), events); err != nil {
			fmt.Fprintf(stderr, "record due events: %v\n", err)
			return 1
		}
		if *once {
			return 0
		}
		if !sleep(ctx, time.Duration(cfg.Recording.CheckIntervalSeconds)*time.Second) {
			return 0
		}
	}
}

func runLoop(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	fs.SetOutput(stderr)
	configPath := fs.String("config", "config.json", "config file path")
	once := fs.Bool("once", false, "run one discovery and watch cycle")
	dryRun := fs.Bool("dry-run", false, "print streamlink commands without recording")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	cfg, err := config.Load(*configPath)
	if err != nil {
		fmt.Fprintf(stderr, "load config: %v\n", err)
		return 1
	}
	if *dryRun {
		cfg.Recording.DryRun = true
	}
	manager := recorder.Manager{Config: cfg, Stdout: stdout, Stderr: stderr}
	nextDiscover := time.Time{}

	for {
		now := time.Now()
		if cfg.Discovery.Enabled && !now.Before(nextDiscover) {
			events, err := discovery.Client{}.Discover(ctx, cfg, now)
			if err != nil {
				fmt.Fprintf(stderr, "discover: %v\n", err)
			} else {
				existing, err := discovery.LoadEvents(cfg.State.EventsPath)
				if err != nil {
					fmt.Fprintf(stderr, "load events: %v\n", err)
					return 1
				}
				merged := discovery.MergeEvents(existing, events)
				if err := discovery.SaveEvents(cfg.State.EventsPath, merged); err != nil {
					fmt.Fprintf(stderr, "save events: %v\n", err)
					return 1
				}
				fmt.Fprintf(stdout, "discovered %d events, saved %d total\n", len(events), len(merged))
			}
			nextDiscover = now.Add(time.Duration(cfg.Discovery.IntervalMinutes) * time.Minute)
		}

		events, err := discovery.LoadEvents(cfg.State.EventsPath)
		if err != nil {
			fmt.Fprintf(stderr, "load events: %v\n", err)
			return 1
		}
		if err := manager.RecordDueEvents(ctx, now, events); err != nil {
			fmt.Fprintf(stderr, "record due events: %v\n", err)
			return 1
		}
		if *once {
			return 0
		}
		if !sleep(ctx, time.Duration(cfg.Recording.CheckIntervalSeconds)*time.Second) {
			return 0
		}
	}
}

func runRecordChannel(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("record-channel", flag.ContinueOnError)
	fs.SetOutput(stderr)
	configPath := fs.String("config", "config.json", "config file path")
	dryRun := fs.Bool("dry-run", false, "print streamlink command without recording")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 1 {
		fmt.Fprintln(stderr, "usage: twitch-dj-recorder record-channel [flags] <channel>")
		return 2
	}

	cfg, err := config.Load(*configPath)
	if err != nil {
		fmt.Fprintf(stderr, "load config: %v\n", err)
		return 1
	}
	if *dryRun {
		cfg.Recording.DryRun = true
	}
	channel := config.NormalizeChannel(fs.Arg(0))
	event := discovery.Event{
		Artist:     "manual",
		Title:      "manual recording",
		Channel:    channel,
		TwitchURL:  "https://www.twitch.tv/" + channel,
		StartTime:  time.Now(),
		Confidence: 1,
	}
	if err := event.Normalize(); err != nil {
		fmt.Fprintf(stderr, "event: %v\n", err)
		return 1
	}
	manager := recorder.Manager{Config: cfg, Stdout: stdout, Stderr: stderr}
	if err := manager.Run(ctx, event); err != nil {
		fmt.Fprintf(stderr, "record channel: %v\n", err)
		return 1
	}
	return 0
}

func sleep(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func usage(w io.Writer) {
	fmt.Fprint(w,
		"twitch-dj-recorder records Twitch DJ streams from AI-discovered event candidates.\n\n"+
			"Commands:\n"+
			"  discover       Search for artist-related Twitch events and save events.json\n"+
			"  watch          Watch saved events.json and start due recordings\n"+
			"  run            Run discovery and recording loop\n"+
			"  record-channel Record one Twitch channel immediately\n\n"+
			"Examples:\n"+
			"  twitch-dj-recorder discover -config config.json\n"+
			"  twitch-dj-recorder watch -config config.json\n"+
			"  caffeinate -imsu twitch-dj-recorder run -config config.json\n")
}
