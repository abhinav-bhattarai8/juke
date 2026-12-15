// Package cli implements juke's non-interactive command-line interface. Every
// subcommand is standalone and exits cleanly; running `juke` with no arguments
// (or `juke tui`) launches the Bubble Tea interface instead.
package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"juke/internal/config"
	"juke/internal/download"
	"juke/internal/history"
	"juke/internal/lyrics"
	"juke/internal/playback"
	"juke/internal/player"
	"juke/internal/playlist"
	"juke/internal/queue"
	"juke/internal/resolver"
	"juke/internal/store"
	"juke/internal/track"
	"juke/internal/tui"
)

// Run executes a juke subcommand and returns the process exit code.
func Run(args []string) int {
	if len(args) == 0 {
		return runTUI()
	}

	sub := strings.ToLower(strings.TrimSpace(args[0]))
	rest := args[1:]

	switch sub {
	case "tui":
		return runTUI()
	case "play":
		return cmdPlay(rest)
	case "queue":
		return cmdQueue(rest)
	case "next":
		return cmdNext()
	case "prev":
		return cmdPrev()
	case "pause":
		return cmdPause()
	case "stop":
		return cmdStop()
	case "status":
		return cmdStatus()
	case "seek":
		return cmdSeek(rest)
	case "reset":
		return cmdReset()
	case "history":
		return cmdHistory(rest)
	case "like":
		return cmdLike(rest)
	case "unlike":
		return cmdUnlike(rest)
	case "liked":
		return cmdLiked()
	case "playlist":
		return cmdPlaylist(rest)
	case "repeat":
		return cmdRepeat(rest)
	case "shuffle":
		return cmdShuffle(rest)
	case "search":
		return cmdSearch(rest)
	case "lyrics":
		return cmdLyrics(rest)
	case "download":
		return cmdDownload(rest)
	case "watch", "video":
		return cmdWatch(rest)
	case "config":
		return cmdConfig(rest)
	case "help", "-h", "--help":
		printUsage()
		return 0
	default:
		fmt.Fprintf(os.Stderr, "Unknown command %q\n\n", args[0])
		printUsage()
		return 1
	}
}

func runTUI() int {
	if err := tui.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "TUI error: %v\n", err)
		return 1
	}
	return 0
}

// --- play ------------------------------------------------------------------

// extractSourceFlag pulls an optional --source/-s flag out of args. It returns
// the normalized source (empty if none was supplied) and the remaining args.
func extractSourceFlag(args []string) (source string, rest []string, err error) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--source" || a == "-s":
			if i+1 >= len(args) {
				return "", nil, errors.New("--source requires a value")
			}
			source = args[i+1]
			i++
		case strings.HasPrefix(a, "--source="):
			source = strings.TrimPrefix(a, "--source=")
		default:
			rest = append(rest, a)
		}
	}
	if source != "" {
		if !resolver.ValidSource(source) {
			return "", nil, fmt.Errorf("unknown source %q (valid: %s)", source, strings.Join(resolver.SourceChoices, ", "))
		}
		source = resolver.NormalizeSource(source)
	}
	return source, rest, nil
}

func cmdPlay(args []string) int {
	watch := false
	audioOnly := false
	cleanArgs := make([]string, 0, len(args))
	for _, a := range args {
		switch a {
		case "--watch", "--video":
			watch = true
		case "--audio":
			audioOnly = true
		default:
			cleanArgs = append(cleanArgs, a)
		}
	}
	source, filtered, err := extractSourceFlag(cleanArgs)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Play error: %v\n", err)
		return 1
	}
	if len(filtered) == 0 {
		fmt.Fprintln(os.Stderr, "Usage: juke play [--source auto|youtube-music|youtube|soundcloud] [--watch|--audio] <query or URL> | --playlist <name> | --liked")
		return 1
	}
	// Playing with source=youtube shows the actual video (falling back from
	// terminal tct to an mpv window). --audio forces background audio playback.
	wantsVideo := watch || (source == "youtube" && !audioOnly)
	if wantsVideo && !strings.HasPrefix(filtered[0], "-") {
		watchArgs := make([]string, 0, len(filtered)+2)
		if source != "" {
			watchArgs = append(watchArgs, "--source", source)
		}
		watchArgs = append(watchArgs, filtered...)
		return cmdWatch(watchArgs)
	}
	if watch && strings.HasPrefix(filtered[0], "-") {
		fmt.Fprintln(os.Stderr, "Play error: --watch cannot be combined with playlist options")
		return 1
	}

	mgr := playback.New()
	if source != "" {
		mgr.Source = source
	}

	switch {
	case filtered[0] == "--liked" || filtered[0] == "-l":
		return playNamedPlaylist(mgr, playlist.LikedName)
	case filtered[0] == "--playlist" || filtered[0] == "-p":
		if len(filtered) < 2 {
			fmt.Fprintln(os.Stderr, "Usage: juke play --playlist <name>")
			return 1
		}
		return playNamedPlaylist(mgr, strings.Join(filtered[1:], " "))
	case strings.HasPrefix(filtered[0], "--playlist="):
		name := strings.TrimSpace(strings.TrimPrefix(filtered[0], "--playlist="))
		if name == "" {
			fmt.Fprintln(os.Stderr, "Usage: juke play --playlist=<name>")
			return 1
		}
		return playNamedPlaylist(mgr, name)
	}

	query := strings.Join(filtered, " ")
	fmt.Printf("Searching & resolving stream for %q...\n", query)
	trk, err := mgr.PlayQuery(context.Background(), query)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Playback error: %v\n", err)
		return 1
	}
	fmt.Printf("Playing: %s\n", trk.DisplayName())
	return 0
}

