package discovery

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/tomoyukikino/twitch-dj-recorder/internal/config"
)

type Client struct {
	HTTPClient *http.Client
}

func (c Client) Discover(ctx context.Context, cfg config.Config, now time.Time) ([]Event, error) {
	if err := cfg.ValidateForDiscovery(); err != nil {
		return nil, err
	}

	body, err := json.Marshal(openAIRequest(cfg, now))
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.Discovery.OpenAIBaseURL+"/responses", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(os.Getenv(cfg.Discovery.OpenAIAPIKeyEnv)))
	req.Header.Set("Content-Type", "application/json")

	httpClient := c.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 90 * time.Second}
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("openai responses API returned %s: %s", resp.Status, truncate(string(respBody), 800))
	}

	text, err := responseText(respBody)
	if err != nil {
		return nil, err
	}
	events, err := parseDiscoveredEvents(text)
	if err != nil {
		return nil, err
	}
	return events, nil
}

func openAIRequest(cfg config.Config, now time.Time) map[string]any {
	return map[string]any{
		"model": cfg.Discovery.Model,
		"tools": []map[string]any{
			{
				"type":                "web_search",
				"search_context_size": cfg.Discovery.SearchContextSize,
			},
		},
		"tool_choice": "required",
		"input": []map[string]string{
			{
				"role":    "system",
				"content": discoverySystemPrompt(),
			},
			{
				"role":    "user",
				"content": discoveryUserPrompt(cfg, now),
			},
		},
		"text": map[string]any{
			"format": map[string]any{
				"type": "json_object",
			},
		},
	}
}

func discoverySystemPrompt() string {
	return strings.TrimSpace(`
You find public Twitch livestream candidates for DJ and electronic music performances.
Return only JSON. Do not include markdown.
Prefer official or primary sources: venue schedules, artist announcements, Twitch schedule pages, event pages, and social posts.
Do not invent a Twitch channel or start time. If a Twitch channel is not reasonably supported, leave it empty.
Only include events that are live now or upcoming within the requested lookahead window.
`)
}

func discoveryUserPrompt(cfg config.Config, now time.Time) string {
	var artists []string
	for _, artist := range cfg.Artists {
		names := append([]string{artist.Name}, artist.Aliases...)
		artists = append(artists, strings.Join(cleanStrings(names), " / "))
	}

	return fmt.Sprintf(strings.TrimSpace(`
Current time: %s
Timezone: Asia/Tokyo
Lookahead: %d hours

Artists to watch:
%s

Known Twitch channels, if relevant:
%s

Find Twitch DJ/music livestream events involving these artists. Return JSON in this exact shape:
{
  "events": [
    {
      "artist": "artist name matched",
      "title": "event or stream title",
      "channel": "twitch channel login without URL, lowercase when known",
      "twitch_url": "https://www.twitch.tv/channel or empty",
      "start_time": "RFC3339 timestamp with timezone",
      "end_time": "RFC3339 timestamp with timezone or empty string",
      "confidence": 0.0,
      "source_urls": ["https://..."],
      "notes": "short reason this looks recordable"
    }
  ]
}

Confidence should be 0.8 or higher only when the artist, time, and Twitch channel are all supported by sources.
`), now.Format(time.RFC3339), cfg.Discovery.LookaheadHours, bulletList(artists), bulletList(cfg.KnownChannels))
}

func responseText(data []byte) (string, error) {
	var resp struct {
		Output []struct {
			Type    string `json:"type"`
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		} `json:"output"`
	}
	if err := json.Unmarshal(data, &resp); err != nil {
		return "", err
	}
	var parts []string
	for _, item := range resp.Output {
		if item.Type != "message" {
			continue
		}
		for _, content := range item.Content {
			if content.Type == "output_text" && content.Text != "" {
				parts = append(parts, content.Text)
			}
		}
	}
	text := strings.TrimSpace(strings.Join(parts, "\n"))
	if text == "" {
		return "", fmt.Errorf("response did not contain output_text")
	}
	return text, nil
}

func parseDiscoveredEvents(text string) ([]Event, error) {
	var raw struct {
		Events []struct {
			Artist     string   `json:"artist"`
			Title      string   `json:"title"`
			Channel    string   `json:"channel"`
			TwitchURL  string   `json:"twitch_url"`
			StartTime  string   `json:"start_time"`
			EndTime    string   `json:"end_time"`
			Confidence float64  `json:"confidence"`
			SourceURLs []string `json:"source_urls"`
			Notes      string   `json:"notes"`
		} `json:"events"`
	}
	if err := json.Unmarshal([]byte(text), &raw); err != nil {
		return nil, err
	}

	events := make([]Event, 0, len(raw.Events))
	for _, item := range raw.Events {
		start, err := parseTime(item.StartTime)
		if err != nil {
			return nil, fmt.Errorf("parse start_time %q: %w", item.StartTime, err)
		}
		var end *time.Time
		if strings.TrimSpace(item.EndTime) != "" {
			parsedEnd, err := parseTime(item.EndTime)
			if err != nil {
				return nil, fmt.Errorf("parse end_time %q: %w", item.EndTime, err)
			}
			end = &parsedEnd
		}
		event := Event{
			Artist:     item.Artist,
			Title:      item.Title,
			Channel:    item.Channel,
			TwitchURL:  item.TwitchURL,
			StartTime:  start,
			EndTime:    end,
			Confidence: item.Confidence,
			SourceURLs: item.SourceURLs,
			Notes:      item.Notes,
		}
		if err := event.Normalize(); err != nil {
			return nil, err
		}
		events = append(events, event)
	}
	return events, nil
}

func parseTime(value string) (time.Time, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return time.Time{}, fmt.Errorf("empty time")
	}
	if t, err := time.Parse(time.RFC3339, value); err == nil {
		return t, nil
	}
	return time.Parse("2006-01-02T15:04:05-07:00", value)
}

func bulletList(items []string) string {
	items = cleanStrings(items)
	if len(items) == 0 {
		return "- none"
	}
	var b strings.Builder
	for _, item := range items {
		b.WriteString("- ")
		b.WriteString(item)
		b.WriteByte('\n')
	}
	return strings.TrimRight(b.String(), "\n")
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "..."
}
