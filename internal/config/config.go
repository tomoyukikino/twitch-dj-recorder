package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

type Config struct {
	Artists       []Artist        `json:"artists"`
	KnownChannels []string        `json:"known_channels"`
	Discovery     DiscoveryConfig `json:"discovery"`
	Recording     RecordingConfig `json:"recording"`
	State         StateConfig     `json:"state"`
}

type Artist struct {
	Name    string   `json:"name"`
	Aliases []string `json:"aliases"`
}

type DiscoveryConfig struct {
	Enabled             bool    `json:"enabled"`
	Model               string  `json:"model"`
	IntervalMinutes     int     `json:"interval_minutes"`
	LookaheadHours      int     `json:"lookahead_hours"`
	MinConfidence       float64 `json:"min_confidence"`
	AllowedChannelsOnly bool    `json:"allowed_channels_only"`
	SearchContextSize   string  `json:"search_context_size"`
	OpenAIAPIKeyEnv     string  `json:"openai_api_key_env"`
	OpenAIBaseURL       string  `json:"openai_base_url"`
}

type RecordingConfig struct {
	Dir                  string `json:"dir"`
	Quality              string `json:"quality"`
	StreamlinkPath       string `json:"streamlink_path"`
	CheckIntervalSeconds int    `json:"check_interval_seconds"`
	StartWindowMinutes   int    `json:"start_window_minutes"`
	RetryStreamSeconds   int    `json:"retry_stream_seconds"`
	RetryMinutes         int    `json:"retry_minutes"`
	KeepAfterEndMinutes  int    `json:"keep_after_end_minutes"`
	AllowUnknownChannels bool   `json:"allow_unknown_channels"`
	DryRun               bool   `json:"dry_run"`
}

type StateConfig struct {
	EventsPath string `json:"events_path"`
}

func Load(path string) (Config, error) {
	cfg := Defaults()
	if path == "" {
		return cfg, nil
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, err
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return Config{}, err
	}
	if err := cfg.Normalize(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func Defaults() Config {
	return Config{
		Discovery: DiscoveryConfig{
			Enabled:             true,
			Model:               "gpt-5.5",
			IntervalMinutes:     360,
			LookaheadHours:      168,
			MinConfidence:       0.8,
			AllowedChannelsOnly: true,
			SearchContextSize:   "low",
			OpenAIAPIKeyEnv:     "OPENAI_API_KEY",
			OpenAIBaseURL:       "https://api.openai.com/v1",
		},
		Recording: RecordingConfig{
			Dir:                  "~/Movies/twitch",
			Quality:              "best",
			StreamlinkPath:       "streamlink",
			CheckIntervalSeconds: 60,
			StartWindowMinutes:   15,
			RetryStreamSeconds:   60,
			RetryMinutes:         180,
			KeepAfterEndMinutes:  60,
		},
		State: StateConfig{
			EventsPath: "events.json",
		},
	}
}

func (c *Config) Normalize() error {
	if c.Discovery.Model == "" {
		c.Discovery.Model = Defaults().Discovery.Model
	}
	if c.Discovery.IntervalMinutes <= 0 {
		c.Discovery.IntervalMinutes = Defaults().Discovery.IntervalMinutes
	}
	if c.Discovery.LookaheadHours <= 0 {
		c.Discovery.LookaheadHours = Defaults().Discovery.LookaheadHours
	}
	if c.Discovery.MinConfidence <= 0 {
		c.Discovery.MinConfidence = Defaults().Discovery.MinConfidence
	}
	if c.Discovery.SearchContextSize == "" {
		c.Discovery.SearchContextSize = Defaults().Discovery.SearchContextSize
	}
	if c.Discovery.OpenAIAPIKeyEnv == "" {
		c.Discovery.OpenAIAPIKeyEnv = Defaults().Discovery.OpenAIAPIKeyEnv
	}
	if c.Discovery.OpenAIBaseURL == "" {
		c.Discovery.OpenAIBaseURL = Defaults().Discovery.OpenAIBaseURL
	}
	c.Discovery.OpenAIBaseURL = strings.TrimRight(c.Discovery.OpenAIBaseURL, "/")

	if c.Recording.Dir == "" {
		c.Recording.Dir = Defaults().Recording.Dir
	}
	dir, err := ExpandPath(c.Recording.Dir)
	if err != nil {
		return fmt.Errorf("recording dir: %w", err)
	}
	c.Recording.Dir = dir

	if c.Recording.Quality == "" {
		c.Recording.Quality = Defaults().Recording.Quality
	}
	if c.Recording.StreamlinkPath == "" {
		c.Recording.StreamlinkPath = Defaults().Recording.StreamlinkPath
	}
	if c.Recording.CheckIntervalSeconds <= 0 {
		c.Recording.CheckIntervalSeconds = Defaults().Recording.CheckIntervalSeconds
	}
	if c.Recording.StartWindowMinutes < 0 {
		c.Recording.StartWindowMinutes = Defaults().Recording.StartWindowMinutes
	}
	if c.Recording.RetryStreamSeconds <= 0 {
		c.Recording.RetryStreamSeconds = Defaults().Recording.RetryStreamSeconds
	}
	if c.Recording.KeepAfterEndMinutes < 0 {
		c.Recording.KeepAfterEndMinutes = Defaults().Recording.KeepAfterEndMinutes
	}

	if c.State.EventsPath == "" {
		c.State.EventsPath = Defaults().State.EventsPath
	}
	eventsPath, err := ExpandPath(c.State.EventsPath)
	if err != nil {
		return fmt.Errorf("events path: %w", err)
	}
	c.State.EventsPath = eventsPath

	for i := range c.KnownChannels {
		c.KnownChannels[i] = NormalizeChannel(c.KnownChannels[i])
	}
	return nil
}

func (c Config) ValidateForDiscovery() error {
	if len(c.Artists) == 0 {
		return errors.New("artists is empty")
	}
	if strings.TrimSpace(os.Getenv(c.Discovery.OpenAIAPIKeyEnv)) == "" {
		return fmt.Errorf("%s is not set", c.Discovery.OpenAIAPIKeyEnv)
	}
	return nil
}

func ExpandPath(path string) (string, error) {
	if path == "" {
		return "", nil
	}
	if strings.HasPrefix(path, "~") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		switch {
		case path == "~":
			path = home
		case strings.HasPrefix(path, "~/"):
			path = filepath.Join(home, strings.TrimPrefix(path, "~/"))
		default:
			return "", fmt.Errorf("unsupported home path %q on %s", path, runtime.GOOS)
		}
	}
	path = os.ExpandEnv(path)
	return filepath.Clean(path), nil
}

func NormalizeChannel(channel string) string {
	channel = strings.TrimSpace(channel)
	channel = strings.TrimPrefix(channel, "https://www.twitch.tv/")
	channel = strings.TrimPrefix(channel, "https://twitch.tv/")
	channel = strings.Trim(channel, "/")
	return strings.ToLower(channel)
}

func KnownChannelSet(channels []string) map[string]struct{} {
	set := make(map[string]struct{}, len(channels))
	for _, channel := range channels {
		channel = NormalizeChannel(channel)
		if channel != "" {
			set[channel] = struct{}{}
		}
	}
	return set
}