func playNamedPlaylist(mgr *playback.Manager, name string) int {
	trk, err := mgr.PlayList(context.Background(), name, 0)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Playback error: %v\n", err)
		return 1
	}
	fmt.Printf("Playing playlist %q: %s\n", name, trk.DisplayName())
	return 0
}

// --- queue -----------------------------------------------------------------

func cmdQueue(args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "Usage: juke queue add [--source <src>] <query or URL> | list | remove <index> | save <playlist> | clear")
		return 1
	}
	action := strings.ToLower(strings.TrimSpace(args[0]))
	rest := args[1:]

	switch action {
	case "add":
		source, filtered, srcErr := extractSourceFlag(rest)
		if srcErr != nil {
			fmt.Fprintf(os.Stderr, "Queue error: %v\n", srcErr)
			return 1
		}
		if len(filtered) == 0 {
			fmt.Fprintln(os.Stderr, "Usage: juke queue add [--source <src>] <query or URL>")
			return 1
		}
		query := strings.Join(filtered, " ")
		var trk track.Track
		if query == "--current" || query == "--now" {
			st, err := queue.Load()
			if err != nil {
				fmt.Fprintf(os.Stderr, "Queue error: %v\n", err)
				return 1
			}
			if st.NowPlaying == nil {
				fmt.Fprintln(os.Stderr, "Queue error: nothing is playing")
				return 1
			}
			trk = *st.NowPlaying
		} else {
			fmt.Printf("Resolving metadata for %q...\n", query)
			mgr := playback.New()
			if source != "" {
				mgr.Source = source
			}
			resolved, err := mgr.ResolveMetadata(context.Background(), query)
			if err != nil {
				fmt.Fprintf(os.Stderr, "Resolve error: %v\n", err)
				return 1
			}
			trk = resolved
		}
		pos, err := queue.Add(trk)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Queue error: %v\n", err)
			return 1
		}
		fmt.Printf("Queued #%d: %s\n", pos, trk.DisplayName())
		return 0

	case "list", "ls":
		st, err := queue.Load()
		if err != nil {
			fmt.Fprintf(os.Stderr, "Queue error: %v\n", err)
			return 1
		}
		if len(st.Items) == 0 {
			fmt.Println("Queue is empty.")
			return 0
		}
		for i, trk := range st.Items {
			marker := "  "
			if i == st.Index {
				marker = "▶ "
			}
			fmt.Printf("%s%2d. %s%s\n", marker, i+1, trk.DisplayName(), durationSuffix(trk))
		}
		return 0

	case "remove", "rm":
		if len(rest) == 0 {
			fmt.Fprintln(os.Stderr, "Usage: juke queue remove <index>")
			return 1
		}
		n, err := strconv.Atoi(strings.TrimSpace(rest[0]))
		if err != nil || n < 1 {
			fmt.Fprintf(os.Stderr, "Invalid queue index %q (use a 1-based number from `juke queue list`)\n", rest[0])
			return 1
		}
		st, err := queue.Load()
		if err != nil {
			fmt.Fprintf(os.Stderr, "Queue error: %v\n", err)
			return 1
		}
		if n > len(st.Items) {
			fmt.Fprintf(os.Stderr, "Queue index %d out of range (1-%d)\n", n, len(st.Items))
			return 1
		}
		removed := st.Items[n-1]
		if err := queue.Remove(n - 1); err != nil {
			fmt.Fprintf(os.Stderr, "Queue error: %v\n", err)
			return 1
		}
		fmt.Printf("Removed from queue: %s\n", removed.DisplayName())
		return 0

	case "save":
		name := strings.TrimSpace(strings.Join(rest, " "))
		if name == "" {
			fmt.Fprintln(os.Stderr, "Usage: juke queue save <playlist name>")
			return 1
		}
		st, err := queue.Load()
		if err != nil {
			fmt.Fprintf(os.Stderr, "Queue error: %v\n", err)
			return 1
		}
		if len(st.Items) == 0 {
			fmt.Fprintln(os.Stderr, "Queue is empty; nothing to save.")
			return 1
		}
		if strings.EqualFold(name, playlist.LikedName) {
			added := 0
			for _, trk := range st.Items {
				ok, err := playlist.Like(trk)
				if err != nil {
					fmt.Fprintf(os.Stderr, "Like error: %v\n", err)
					return 1
				}
				if ok {
					added++
				}
			}
			fmt.Printf("Saved %d queue track(s) to Liked (%d already present)\n", added, len(st.Items)-added)
			return 0
		}
		if _, err := playlist.Get(name); errors.Is(err, playlist.ErrNotFound) {
			if err := playlist.Create(name); err != nil {
				fmt.Fprintf(os.Stderr, "Playlist error: %v\n", err)
				return 1
			}
		} else if err != nil {
			fmt.Fprintf(os.Stderr, "Playlist error: %v\n", err)
			return 1
		}
		added, err := playlist.AddTracks(name, st.Items)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Playlist error: %v\n", err)
			return 1
		}
		fmt.Printf("Saved queue to playlist %q: %d added, %d already present\n", name, added, len(st.Items)-added)
		return 0

	case "clear":
		if err := queue.Clear(); err != nil {
			fmt.Fprintf(os.Stderr, "Queue error: %v\n", err)
			return 1
		}
		fmt.Println("Queue cleared.")
		return 0

	default:
		fmt.Fprintf(os.Stderr, "Unknown queue action %q\nUsage: juke queue add [--source <src>] <query or URL> | list | remove <index> | save <playlist> | clear\n", args[0])
		return 1
	}
}

// --- playback controls -----------------------------------------------------

