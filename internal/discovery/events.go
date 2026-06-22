package discovery

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/tomoyukikino/twitch-dj-recorder/internal/config"
)

type Event struct {
	ID         string     `json:"id"`
	Artist     string     `json:"artist"`
	Title      string     `json:"title"`
	Channel    string     `json:"channel"`
	TwitchURL  string     `json:"twitch_url"`
	StartTime  time.Time  `json:"start_time"`
	EndTime    *time.Time `json:"end_time,omitempty"`
	Confidence float64    `json:"confidence"`
	SourceURLs []string   `json:"source_urls"`
	Notes      string     `json:"notes,omitempty"`
}

func (e *Event) Normalize() error {
	e.Artist = strings.TrimSpace(e.Artist)
	e.Title = strings.TrimSpace(e.Title)
	e.Channel = config.NormalizeChannel(e.Channel)
	e.TwitchURL = strings.TrimSpace(e.TwitchURL)
	if e.Channel == "" && e.TwitchURL != "" {
		e.Channel = config.NormalizeChannel(e.TwitchURL)
	}
	if e.TwitchURL == "" && e.Channel != "" {
		e.TwitchURL = "https://www.twitch.tv/" + e.Channel
	}
	if e.StartTime.IsZero() {
		return errors.New("start_time is required")
	}
	if e.Confidence < 0 {
		e.Confidence = 0
	}
	if e.Confidence > 1 {
		e.Confidence = 1
	}
	e.SourceURLs = cleanStrings(e.SourceURLs)
	if e.ID == "" {
		e.ID = e.ComputeID()
	}
	return nil
}

func (e Event) ComputeID() string {
	h := sha1.Sum([]byte(strings.Join([]string{
		strings.ToLower(e.Artist),
		strings.ToLower(e.Title),
		strings.ToLower(e.Channel),
		e.StartTime.UTC().Format(time.RFC3339),
	}, "\x00")))
	return hex.EncodeToString(h[:8])
}

func LoadEvents(path string) ([]Event, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return nil, nil
	}

	var wrapper struct {
		Events []Event `json:"events"`
	}
	if err := json.Unmarshal(data, &wrapper); err == nil && wrapper.Events != nil {
		return normalizeEvents(wrapper.Events)
	}

	var events []Event
	if err := json.Unmarshal(data, &events); err != nil {
		return nil, err
	}
	return normalizeEvents(events)
}

func SaveEvents(path string, events []Event) error {
	events, err := normalizeEvents(events)
	if err != nil {
		return err
	}
	sortEvents(events)

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(struct {
		Events []Event `json:"events"`
	}{Events: events}, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return os.WriteFile(path, data, 0o644)
}

func MergeEvents(existing, incoming []Event) []Event {
	byID := make(map[string]Event, len(existing)+len(incoming))
	for _, event := range existing {
		_ = event.Normalize()
		if event.ID != "" {
			byID[event.ID] = event
		}
	}
	for _, event := range incoming {
		_ = event.Normalize()
		if event.ID == "" {
			continue
		}
		old, ok := byID[event.ID]
		if ok && old.Confidence > event.Confidence {
			event.Confidence = old.Confidence
		}
		byID[event.ID] = event
	}

	out := make([]Event, 0, len(byID))
	for _, event := range byID {
		out = append(out, event)
	}
	sortEvents(out)
	return out
}

func FilterRecordable(events []Event, cfg config.Config) []Event {
	allowed := config.KnownChannelSet(cfg.KnownChannels)
	out := make([]Event, 0, len(events))
	for _, event := range events {
		if err := event.Normalize(); err != nil {
			continue
		}
		if event.Confidence < cfg.Discovery.MinConfidence {
			continue
		}
		if event.Channel == "" {
			continue
		}
		if cfg.Discovery.AllowedChannelsOnly && !cfg.Recording.AllowUnknownChannels {
			if _, ok := allowed[event.Channel]; !ok {
				continue
			}
		}
		out = append(out, event)
	}
	return out
}

func normalizeEvents(events []Event) ([]Event, error) {
	out := make([]Event, 0, len(events))
	for _, event := range events {
		if err := event.Normalize(); err != nil {
			return nil, fmt.Errorf("event %q: %w", event.Title, err)
		}
		out = append(out, event)
	}
	return out, nil
}

func sortEvents(events []Event) {
	sort.Slice(events, func(i, j int) bool {
		if events[i].StartTime.Equal(events[j].StartTime) {
			return events[i].ID < events[j].ID
		}
		return events[i].StartTime.Before(events[j].StartTime)
	})
}

func cleanStrings(in []string) []string {
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, value := range in {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	return out
}
