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

The **Now** screen is a single big player: spinning record art, a scrolling marquee title when it is too long, artist, status badges, a moving progress bar with playhead, and *one* visualization — whichever style you picked (bars, blocks, wave, dots, or spectrum). There is no separate player strip or visualizer repeated on top of every screen. Tracks resolved from video sources carry a small `video` badge and can be watched with `V` (or `juke watch`). Every rendered line is ANSI-safely clamped and padded to a fixed width with a right margin, so long titles, search scrolling and side-by-side panes do not wrap, ghost or shift.

**Look and feel:** `ui_style` supports `classic` (thin separators), `glass` (rounded framed panel), `double` (double-line framed panel), and `minimal` (frameless, extra breathing room). `background` animates an ASCII scene behind the Now player card: `stars`, `rain`, `matrix`, `aurora`, `plasma`, `synthwave`, `snow`, `fireflies`, or `nebula` (`off` disables). `accent` accepts any `#RRGGBB` color; `hue_shift`, `saturation`, and `brightness` rotate/adjust every color in the active theme so you can slide an existing style into your own palette.

**Side-by-side view:** press `\` to open a second pane next to the current one (defaults to Lyrics beside Now, or Now beside any other view). Press `w` to switch focus between panes and `1`–`7` to change the focused pane's view — for example Now + Lyrics, Library + Queue, or Search + Playlist. Press `\` again to close it. On narrow terminals the focused view takes the full width. Both panes render at fixed-width, ANSI-safe line lengths so scrolling and lyrics updates stay stable. Backgrounds are drawn on the single-pane Now view; glass framing works in single and split views.

Lyrics come from LRCLIB (free public API, no login). Synced LRC lyrics highlight and auto-scroll with playback in a full view or in a split pane; plain lyrics can be scrolled.

Repeat and shuffle persist in config: `m` cycles repeat (off → all → one), `z` toggles shuffle. When a track ends, juke auto-advances the queue, loops the queue with repeat-all, replays the track with repeat-one, or picks a random other item when shuffle is on.

### Hotkeys

| Key | Action |
| --- | --- |
| `1`–`7` | Switch the focused view (Now, Search, Queue, Lib, Hist, Lyrics, Setup) |
| `\` / `w` | Toggle side-by-side panes / switch focus between panes |
| `/` | Open Search and focus the query box |
| `ctrl+s` / `S` | Cycle search source while typing / viewing results |
| `enter` | Search, play selection, or replay from history/library |
| `a` | Add selected Search suggestion to the queue |
| `d` | Remove selected queue item |
| `c` | Clear queue (Queue view) or history (History view) |
| `N` | New playlist (Library collections pane) |
| `x` | In Library: delete selected user playlist (collections pane) or remove selected track from a playlist/Liked (tracks pane) |
| `P` | Add selected/current track to Liked, a playlist, or a new playlist |
| `l` | Toggle like on selected track or current track |
| `D` | Download selected/current track into the configured folder |
| `V` | Play selected/current YouTube/video track as real video in the terminal |
| `space` | Pause / resume |
| `s` | Stop |
| `n` / `p` | Next / previous track |
| `[` / `]` | Seek back / forward 5 seconds |
| `m` / `z` | Cycle repeat mode / toggle shuffle |
| `t` / `v` | Cycle color theme / cycle visualizer style |
| `tab`, `←`, `→` | Switch panes in Library |
| `r` | Reload config/local data, refetch lyrics on Lyrics tab |
| `q` / `ctrl+c` | Quit |

In **Setup** (`7`), use `↑/↓` to pick an option and `←/→` or `enter` to change it, with a live preview of the spinner, visualizer and theme swatches. Settings save to `config.json` immediately: Theme, Visualizer, Spinner, Video output, UI style (classic/glass/double/minimal), Background (off/stars/rain/matrix/aurora/plasma/synthwave/snow/fireflies/nebula), Accent color (hex or default), Hue shift (15° steps), Saturation (10% steps), Brightness (10% steps), Default source, Download format, Repeat, Shuffle, Download folder (text input), and Color on/off. Setting Color off forces the monochrome theme.

### Customization at a glance

- **Themes:** `neon`, `ocean`, `sunset`, `matrix`, `retro`, `dracula`, `gruvbox`, `nord`, `midnight`, `sakura`, `ember`, `mono`; `mono` also turns on automatically when `color` is off.
- **Color sliders:** `hue_shift` (0–359°, wraps), `saturation` (0–200%, 0 = grayscale), `brightness` (40–200%) transform the active theme palette and custom accent in HSL space, so any theme can be shifted to a different mood.
- **Accent color:** any hex color (`#00E5FF`, `#FF4F81`, ...) overrides accent, brand, selected row and panel border colors.
- **UI style:** `classic` uses thin divider lines; `glass` wraps the body (including split panes) in a rounded colored panel and puts the Now player in a rounded card when a background is active; `double` uses a double-line frame; `minimal` removes the separator lines for a clean frameless look.
- **Backgrounds:** animated ASCII patterns behind the Now player card — `stars` (twinkling field), `rain` (falling trails), `matrix` (binary rain), `aurora` (drifting waves), `plasma` (colored interference), `synthwave` (horizon grid), `snow` (drifting flakes), `fireflies` (floating lights), `nebula` (soft colored clouds); `off` disables it.
- **Visualizers:** `bars`, `blocks`, `wave`, `dots`, `spectrum`, `off`.
- **Spinners:** `vinyl`, `dots`, `tape`, `off`.
- **Video output:** `auto` / `gpu` (visible mpv video window managed over IPC); `juke watch --vo=tct` is available as an optional CLI-only terminal renderer.