func cmdNext() int {
	mgr := playback.New()
	trk, err := mgr.PlayNext(context.Background())
	if err != nil {
		fmt.Fprintf(os.Stderr, "Next error: %v\n", err)
		return 1
	}
	fmt.Printf("Playing: %s\n", trk.DisplayName())
	return 0
}

func cmdPrev() int {
	mgr := playback.New()
	trk, err := mgr.PlayPrev(context.Background())
	if err != nil {
		fmt.Fprintf(os.Stderr, "Prev error: %v\n", err)
		return 1
	}
	fmt.Printf("Playing: %s\n", trk.DisplayName())
	return 0
}

func cmdPause() int {
	mgr := playback.New()
	if err := mgr.Player.TogglePause(); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		return 1
	}
	st, err := mgr.Player.Status()
	if err != nil {
		fmt.Println("Toggled pause")
		return 0
	}
	printStatusLine(mgr, st)
	return 0
}

func cmdStop() int {
	mgr := playback.New()
	if st, err := mgr.Player.Status(); err != nil || st == player.StateNotRunning {
		// Don't start an idle mpv just to stop it.
		fmt.Println("Status: idle")
		return 0
	}
	if err := mgr.Stop(); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		return 1
	}
	fmt.Println("Status: idle")
	return 0
}

func cmdStatus() int {
	mgr := playback.New()
	st, err := mgr.Player.Status()
	if err != nil || st == player.StateNotRunning {
		fmt.Println("Status: idle / mpv not running")
		return 0
	}
	printStatusLine(mgr, st)
	if st == player.StatePlaying || st == player.StatePaused {
		if pos, dur, pErr := mgr.Player.Progress(); pErr == nil && dur > 0 {
			fmt.Println("Progress: " + formatProgressBar(24, pos, dur))
		}
	}
	return 0
}

// printStatusLine prints "Status: playing — Title — Artist" using persisted
// now-playing metadata when available.
func printStatusLine(mgr *playback.Manager, st player.State) {
	label := "idle"
	switch st {
	case player.StatePlaying:
		label = "playing"
	case player.StatePaused:
		label = "paused"
	case player.StateIdle:
		label = "idle"
	default:
		label = "idle / mpv not running"
	}
	suffix := ""
	if st == player.StatePlaying || st == player.StatePaused {
		if qst, err := queue.Load(); err == nil && qst.NowPlaying != nil {
			suffix = " — " + qst.NowPlaying.DisplayName()
		}
	}
	fmt.Printf("Status: %s%s\n", label, suffix)
}

func cmdSeek(args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "Usage: juke seek <+seconds|-seconds|seconds>   (e.g. juke seek +5, juke seek -5, juke seek 60)")
		return 1
	}
	delta, absolute, err := parseSeekArg(args[0])
	if err != nil {
		fmt.Fprintf(os.Stderr, "Seek error: %v\n", err)
		return 1
	}

	mgr := playback.New()
	st, err := mgr.Player.Status()
	if err != nil || st == player.StateNotRunning {
		fmt.Fprintln(os.Stderr, "Seek error: mpv is not running")
		return 1
	}
	if st != player.StatePlaying && st != player.StatePaused {
		fmt.Fprintln(os.Stderr, "Seek error: nothing is playing")
		return 1
	}
	if err := mgr.Player.Seek(delta, absolute); err != nil {
		fmt.Fprintf(os.Stderr, "Seek error: %v\n", err)
		return 1
	}
	if absolute {
		fmt.Printf("Seeked to %s\n", track.FormatDuration(delta))
	} else {
		fmt.Printf("Seeked %s%s\n", signOf(delta), track.FormatDuration(absDuration(delta)))
	}
	return 0
}

func parseSeekArg(raw string) (delta time.Duration, absolute bool, err error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, false, errors.New("empty seek argument")
	}
	// Allow an optional trailing "s" (e.g. +5s, -10s, 60s).
	s = strings.TrimSuffix(strings.TrimSuffix(s, "s"), "S")
	relative := strings.HasPrefix(s, "+") || strings.HasPrefix(s, "-")
	num := strings.TrimPrefix(s, "+")
	secs, err := strconv.ParseFloat(num, 64)
	if err != nil {
		return 0, false, fmt.Errorf("invalid seconds %q", raw)
	}
	if !relative && secs < 0 {
		return 0, false, errors.New("absolute position cannot be negative")
	}
	return time.Duration(secs * float64(time.Second)), !relative, nil
}

func signOf(d time.Duration) string {
	if d < 0 {
		return "-"
	}
	return "+"
}

func absDuration(d time.Duration) time.Duration {
	if d < 0 {
		return -d
	}
	return d
}

func cmdReset() int {
	mgr := playback.New()
	mgr.Reset()
	fmt.Println("Status: reset")
	return 0
}

// --- history ---------------------------------------------------------------

