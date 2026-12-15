# juke

Stream-only terminal music player for Windows. juke finds songs through YouTube Music, YouTube or SoundCloud search, resolves a fresh audio stream with `yt-dlp`, and hands it to `mpv` over a per-user named pipe (`\\.\pipe\juke-mpv-<username>`). Played tracks can also be downloaded into a local folder and played from there.

No account login or browser cookies are used. History, liked tracks, playlists, queue, config and the lyrics cache are plain JSON files under `%AppData%\juke`.

## Requirements

- Go 1.27+ (developed on Go 1.27.5)
- `mpv` on `PATH`
- `yt-dlp` on `PATH`
- Optional: `ffmpeg` on `PATH` if you download with `--format mp3|m4a|opus|flac`

## Build

```powershell
go mod download
go build -o juke.exe .
```

Dependencies from a fresh setup:

```powershell
go get github.com/charmbracelet/bubbletea@latest
go get github.com/charmbracelet/lipgloss@latest
go get github.com/charmbracelet/bubbles@latest
```

Run tests with:

```powershell
go test ./...
```

In PowerShell, run the built binary as `.\juke.exe` or install it on PATH with `go install .`.

## TUI

Start the interface with no arguments or with `tui`:

```powershell
juke
juke tui
```

There are seven views on the top bar: **Now**, **Search**, **Queue**, **Lib** (playlists/Liked/Downloads), **Hist**, **Lyrics** and **Setup**.

The now-playing strip shows a spinning record (or dots), a moving progress bar with playhead, and (when the visualizer is enabled) an animated beat equalizer strip. The **Now** view has a larger block equalizer. Tracks carry a `video` flag set when yt-dlp resolves a video source (YouTube/YouTube Music, Vimeo, or formats with video tracks). With `video_feel` set to `auto`, those video tracks get the retro CRT/VHS panel: framed equalizer, `PLAY`/`SP` OSD, tape timecode and shifting tracking noise. SoundCloud/audio-only tracks and local files stay in normal mode unless you set `video_feel` to `on`; `off` disables it everywhere.

Lyrics come from LRCLIB (free public API, no login). Synced LRC lyrics highlight and auto-scroll with playback; plain lyrics can be scrolled.

Repeat and shuffle persist in config: `m` cycles repeat (off → all → one), `z` toggles shuffle. When a track ends, juke auto-advances the queue, loops the queue with repeat-all, replays the track with repeat-one, or picks a random other item when shuffle is on.

### Hotkeys

| Key | Action |
| --- | --- |
| `1`–`7` | Switch view (Now, Search, Queue, Lib, Hist, Lyrics, Setup) |
| `/` | Open Search and focus the query box |
| `ctrl+s` / `S` | Cycle search source while typing / viewing results |
| `enter` | Search, play selection, or replay from history/library |
| `a` | Add selected Search suggestion to the queue |
| `d` | Remove selected queue item |
| `c` | Clear queue (Queue view) or history (History view) |
| `N` | New playlist (Library collections pane) |
| `x` | Delete selected user playlist (with confirm) |
| `P` | Add selected/current track to Liked, a playlist, or a new playlist |
| `l` | Toggle like on selected track or current track |
| `space` | Pause / resume |
| `s` | Stop |
| `n` / `p` | Next / previous track |
| `[` / `]` | Seek back / forward 5 seconds |
| `m` / `z` | Cycle repeat mode / toggle shuffle |
| `t` / `v` | Cycle color theme / cycle visualizer style |
| `tab`, `←`, `→` | Switch panes in Library |
| `r` | Reload config/local data, refetch lyrics on Lyrics tab |
| `q` / `ctrl+c` | Quit |

In **Setup** (`7`), use `↑/↓` to pick an option and `←/→` or `enter` to change it. Settings save to `config.json` immediately: Theme, Visualizer, Spinner, Retro video feel, Default source, Download format, Repeat, Shuffle, Download folder (opens a text input), and Color on/off. Setting Color off forces the monochrome theme.

## CLI

Every command is standalone and exits when done.