### Video playback (mpv window managed by the app)

Video playback resolves the actual YouTube video and audio streams with yt-dlp. YouTube serves separate DASH video-only and audio-only URLs; juke passes the video URL to mpv and loads the audio URL via `--audio-file`, so both play together without downloading or merging.

In the TUI, select or play a YouTube/video track and press `V`. juke resolves the video with preflight validation (rejecting 403 streams and trying the next yt-dlp client profile automatically), pauses the background audio stream, opens a managed mpv video window (`--vo=gpu`) with its own IPC pipe, and keeps the TUI running. Because audio is paused rather than stopped, closing or finishing the video resumes audio at its saved position without re-resolving. The Now view switches to a **VIDEO PLAYING IN MPV** card with live playback state and progress. Controls inside the app:

- `space` — pause/resume the video
- `[` / `]` — seek back/forward 5 seconds
- `V`, `Esc` or `s` — close the video window and return to the TUI
- `q` — quit juke and close the video window
- Closing the mpv window directly or letting the video finish also returns cleanly

mpv's window is launched with `--focus-on=never` so terminal keys keep working; closing is handled over IPC (with a process-kill fallback so the window never hangs around). Video logs go to `mpv-video-debug.log` in the launch directory (ignored by git like the other logs).

```powershell
juke watch "some music video"
juke watch --source youtube "some music video"
juke watch --vo=tct "some music video"      # optional terminal rendering (CLI only)
```

`juke play --source youtube "some music video"` also opens the actual video automatically; add `--audio` to keep it audio-only in the background player. `juke play --watch "..."` forces video for any source. `video_output` defaults to `auto`/`gpu` (visible mpv window); `--vo=tct` is available directly on `juke watch` if your terminal supports true-color terminal output.

## CLI

Every command is standalone and exits when done.

```powershell
# Play (query, YouTube/SoundCloud URL, or a local downloaded file)
juke play "daft punk veridis quo"
juke play --source soundcloud "lofi beats"
juke play --source youtube "some music video"   # shows actual video; add --audio for audio-only
juke play "https://music.youtube.com/watch?v=..."

# Playlists and Liked
juke playlist list
juke playlist create "Road Trip"
juke playlist add "Road Trip" "some song"
juke playlist add "Road Trip" --current     # save the currently playing streamed track
juke playlist show "Road Trip"
juke playlist remove "Road Trip" 2          # 1-based index or text match
juke playlist remove Liked 1                # remove a track from Liked (or: juke unlike 1)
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
juke queue add --current                   # add the currently playing track to the queue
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

# Download audio into the configured folder (also D in the TUI)
juke download "veridis quo daft punk"
juke download --dir "D:\Music\Juke" --format mp3 "some song"

# Play the actual video in the terminal (YouTube/video sources)
juke watch "some music video"
juke watch --vo=tct "some music video"      # optional true-color terminal output

# Customization (also editable from the TUI Setup tab)
juke config show
juke config get theme
juke config set theme retro                 # neon | ocean | sunset | matrix | retro | dracula | gruvbox | nord | mono
juke config set visualizer spectrum         # bars | blocks | wave | dots | spectrum | off
juke config set spinner tape                # vinyl | dots | tape | off
juke config set video_output auto           # auto/gpu = mpv window (default)
juke config set ui_style glass              # classic | glass | double | minimal
juke config set background aurora           # off | stars | rain | matrix | aurora | plasma | synthwave | snow | fireflies | nebula
juke config set accent "#FF4F81"            # any #RRGGBB, or "default"
juke config set hue_shift 35                # rotate theme hue in degrees (0-359)
juke config set saturation 120              # 0-200 % (0 = grayscale)
juke config set brightness 110              # 40-200 %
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

- `config.json` — theme, accent, hue_shift/saturation/brightness, ui_style, background, visualizer, spinner, video_output, sources, repeat/shuffle, download folder and format, color
- `history.json` — played tracks with `last_played` and `play_count`
- `liked.json` — Liked list
- `playlists.json` — user playlists
- `queue.json` — queue items, active index and now-playing metadata
- `lyrics-cache.json` — cached LRCLIB results (bounded)

Set `JUKE_DATA_DIR` to use a different directory. Downloaded audio goes to `download_dir` (default `%USERPROFILE%\Music\juke`); any audio files in that folder appear in the TUI **Lib → Downloads** collection and can be played directly with `juke play "<path>"`.

Only metadata and the durable `query` URL (or original search query, or local file path) are saved. Expiring stream URLs and request headers are never written to disk; they are resolved again by `yt-dlp` on each playback. Tracks are de-duplicated by normalized title and artist.

## Logs and troubleshooting

`mpv-debug.log` (audio mpv) and `mpv-video-debug.log` (managed video mpv) are created in the directory where you launch juke. Logs, log directories, compiled binaries and test artifacts are ignored by git (`*.log`, `mpv-debug.log`, `logs/`, `*.exe`, etc.), so they will not be committed.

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
internal/video               managed mpv video window session over IPC
internal/tui                 Bubble Tea interface, big player, split panes, visualizers, backgrounds, glass look, dashboard
```