func cmdHistory(args []string) int {
	if len(args) == 0 {
		return listHistory(20)
	}
	action := strings.ToLower(strings.TrimSpace(args[0]))
	switch action {
	case "clear":
		if err := history.Clear(); err != nil {
			fmt.Fprintf(os.Stderr, "History error: %v\n", err)
			return 1
		}
		fmt.Println("History cleared.")
		return 0
	case "play", "replay":
		if len(args) < 2 {
			fmt.Fprintln(os.Stderr, "Usage: juke history play <index>   (1-based index from `juke history`)")
			return 1
		}
		n, err := strconv.Atoi(strings.TrimSpace(args[1]))
		if err != nil || n < 1 {
			fmt.Fprintf(os.Stderr, "Invalid history index %q\n", args[1])
			return 1
		}
		entries, err := history.Recent(0)
		if err != nil {
			fmt.Fprintf(os.Stderr, "History error: %v\n", err)
			return 1
		}
		if len(entries) == 0 {
			fmt.Fprintln(os.Stderr, "History is empty.")
			return 1
		}
		if n > len(entries) {
			fmt.Fprintf(os.Stderr, "History index %d out of range (1-%d)\n", n, len(entries))
			return 1
		}
		mgr := playback.New()
		fmt.Printf("Resolving fresh stream for %q...\n", entries[n-1].DisplayName())
		trk, err := mgr.PlayTrack(context.Background(), entries[n-1].Track)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Playback error: %v\n", err)
			return 1
		}
		fmt.Printf("Playing: %s\n", trk.DisplayName())
		return 0
	case "recent", "list", "ls":
		limit := 20
		if len(args) >= 2 {
			if n, err := strconv.Atoi(strings.TrimSpace(args[1])); err == nil && n > 0 {
				limit = n
			}
		}
		return listHistory(limit)
	default:
		// Allow `juke history 10` as shorthand for a limit.
		if n, err := strconv.Atoi(action); err == nil && n > 0 {
			return listHistory(n)
		}
		fmt.Fprintln(os.Stderr, "Usage: juke history [limit] | play <index> | clear")
		return 1
	}
}

func listHistory(limit int) int {
	entries, err := history.Recent(limit)
	if err != nil {
		fmt.Fprintf(os.Stderr, "History error: %v\n", err)
		return 1
	}
	if len(entries) == 0 {
		fmt.Println("History is empty.")
		return 0
	}
	for i, e := range entries {
		fmt.Printf("%2d. %s%s  ×%d  %s\n",
			i+1,
			e.DisplayName(),
			durationSuffix(e.Track),
			e.PlayCount,
			e.LastPlayed.Local().Format("2006-01-02 15:04"),
		)
	}
	return 0
}

// --- liked -----------------------------------------------------------------

func cmdLike(args []string) int {
	var trk track.Track
	if len(args) == 0 {
		st, err := queue.Load()
		if err != nil {
			fmt.Fprintf(os.Stderr, "Queue error: %v\n", err)
			return 1
		}
		if st.NowPlaying == nil {
			fmt.Fprintln(os.Stderr, "Nothing is playing. Usage: juke like <query or URL>")
			return 1
		}
		trk = *st.NowPlaying
	} else {
		query := strings.Join(args, " ")
		fmt.Printf("Resolving metadata for %q...\n", query)
		mgr := playback.New()
		resolved, err := mgr.ResolveMetadata(context.Background(), query)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Resolve error: %v\n", err)
			return 1
		}
		trk = resolved
	}

	added, err := playlist.Like(trk)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Like error: %v\n", err)
		return 1
	}
	if added {
		fmt.Printf("♥ Liked: %s\n", trk.DisplayName())
	} else {
		fmt.Printf("Already liked: %s\n", trk.DisplayName())
	}
	return 0
}

func cmdUnlike(args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "Usage: juke unlike <index or query>")
		return 1
	}
	removed, err := playlist.Unlike(strings.Join(args, " "))
	if err != nil {
		fmt.Fprintf(os.Stderr, "Unlike error: %v\n", err)
		return 1
	}
	fmt.Printf("Removed from Liked: %s\n", removed.DisplayName())
	return 0
}

func cmdLiked() int {
	liked, err := playlist.LoadLiked()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Liked error: %v\n", err)
		return 1
	}
	if len(liked) == 0 {
		fmt.Println("No liked tracks yet. Use `juke like <query or URL>` or press l in the TUI.")
		return 0
	}
	printLikedList(liked)
	return 0
}

func printLikedList(liked []playlist.LikedTrack) {
	for i, item := range liked {
		added := ""
		if !item.AddedAt.IsZero() {
			added = "  (added " + item.AddedAt.Local().Format("2006-01-02") + ")"
		}
		fmt.Printf("%2d. %s%s%s\n", i+1, item.DisplayName(), durationSuffix(item.Track), added)
	}
}

// --- playlists -------------------------------------------------------------