```powershell
# Play (query, YouTube/SoundCloud URL, or a local downloaded file)
juke play "daft punk veridis quo"
juke play --source soundcloud "lofi beats"
juke play "https://music.youtube.com/watch?v=..."

# Playlists and Liked
juke playlist list
juke playlist create "Road Trip"
juke playlist add "Road Trip" "some song"
juke playlist show "Road Trip"
juke playlist remove "Road Trip" 2          # 1-based index or text match
juke playlist import "Road Trip" "https://music.youtube.com/playlist?list=..."  # public playlist metadata via yt-dlp
juke playlist delete "Road Trip"
juke play --playlist "Road Trip"
juke play --liked

juke like                                   # like the current track
juke like "some song"                       # resolve metadata and like it
juke unlike 1                               # or: juke unlike "some song"
juke liked

# Queue
juke queue add "some song"
juke queue add --source youtube "some song"
juke queue list
juke queue remove 2
juke queue save "Road Trip"                 # save current queue as a playlist
juke queue clear
juke next
juke prev

# Playback modes and controls
juke repeat off                             # off | all | one | cycle
juke shuffle on                             # on | off | toggle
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

# Search and lyrics
juke search "lofi hip hop"
juke search --source soundcloud "lofi hip hop"
juke lyrics                                 # lyrics for the current track
juke lyrics "veridis quo daft punk"         # resolve metadata/search lyrics

# Download audio into the configured folder
juke download "veridis quo daft punk"
juke download --dir "D:\Music\Juke" --format mp3 "some song"

# Customization (also editable from the TUI Setup tab)
juke config show
juke config get theme
juke config set theme retro                 # neon | ocean | sunset | matrix | retro | mono
juke config set visualizer blocks           # bars | blocks | wave | off
juke config set spinner dots                # vinyl | dots | off
juke config set video_feel auto             # auto | on | off
juke config set default_source soundcloud   # auto | youtube-music | youtube | soundcloud
juke config set download_dir "D:\Music\Juke"
juke config set download_format mp3         # best | mp3 | m4a | opus | flac
juke config set repeat all
juke config set shuffle on
juke config set color on
juke config reset
juke config path
```

For `playlist add/remove` and `playlist import`, quote playlist names that contain spaces. `playlist import` reads metadata and durable watch/page URLs only; it does not download audio.

## Sources

- `youtube-music` — `music.youtube.com/search` suggestions (default for search)
- `youtube` — standard YouTube search
- `soundcloud` — SoundCloud search via `yt-dlp`'s `scsearch`
- `auto` — tries YouTube Music, then YouTube, then SoundCloud

Direct URLs for any site supported by `yt-dlp` work when passed to `play`, `queue add`, `playlist add`, or `download`. Playback source preference is stored in `default_source`; `--source` overrides it for one command.

## Local data

Data lives in `%AppData%\juke` (`os.UserConfigDir()/juke`):

- `config.json` — theme, visualizer, spinner, video_feel, sources, repeat/shuffle, download folder and format, color
- `history.json` — played tracks with `last_played` and `play_count`
- `liked.json` — Liked list
- `playlists.json` — user playlists
- `queue.json` — queue items, active index and now-playing metadata
- `lyrics-cache.json` — cached LRCLIB results (bounded)

Set `JUKE_DATA_DIR` to use a different directory. Downloaded audio goes to `download_dir` (default `%USERPROFILE%\Music\juke`); any audio files in that folder appear in the TUI **Lib → Downloads** collection and can be played directly with `juke play "<path>"`.

Only metadata and the durable `query` URL (or original search query, or local file path) are saved. Expiring stream URLs and request headers are never written to disk; they are resolved again by `yt-dlp` on each playback. Tracks are de-duplicated by normalized title and artist.

## Logs and troubleshooting

`mpv-debug.log` is created in the directory where you launch juke (mpv's stdout/stderr). Logs, log directories, compiled binaries and test artifacts are ignored by git (`*.log`, `mpv-debug.log`, `logs/`, `*.exe`, etc.), so they will not be committed.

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
- `yt-dlp` errors are printed to stderr. Test a search directly with `yt-dlp --dump-single-json "ytsearch1:your query"` or `scsearch1:your query` for SoundCloud.
- `juke reset` quits mpv, kills the tracked PID from `%TEMP%\juke-mpv-<user>.pid`, and removes the PID file. The next command starts a clean mpv.
- Transient `googlevideo.com` 403s are retried in `internal/player`; `internal/resolver` tries multiple yt-dlp client profiles and skips duplicate candidate URLs. If the named pipe is busy, the player retries briefly before giving up.
- Lyrics problems: `juke lyrics` prints the lookup/resolve error; try `juke lyrics "<song> <artist>"` or check network access to `lrclib.net`.

## Project layout

```
main.go                      entry point -> internal/cli
internal/cli                 non-interactive commands
internal/player              mpv process management, named pipe IPC, progress/seek
internal/resolver            yt-dlp stream resolution, multi-source search, playlist import
internal/playback            resolve/play orchestration, queue, repeat/shuffle, local files
internal/track               shared track metadata and formatting
internal/store               atomic JSON file helpers and data directory
internal/config              config.json defaults, validation and persistence
internal/history             playback history store
internal/playlist            playlists and Liked store
internal/queue               queue and now-playing store
internal/lyrics              LRCLIB client, LRC parser, lyrics cache
internal/download            yt-dlp audio downloads and Downloads folder scanning
internal/tui                 Bubble Tea interface, themes, visualizer, VHS mode, dashboard
```
