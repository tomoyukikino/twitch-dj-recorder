# twitch-dj-recorder

AI-assisted Twitch recorder for DJ and electronic music streams.

The recorder separates the unreliable part from the reliable part:

- OpenAI web search finds candidate events for artists you care about.
- The local Go process records only due Twitch candidates with `streamlink`.
- By default, automatic recording is limited to known Twitch channels to avoid noisy false positives.

## Requirements

- Go 1.22+
- `streamlink`
- `ffmpeg` for optional remuxing after recording
- `OPENAI_API_KEY` when using discovery

On macOS:

```sh
brew install streamlink ffmpeg
```

## Setup

```sh
cp config.example.json config.json
$EDITOR config.json
export OPENAI_API_KEY=...
```

The example watches:

- `aiobahn`
- `原口沙輔` / `Sasuke Haraguchi`

and only auto-records known channels such as `mogra` unless `allow_unknown_channels` is enabled.

## Usage

Discover candidate events:

```sh
go run ./cmd/twitch-dj-recorder discover -config config.json
```

Watch saved events and start due recordings:

```sh
go run ./cmd/twitch-dj-recorder watch -config config.json
```

Run discovery and recording in one loop:

```sh
caffeinate -imsu go run ./cmd/twitch-dj-recorder run -config config.json
```

Record one channel immediately:

```sh
go run ./cmd/twitch-dj-recorder record-channel -config config.json mogra
```

Dry-run without starting `streamlink`:

```sh
go run ./cmd/twitch-dj-recorder watch -config config.json -dry-run -once
```

## Output

Recordings are written as `.ts` files because Twitch live HLS is naturally delivered as transport stream segments and `.ts` is resilient to interruption.

To remux a finished recording to MP4 without quality loss:

```sh
ffmpeg -i input.ts -map 0 -c copy -movflags +faststart output.mp4
```

## Notes

This is intended for personal time-shift viewing. DJ streams commonly include copyrighted music; do not redistribute recordings unless you have the rights to do so.