func cmdPlaylist(args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "Usage: juke playlist list | create <name> | show <name> | add <name> <query or URL> | remove <name> <index or query> | import <name> <playlist URL> | delete <name>")
		return 1
	}
	action := strings.ToLower(strings.TrimSpace(args[0]))
	rest := args[1:]

	switch action {
	case "list", "ls":
		liked, err := playlist.LoadLiked()
		if err != nil {
			fmt.Fprintf(os.Stderr, "Playlist error: %v\n", err)
			return 1
		}
		fmt.Printf("%s (%d tracks) [built-in]\n", playlist.LikedName, len(liked))
		lists, err := playlist.List()
		if err != nil {
			fmt.Fprintf(os.Stderr, "Playlist error: %v\n", err)
			return 1
		}
		for _, pl := range lists {
			fmt.Printf("%s (%d tracks)\n", pl.Name, len(pl.Tracks))
		}
		return 0

	case "create":
		name := strings.TrimSpace(strings.Join(rest, " "))
		if name == "" {
			fmt.Fprintln(os.Stderr, "Usage: juke playlist create <name>")
			return 1
		}
		if err := playlist.Create(name); err != nil {
			fmt.Fprintf(os.Stderr, "Playlist error: %v\n", err)
			return 1
		}
		fmt.Printf("Created playlist %q\n", name)
		return 0

	case "show":
		name := strings.TrimSpace(strings.Join(rest, " "))
		if name == "" {
			fmt.Fprintln(os.Stderr, "Usage: juke playlist show <name>")
			return 1
		}
		if strings.EqualFold(name, playlist.LikedName) {
			liked, err := playlist.LoadLiked()
			if err != nil {
				fmt.Fprintf(os.Stderr, "Playlist error: %v\n", err)
				return 1
			}
			fmt.Printf("Liked (%d tracks)\n", len(liked))
			if len(liked) == 0 {
				fmt.Println("  (empty)")
			} else {
				printLikedList(liked)
			}
			return 0
		}
		pl, err := playlist.Get(name)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Playlist error: %v\n", err)
			return 1
		}
		fmt.Printf("Playlist %q (%d tracks)\n", pl.Name, len(pl.Tracks))
		if len(pl.Tracks) == 0 {
			fmt.Println("  (empty)")
			return 0
		}
		for i, trk := range pl.Tracks {
			fmt.Printf("%2d. %s%s\n", i+1, trk.DisplayName(), durationSuffix(trk))
		}
		return 0

	case "import":
		if len(rest) < 2 {
			fmt.Fprintln(os.Stderr, "Usage: juke playlist import <name> <playlist URL>")
			return 1
		}
		name := rest[0]
		target := strings.Join(rest[1:], " ")
		if strings.EqualFold(name, playlist.LikedName) {
			fmt.Fprintln(os.Stderr, "Playlist error: Liked is built-in; import into a named playlist instead.")
			return 1
		}
		created := false
		if _, err := playlist.Get(name); errors.Is(err, playlist.ErrNotFound) {
			if err := playlist.Create(name); err != nil {
				fmt.Fprintf(os.Stderr, "Playlist error: %v\n", err)
				return 1
			}
			created = true
		} else if err != nil {
			fmt.Fprintf(os.Stderr, "Playlist error: %v\n", err)
			return 1
		}
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		fmt.Printf("Importing playlist metadata from %s...\n", target)
		tracks, err := resolver.FetchPlaylistTracks(ctx, target, 0)
		if err != nil {
			if created {
				_ = playlist.Delete(name)
			}
			fmt.Fprintf(os.Stderr, "Import error: %v\n", err)
			return 1
		}
		added, err := playlist.AddTracks(name, tracks)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Playlist error: %v\n", err)
			return 1
		}
		fmt.Printf("Imported %d track(s) into %q: %d added, %d already present\n", len(tracks), name, added, len(tracks)-added)
		return 0

	case "add":
		if len(rest) < 2 {
			fmt.Fprintln(os.Stderr, "Usage: juke playlist add <name> <query or URL>   (quote names containing spaces)")
			return 1
		}
		name := rest[0]
		query := strings.Join(rest[1:], " ")
		var trk track.Track
		if query == "--current" || query == "--now" {
			st, err := queue.Load()
			if err != nil {
				fmt.Fprintf(os.Stderr, "Queue error: %v\n", err)
				return 1
			}
			if st.NowPlaying == nil {
				fmt.Fprintln(os.Stderr, "Playlist error: nothing is playing")
				return 1
			}
			trk = *st.NowPlaying
		} else {
			fmt.Printf("Resolving metadata for %q...\n", query)
			mgr := playback.New()
			resolved, err := mgr.ResolveMetadata(context.Background(), query)
			if err != nil {
				fmt.Fprintf(os.Stderr, "Resolve error: %v\n", err)
				return 1
			}
			trk = resolved
		}
		if strings.EqualFold(name, playlist.LikedName) {
			added, err := playlist.Like(trk)
			if err != nil {
				fmt.Fprintf(os.Stderr, "Playlist error: %v\n", err)
				return 1
			}
			if added {
				fmt.Printf("♥ Liked: %s\n", trk.DisplayName())
			} else {
				fmt.Printf("Already liked: %s\n", trk.DisplayName())
			}
			return 0
		}
		added, err := playlist.AddTrack(name, trk)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Playlist error: %v\n", err)
			return 1
		}
		if added {
			fmt.Printf("Added to %q: %s\n", name, trk.DisplayName())
		} else {
			fmt.Printf("Already in %q: %s\n", name, trk.DisplayName())
		}
		return 0

	case "remove", "rm":
		if len(rest) < 2 {
			fmt.Fprintln(os.Stderr, "Usage: juke playlist remove <name> <index or query>   (quote names containing spaces)")
			return 1
		}
		name := rest[0]
		selector := strings.Join(rest[1:], " ")
		if strings.EqualFold(name, playlist.LikedName) {
			removed, err := playlist.Unlike(selector)
			if err != nil {
				fmt.Fprintf(os.Stderr, "Playlist error: %v\n", err)
				return 1
			}
			fmt.Printf("Removed from Liked: %s\n", removed.DisplayName())
			return 0
		}
		removed, err := playlist.RemoveTrack(name, selector)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Playlist error: %v\n", err)
			return 1
		}
		fmt.Printf("Removed from %q: %s\n", name, removed.DisplayName())
		return 0

	case "delete", "del":
		name := strings.TrimSpace(strings.Join(rest, " "))
		if name == "" {
			fmt.Fprintln(os.Stderr, "Usage: juke playlist delete <name>")
			return 1
		}
		if strings.EqualFold(name, playlist.LikedName) {
			fmt.Fprintln(os.Stderr, "Playlist error: Liked is built-in and cannot be deleted; use `juke unlike <index or query>` to remove tracks.")
			return 1
		}
		if err := playlist.Delete(name); err != nil {
			fmt.Fprintf(os.Stderr, "Playlist error: %v\n", err)
			return 1
		}
		fmt.Printf("Deleted playlist %q\n", name)
		return 0

	default:
		fmt.Fprintf(os.Stderr, "Unknown playlist action %q\nUsage: juke playlist list | create <name> | show <name> | add <name> <query or URL> | remove <name> <index or query> | delete <name>\n", args[0])
		return 1
	}
}

// --- search / multi-source suggestions -------------------------------------

