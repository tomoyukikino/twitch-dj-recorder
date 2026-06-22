package recorder

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/tomoyukikino/twitch-dj-recorder/internal/config"
	"github.com/tomoyukikino/twitch-dj-recorder/internal/discovery"
)

type Manager struct {
	Config config.Config
	Stdout io.Writer
	Stderr io.Writer

	mu      sync.Mutex
	active  map[string]struct{}
	started map[string]struct{}
}

func (m *Manager) RecordDueEvents(ctx context.Context, now time.Time, events []discovery.Event) error {
	for _, event := range discovery.FilterRecordable(events, m.Config) {
		if !m.due(now, event) {
			continue
		}
		if err := m.Start(ctx, event); err != nil {
			return err
		}
	}
	return nil
}

func (m *Manager) Start(ctx context.Context, event discovery.Event) error {
	return m.start(ctx, event, false)
}

func (m *Manager) Run(ctx context.Context, event discovery.Event) error {
	return m.start(ctx, event, true)
}

func (m *Manager) start(ctx context.Context, event discovery.Event, block bool) error {
	if err := event.Normalize(); err != nil {
		return err
	}
	if event.Channel == "" {
		return fmt.Errorf("event %s has no channel", event.ID)
	}

	key := event.ID
	m.mu.Lock()
	if m.active == nil {
		m.active = make(map[string]struct{})
	}
	if m.started == nil {
		m.started = make(map[string]struct{})
	}
	if _, ok := m.active[key]; ok {
		m.mu.Unlock()
		return nil
	}
	if _, ok := m.started[key]; ok {
		m.mu.Unlock()
		return nil
	}
	m.active[key] = struct{}{}
	m.started[key] = struct{}{}
	m.mu.Unlock()

	if err := os.MkdirAll(m.Config.Recording.Dir, 0o755); err != nil {
		m.finish(key)
		return err
	}

	outputPath := m.outputPath(event)
	args := m.streamlinkArgs(event, outputPath)
	if m.Config.Recording.DryRun {
		fmt.Fprintf(m.stdout(), "dry-run: %s %s\n", m.Config.Recording.StreamlinkPath, shellJoin(args))
		m.finish(key)
		return nil
	}

	cmd := exec.CommandContext(ctx, m.Config.Recording.StreamlinkPath, args...)
	cmd.Stdout = m.stdout()
	cmd.Stderr = m.stderr()

	fmt.Fprintf(m.stdout(), "recording: %s -> %s\n", event.TwitchURL, outputPath)
	run := func() error {
		err := cmd.Run()
		if err != nil {
			fmt.Fprintf(m.stderr(), "recording ended with error for %s: %v\n", event.ID, err)
		} else {
			fmt.Fprintf(m.stdout(), "recording finished for %s\n", event.ID)
		}
		m.finish(key)
		return err
	}
	if block {
		return run()
	}
	go func() {
		_ = run()
	}()
	return nil
}

func (m *Manager) due(now time.Time, event discovery.Event) bool {
	start := event.StartTime
	if now.Before(start.Add(-time.Duration(m.Config.Recording.StartWindowMinutes) * time.Minute)) {
		return false
	}
	if event.EndTime != nil && now.After(event.EndTime.Add(time.Duration(m.Config.Recording.KeepAfterEndMinutes)*time.Minute)) {
		return false
	}
	if event.EndTime == nil && now.After(start.Add(time.Duration(m.Config.Recording.RetryMinutes+m.Config.Recording.KeepAfterEndMinutes)*time.Minute)) {
		return false
	}
	return true
}

func (m *Manager) streamlinkArgs(event discovery.Event, outputPath string) []string {
	retryMax := 0
	if m.Config.Recording.RetryMinutes > 0 {
		retryMax = (m.Config.Recording.RetryMinutes*60 + m.Config.Recording.RetryStreamSeconds - 1) / m.Config.Recording.RetryStreamSeconds
	}
	return []string{
		"--retry-streams", strconv.Itoa(m.Config.Recording.RetryStreamSeconds),
		"--retry-max", strconv.Itoa(retryMax),
		"-o", outputPath,
		event.TwitchURL,
		m.Config.Recording.Quality,
	}
}

func (m *Manager) outputPath(event discovery.Event) string {
	name := strings.Join(cleanStrings([]string{
		event.Channel,
		event.StartTime.Format("20060102-150405"),
		event.Artist,
		event.Title,
	}), "-")
	if name == "" {
		name = event.ID
	}
	name = sanitizeFilename(name)
	if len(name) > 180 {
		name = name[:180]
	}
	return filepath.Join(m.Config.Recording.Dir, name+".ts")
}

func (m *Manager) finish(key string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.active, key)
}

func (m *Manager) stdout() io.Writer {
	if m.Stdout != nil {
		return m.Stdout
	}
	return os.Stdout
}

func (m *Manager) stderr() io.Writer {
	if m.Stderr != nil {
		return m.Stderr
	}
	return os.Stderr
}

func sanitizeFilename(value string) string {
	var b strings.Builder
	lastDash := false
	for _, r := range value {
		ok := unicode.IsLetter(r) || unicode.IsDigit(r) || r == '.' || r == '_' || r == '-'
		if ok {
			b.WriteRune(r)
			lastDash = false
			continue
		}
		if !lastDash {
			b.WriteByte('-')
			lastDash = true
		}
	}
	return strings.Trim(b.String(), "-._")
}

func cleanStrings(in []string) []string {
	out := make([]string, 0, len(in))
	for _, value := range in {
		value = strings.TrimSpace(value)
		if value != "" {
			out = append(out, value)
		}
	}
	return out
}

func shellJoin(args []string) string {
	quoted := make([]string, 0, len(args))
	for _, arg := range args {
		if strings.ContainsAny(arg, " \t\n\"'") {
			quoted = append(quoted, strconv.Quote(arg))
		} else {
			quoted = append(quoted, arg)
		}
	}
	return strings.Join(quoted, " ")
}
