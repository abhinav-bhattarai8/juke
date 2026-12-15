# juke

Stream-only terminal music player for Windows. juke finds songs through YouTube Music search, resolves a fresh audio stream with `yt-dlp`, and hands it to `mpv` over a per-user named pipe (`\\.\pipe\juke-mpv-<username>`). Nothing is downloaded to disk, and no account login or browser cookies are used.

History, liked tracks, playlists and the queue are kept as plain JSON files under `%AppData%\juke`.

## Requirements

- Go 1.27+ (developed on Go 1.27.5)
- `mpv` on `PATH`
- `yt-dlp` on `PATH`

## Build

```powershell
go mod download
go build -o juke.exe .
```

If you are setting up dependencies from scratch:

```powershell
go get github.com/charmbracelet/bubbletea@latest
go get github.com/charmbracelet/lipgloss@latest
go get github.com/charmbracelet/bubbles@latest
```

Run the tests with:

```powershell
go test ./...
```

## TUI

Start the interactive interface with no arguments or with `tui`:

```powershell
juke
juke tui
```

The layout has five views on the top bar: **Now**, **Search**, **Queue**, **Library** and **History**. The now-playing strip shows a moving progress bar and playhead that follow `mpv`'s `time-pos` every second.

| Key | Action |
| --- | --- |
| `1`–`5` | Switch view (Now, Search, Queue, Library, History) |
| `/` | Open Search and focus the YouTube Music query box |
| `enter` | Search / play the selected track / play from history or library |
| `a` | Add the selected Search suggestion to the queue |
| `d` | Remove the selected item from the queue |
| `c` | Clear the queue (Queue view) or history (History view) |
| `space` | Pause / resume |
| `s` | Stop |
| `n` / `p` | Next / previous track in the queue |
| `[` / `]` | Seek back / forward 5 seconds |
| `l` | Toggle like on the selected track, or the currently playing track |
| `tab`, `←`, `→` | Switch panes in Library |
| `r` | Reload local data and mpv status |
| `q` / `ctrl+c` | Quit |

Search results come from `music.youtube.com/search`, with a normal YouTube search as fallback. Selecting a result resolves a fresh stream URL at play time.

## CLI

Every command is standalone and exits when done.

```powershell
# Play something directly (query or URL)
juke play "daft punk veridis quo"
juke play "https://music.youtube.com/watch?v=..."

# Playlists and Liked
juke playlist list
juke playlist create "Road Trip"
juke playlist add "Road Trip" "some song"
juke playlist show "Road Trip"
juke playlist remove "Road Trip" 2          # 1-based index or text match
juke playlist delete "Road Trip"
juke play --playlist "Road Trip"
juke play --liked

juke like                                   # like the current track
juke like "some song"                       # resolve metadata and like it
juke unlike 1                               # or: juke unlike "some song"
juke liked

# Queue
juke queue add "some song"
juke queue list
juke queue remove 2                         # 1-based index
juke queue clear
juke next
juke prev

# Playback controls
juke pause
juke stop
juke status                                 # includes a progress bar snapshot
juke seek +10                               # relative seconds
juke seek -5
juke seek 90                                # absolute seconds
juke reset                                  # quit mpv and clear tracked PID/pipe

# History
juke history                                # recent 20
juke history 50
juke history play 1                         # replay from history with a fresh stream
juke history clear

# YouTube Music suggestions
juke search "lofi hip hop"
```

For playlist add/remove, quote playlist names that contain spaces.

## Local data

Data lives in `%AppData%\juke` (`os.UserConfigDir()/juke`):

- `history.json` — played tracks with `last_played` and `play_count`
- `liked.json` — Liked list
- `playlists.json` — user playlists
- `queue.json` — queue items, active index and now-playing metadata

Set `JUKE_DATA_DIR` to use a different directory.

Only metadata and the durable `query` URL (or original search query) are saved. Expiring stream URLs and request headers are never written to disk; they are resolved again by `yt-dlp` on each playback. Tracks are de-duplicated by normalized title and artist.

## Logs and troubleshooting

`mpv-debug.log` is created in the directory where you launch juke (it is mpv's own stdout/stderr log). Logs, log directories, compiled binaries and test artifacts are ignored by git, so they will not be committed.

Read the last lines of the mpv log from PowerShell:

```powershell
Get-Content .\mpv-debug.log -Tail 80
```

Or from cmd:

```powershell
type mpv-debug.log
```

Other things to check:

- `juke status` — shows whether mpv is running, the current track and progress.
- `yt-dlp` errors are printed to stderr. You can test a search directly with `yt-dlp --dump-single-json "ytsearch1:your query"`.
- `juke reset` quits mpv, kills the tracked PID from `%TEMP%\juke-mpv-<user>.pid`, and removes the PID file. The next command starts a clean mpv.
- Transient `googlevideo.com` 403s are retried in `internal/player`; if a stream URL is slow, `internal/resolver` tries multiple yt-dlp client profiles and skips duplicate candidate URLs.
- If the named pipe is busy, the player retries briefly before giving up.

## Project layout

```
main.go                      entry point -> internal/cli
internal/cli                 non-interactive commands
internal/player              mpv process management, named pipe IPC, progress/seek
internal/resolver            yt-dlp stream resolution and YouTube Music search
internal/playback            resolve/play orchestration, queue and history updates
internal/track               shared track metadata and formatting
internal/store               atomic JSON file helpers and data directory
internal/history             playback history store
internal/playlist            playlists and Liked store
internal/queue               queue and now-playing store
internal/tui                 Bubble Tea interface
```