func cmdSearch(args []string) int {
	source, rest, err := extractSourceFlag(args)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Search error: %v\n", err)
		return 1
	}
	if len(rest) == 0 {
		fmt.Fprintln(os.Stderr, "Usage: juke search [--source auto|youtube-music|youtube|soundcloud] <query>")
		return 1
	}
	if source == "" {
		source = resolver.NormalizeSource(config.Load().DefaultSource)
		if !resolver.ValidSource(source) {
			source = "auto"
		}
	}
	query := strings.Join(rest, " ")
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	results, err := resolver.SearchWithSource(ctx, query, source, 10)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Search error: %v\n", err)
		return 1
	}
	if len(results) == 0 {
		fmt.Println("No suggestions found.")
		return 0
	}
	fmt.Printf("Suggestions from %s for %q:\n", resolver.SourceLabel(source), query)
	for i, trk := range results {
		fmt.Printf("%2d. %s%s\n", i+1, trk.DisplayName(), durationSuffix(trk))
		if trk.Query != "" {
			fmt.Printf("    %s\n", trk.Query)
		}
	}
	return 0
}

// --- repeat / shuffle ------------------------------------------------------

func cmdRepeat(args []string) int {
	cfg := config.Load()
	if len(args) == 0 {
		fmt.Printf("Repeat: %s (off|all|one)\n", cfg.Repeat)
		return 0
	}
	value := strings.ToLower(strings.TrimSpace(args[0]))
	if value == "cycle" || value == "next" {
		idx := 0
		for i, c := range config.RepeatChoices {
			if c == cfg.Repeat {
				idx = i
				break
			}
		}
		value = config.RepeatChoices[(idx+1)%len(config.RepeatChoices)]
	}
	if err := config.Set(&cfg, "repeat", value); err != nil {
		fmt.Fprintf(os.Stderr, "Repeat error: %v\n", err)
		return 1
	}
	if err := config.Save(cfg); err != nil {
		fmt.Fprintf(os.Stderr, "Config error: %v\n", err)
		return 1
	}
	fmt.Printf("Repeat: %s\n", cfg.Repeat)
	return 0
}

func cmdShuffle(args []string) int {
	cfg := config.Load()
	if len(args) == 0 {
		state := "off"
		if cfg.Shuffle {
			state = "on"
		}
		fmt.Printf("Shuffle: %s\n", state)
		return 0
	}
	value := strings.ToLower(strings.TrimSpace(args[0]))
	if value == "toggle" {
		if cfg.Shuffle {
			value = "off"
		} else {
			value = "on"
		}
	}
	if err := config.Set(&cfg, "shuffle", value); err != nil {
		fmt.Fprintf(os.Stderr, "Shuffle error: %v\n", err)
		return 1
	}
	if err := config.Save(cfg); err != nil {
		fmt.Fprintf(os.Stderr, "Config error: %v\n", err)
		return 1
	}
	state := "off"
	if cfg.Shuffle {
		state = "on"
	}
	fmt.Printf("Shuffle: %s\n", state)
	return 0
}

// --- lyrics ----------------------------------------------------------------

func cmdLyrics(args []string) int {
	var trk track.Track
	if len(args) == 0 {
		st, err := queue.Load()
		if err != nil {
			fmt.Fprintf(os.Stderr, "Queue error: %v\n", err)
			return 1
		}
		if st.NowPlaying == nil {
			fmt.Fprintln(os.Stderr, "Nothing is playing. Usage: juke lyrics [query or URL]")
			return 1
		}
		trk = *st.NowPlaying
	} else {
		query := strings.Join(args, " ")
		mgr := playback.New()
		resolved, err := mgr.ResolveMetadata(context.Background(), query)
		if err != nil {
			// Fall back to treating the text as a lyric search query directly.
			trk = track.Track{Title: query}
		} else {
			trk = resolved
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	res, err := lyrics.Fetch(ctx, trk)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Lyrics error: %v\n", err)
		return 1
	}
	title := trk.DisplayName()
	if res.Title != "" {
		title = res.Title
		if res.Artist != "" {
			title += " — " + res.Artist
		}
	}
	fmt.Printf("Lyrics: %s\n\n", title)
	if res.Instrumental && len(res.Lines) == 0 && strings.TrimSpace(res.PlainLyrics) == "" {
		fmt.Println("(Instrumental)")
		return 0
	}
	if len(res.Lines) > 0 {
		for _, line := range res.Lines {
			fmt.Println(line.Text)
		}
		return 0
	}
	if strings.TrimSpace(res.PlainLyrics) != "" {
		fmt.Println(res.PlainLyrics)
		return 0
	}
	fmt.Println("No lyric text available.")
	return 0
}

// --- download --------------------------------------------------------------

func cmdDownload(args []string) int {
	cfg := config.Load()
	source, dirOverride, formatOverride := "", "", ""
	var queryParts []string

	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--source" || a == "-s":
			if i+1 >= len(args) {
				fmt.Fprintln(os.Stderr, "Download error: --source requires a value")
				return 1
			}
			source = args[i+1]
			i++
		case strings.HasPrefix(a, "--source="):
			source = strings.TrimPrefix(a, "--source=")
		case a == "--dir" || a == "-d":
			if i+1 >= len(args) {
				fmt.Fprintln(os.Stderr, "Download error: --dir requires a folder")
				return 1
			}
			dirOverride = args[i+1]
			i++
		case strings.HasPrefix(a, "--dir="):
			dirOverride = strings.TrimPrefix(a, "--dir=")
		case a == "--format" || a == "-f":
			if i+1 >= len(args) {
				fmt.Fprintln(os.Stderr, "Download error: --format requires a value")
				return 1
			}
			formatOverride = args[i+1]
			i++
		case strings.HasPrefix(a, "--format="):
			formatOverride = strings.TrimPrefix(a, "--format=")
		default:
			queryParts = append(queryParts, a)
		}
	}
	if len(queryParts) == 0 {
		fmt.Fprintln(os.Stderr, "Usage: juke download [--dir <folder>] [--format best|mp3|m4a|opus|flac] [--source <src>] <query or URL>")
		return 1
	}
	if source != "" && !resolver.ValidSource(source) {
		fmt.Fprintf(os.Stderr, "Download error: unknown source %q (valid: %s)\n", source, strings.Join(resolver.SourceChoices, ", "))
		return 1
	}
	query := strings.Join(queryParts, " ")
	mgr := playback.New()
	if source != "" {
		mgr.Source = resolver.NormalizeSource(source)
	}
	fmt.Printf("Resolving %q...\n", query)
	trk, err := mgr.ResolveMetadata(context.Background(), query)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Resolve error: %v\n", err)
		return 1
	}
	if info, statErr := os.Stat(trk.Query); statErr == nil && !info.IsDir() {
		fmt.Printf("Already local: %s\n", trk.Query)
		return 0
	}
	dir := cfg.DownloadDir
	if dirOverride != "" {
		dir = dirOverride
	}
	format := cfg.DownloadFormat
	if formatOverride != "" {
		format = formatOverride
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	fmt.Printf("Downloading %s (format: %s) to %s...\n", trk.DisplayName(), format, dir)
	saved, err := download.Download(ctx, trk, dir, format)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Download error: %v\n", err)
		return 1
	}
	fmt.Printf("Saved: %s\n", saved)
	return 0
}

// --- terminal video (juke watch) -------------------------------------------

// cmdWatch resolves a real video stream (YouTube by default) and plays it in
// the terminal through mpv's tct video output. Pass --vo=gpu (or another mpv
// vo) to open a normal video window instead. The background audio mpv used for
// streaming is reset first so two players never output audio at once.
func cmdWatch(args []string) int {
	vo := ""
	voSet := false
	source := ""
	var queryParts []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--vo":
			if i+1 >= len(args) {
				fmt.Fprintln(os.Stderr, "Watch error: --vo requires a value")
				return 1
			}
			vo = args[i+1]
			voSet = true
			i++
		case strings.HasPrefix(a, "--vo="):
			vo = strings.TrimPrefix(a, "--vo=")
			voSet = true
		case a == "--source" || a == "-s":
			if i+1 >= len(args) {
				fmt.Fprintln(os.Stderr, "Watch error: --source requires a value")
				return 1
			}
			source = args[i+1]
			i++
		case strings.HasPrefix(a, "--source="):
			source = strings.TrimPrefix(a, "--source=")
		default:
			queryParts = append(queryParts, a)
		}
	}
	if len(queryParts) == 0 {
		fmt.Fprintln(os.Stderr, "Usage: juke watch [--source youtube] [--vo=tct|gpu|...] <query or video URL>")
		return 1
	}
	if source != "" && !resolver.ValidSource(source) {
		fmt.Fprintf(os.Stderr, "Watch error: unknown source %q (valid: %s)\n", source, strings.Join(resolver.SourceChoices, ", "))
		return 1
	}
	query := strings.Join(queryParts, " ")

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	target := query
	// For SoundCloud source queries, first resolve a page/video URL.
	if source == "soundcloud" && !strings.HasPrefix(strings.ToLower(query), "http://") && !strings.HasPrefix(strings.ToLower(query), "https://") {
		if results, err := resolver.SearchWithSource(ctx, query, source, 1); err == nil && len(results) > 0 && results[0].Query != "" {
			target = results[0].Query
		}
	}

	var (
		resolved track.Track
		lastErr  error
	)
	for _, clientProfile := range resolver.DefaultPlayerClients {
		attemptCtx, attemptCancel := context.WithTimeout(ctx, 12*time.Second)
		trk, err := resolver.ResolveVideoWithClient(attemptCtx, target, clientProfile)
		attemptCancel()
		if err != nil {
			lastErr = err
			continue
		}
		if strings.TrimSpace(trk.StreamURL) == "" {
			continue
		}
		resolved = trk
		lastErr = nil
		break
	}
	if resolved.StreamURL == "" {
		if lastErr == nil {
			lastErr = errors.New("no playable video stream found")
		}
		fmt.Fprintf(os.Stderr, "Video error: %v\n", lastErr)
		return 1
	}

	// Stop the background named-pipe mpv before launching foreground video.
	mgr := playback.New()
	mgr.Reset()

	if !voSet {
		vo = config.Load().VideoOutput
	}
	sequence := player.VideoOutputSequence(vo)

	if resolved.Artist != "" {
		fmt.Printf("Playing video (%s): %s — %s\n", strings.Join(sequence, " → "), resolved.Title, resolved.Artist)
	} else {
		fmt.Printf("Playing video (%s): %s\n", strings.Join(sequence, " → "), resolved.Title)
	}

	for i, voName := range sequence {
		mpvArgs := player.TerminalVideoArgsWithAudio(resolved.StreamURL, resolved.HTTPHeaders, resolved.AudioURL, resolved.AudioHTTPHeaders, voName)
		cmd := exec.Command("mpv", mpvArgs...)
		cmd.Stdin = os.Stdin
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		err := cmd.Run()
		if err == nil {
			return 0
		}
		if i < len(sequence)-1 {
			fmt.Fprintf(os.Stderr, "Video output %q failed (%v); trying %q...\n", voName, err, sequence[i+1])
			continue
		}
		fmt.Fprintf(os.Stderr, "Video playback error: %v\n", err)
		return 1
	}
	return 0
}

// --- config / customization ------------------------------------------------

func cmdConfig(args []string) int {
	cfg := config.Load()
	action := "show"
	if len(args) > 0 {
		action = strings.ToLower(strings.TrimSpace(args[0]))
	}

	switch action {
	case "show", "list":
		for _, key := range config.Keys() {
			value, _ := config.Value(cfg, key)
			fmt.Printf("%-15s %s\n", key+":", value)
		}
		return 0

	case "get":
		if len(args) < 2 {
			fmt.Fprintln(os.Stderr, "Usage: juke config get <key>")
			return 1
		}
		value, err := config.Value(cfg, args[1])
		if err != nil {
			fmt.Fprintf(os.Stderr, "Config error: %v\n", err)
			return 1
		}
		fmt.Println(value)
		return 0

	case "set":
		if len(args) < 3 {
			fmt.Fprintln(os.Stderr, "Usage: juke config set <key> <value>")
			return 1
		}
		key := strings.ToLower(strings.TrimSpace(args[1]))
		value := strings.Join(args[2:], " ")
		if err := config.Set(&cfg, key, value); err != nil {
			fmt.Fprintf(os.Stderr, "Config error: %v\n", err)
			return 1
		}
		if err := config.Save(cfg); err != nil {
			fmt.Fprintf(os.Stderr, "Config error: %v\n", err)
			return 1
		}
		// Reload so normalization is reflected in the printed value.
		cfg = config.Load()
		printable, _ := config.Value(cfg, key)
		fmt.Printf("%s = %s\n", key, printable)
		return 0

	case "reset":
		if err := config.Save(config.Defaults()); err != nil {
			fmt.Fprintf(os.Stderr, "Config error: %v\n", err)
			return 1
		}
		fmt.Println("Config reset to defaults.")
		return 0

	case "path":
		p, err := store.Path(config.FileName)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Config error: %v\n", err)
			return 1
		}
		fmt.Println(p)
		return 0

	case "keys":
		for _, key := range config.Keys() {
			fmt.Println(key)
		}
		return 0

	default:
		fmt.Fprintln(os.Stderr, "Usage: juke config [show] | get <key> | set <key> <value> | reset | path | keys")
		return 1
	}
}

// --- formatting helpers ----------------------------------------------------

func durationSuffix(trk track.Track) string {
	if trk.Duration <= 0 {
		return ""
	}
	return " [" + track.FormatDuration(trk.Duration) + "]"
}

// formatProgressBar renders a snapshot playhead bar for `juke status`.
func formatProgressBar(width int, pos, dur time.Duration) string {
	if width < 3 {
		width = 3
	}
	ratio := 0.0
	if dur > 0 {
		ratio = float64(pos) / float64(dur)
	}
	if ratio < 0 {
		ratio = 0
	} else if ratio > 1 {
		ratio = 1
	}
	trackW := width - 1
	filled := int(ratio * float64(trackW))
	if filled < 0 {
		filled = 0
	}
	if filled > trackW {
		filled = trackW
	}
	bar := strings.Repeat("█", filled) + "●" + strings.Repeat("░", trackW-filled)
	return fmt.Sprintf("[%s] %s / %s",
		bar,
		track.FormatDuration(pos),
		track.FormatDuration(dur),
	)
}

func printUsage() {
	fmt.Println(`juke - terminal music player (stream-only, yt-dlp + mpv)

Usage:
  juke [tui]                                      Interactive Quick-Access TUI
  juke play [--source <src>] [--watch|--audio] <q> Play stream or actual video with --source youtube
  juke play --playlist <name>                     Play a local playlist (or "Liked")
  juke play --liked                               Play the Liked list
  juke pause | stop | status | reset              Playback controls
  juke seek <+seconds|-seconds|seconds>           Move the playhead (e.g. +5, -5, 60)
  juke next | prev                                Move through the queue
  juke repeat [off|all|one|cycle]                 Set queued repeat mode
  juke shuffle [on|off|toggle]                    Toggle shuffled next-track selection
  juke queue add [--source <src>] <query or URL>  Add track metadata to the queue
  juke queue list                                 Show queue
  juke queue remove <index>                       Remove a queue item (1-based)
  juke queue save <playlist>                      Save current queue as a playlist
  juke queue clear                                Empty the queue
  juke history [limit]                            Recent played tracks
  juke history play <index>                       Replay from history (fresh stream)
  juke history clear                              Clear history
  juke like [query or URL]                        Like current track or resolve a query
  juke unlike <index or query>                    Remove from Liked
  juke liked                                      List Liked tracks
  juke playlist list                              List Liked and playlists
  juke playlist create <name>                     Create a playlist
  juke playlist show <name>                       Show playlist tracks
  juke playlist add <name> <query or URL>         Add a track metadata entry
  juke playlist remove <name> <index or query>    Remove a track
  juke playlist import <name> <playlist URL>      Import a public playlist (yt-dlp)
  juke playlist delete <name>                     Delete a playlist
  juke search [--source <src>] <query>            Search YT Music, YouTube or SoundCloud
  juke lyrics [query or URL]                      Fetch lyrics (LRCLIB) for current/query
  juke download [--dir D] [--format F] <query>    Save audio locally with yt-dlp
  juke watch [--source <src>] [--vo=auto|tct|gpu] <q> Play real video (tct, falls back to window)
  juke config [show|get|set|reset|path]           Themes, visualizer, spinner, sources
  juke help                                       Show this help

Sources: auto, youtube-music, youtube, soundcloud
TUI hotkeys: 1-7 tabs · / search · space pause · n/p next/prev · s stop
             [ ] seek ±5s · l like · P playlist · t theme · v visualizer
             m repeat · z shuffle · enter play · a queue · d remove (queue)
             N new playlist · x delete playlist · c clear · r refresh · q quit`)
}
