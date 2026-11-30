package main

import (
	"cmp"
	"context"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/urfave/cli/v3"
)

func devCommand() *cli.Command {
	return &cli.Command{
		Name:  "dev",
		Usage: "Run the project and restart it when a .go file, config/ or .env changes (profile dev by default)",
		Flags: []cli.Flag{profileFlag},
		Action: func(ctx context.Context, cmd *cli.Command) error {
			return dev(ctx, cmp.Or(cmd.String("profile"), "dev"), 500*time.Millisecond)
		},
	}
}

// dev builds and runs the project, and rebuilds it every time its sources
// change and settle: a good build replaces the running server, a failed one
// keeps it. It stops the server when ctx ends or on a stop signal, which it
// forwards: the server runs in its own process group.
//
// ponytail: polling, not fsnotify (which isn't recursive); a tree walk per
// interval is cheap at an app's size.
func dev(ctx context.Context, profile string, interval time.Duration) error {
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, stopSignals...)
	defer signal.Stop(signals)

	dir, err := os.MkdirTemp("", "prea-dev")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)

	server := &devServer{
		bin:  filepath.Join(dir, "server"),
		next: filepath.Join(dir, "next"),
		env:  []string{envVar(profileEnv, profile)},
	}
	defer server.stop(signals)

	w := newWatcher(".", interval)
	defer w.ticker.Stop()

	for {
		if err := server.rebuild(ctx); err != nil {
			return err
		}

		if !w.waitForChange(ctx, signals) {
			return nil
		}

		fmt.Fprintln(os.Stderr, "prea dev: change detected, rebuilding")
	}
}

// devServer is the server dev runs. It keeps at most two binaries: the
// running one and the next build.
type devServer struct {
	bin, next string
	env       []string
	cmd       *exec.Cmd
}

// rebuild builds the project and, if it builds, replaces the running server
// with the new version. A failed build is reported and keeps the running
// server; rebuild fails only if the new server can't start.
func (s *devServer) rebuild(ctx context.Context) error {
	if err := buildServer(ctx, ".", s.next); err != nil {
		fmt.Fprintln(os.Stderr, "prea dev:", err, "(the running version keeps serving)")
		return nil
	}

	shutdown(s.cmd)

	if err := os.Rename(s.next, s.bin); err != nil {
		return err
	}

	cmd, err := startServer(s.bin, s.env)
	s.cmd = cmd

	return err
}

// stop shuts the server down, forwarding signals to it meanwhile: a second
// Ctrl+C stops it at once.
func (s *devServer) stop(signals <-chan os.Signal) {
	if s.cmd == nil || s.cmd.Process == nil {
		return
	}

	go forward(signals, s.cmd)
	shutdown(s.cmd)
}

// shutdown sends SIGTERM to server, so it shuts down gracefully, and waits
// for it to exit. A nil or not started server is a no-op.
func shutdown(server *exec.Cmd) {
	if server == nil || server.Process == nil {
		return
	}

	server.Process.Signal(syscall.SIGTERM)
	server.Wait()
}

// watcher polls the sources of a project every interval.
type watcher struct {
	dir      string
	interval time.Duration
	ticker   *time.Ticker
	seen     map[string]time.Time
}

func newWatcher(dir string, interval time.Duration) *watcher {
	return &watcher{dir: dir, interval: interval, ticker: time.NewTicker(interval), seen: sources(dir)}
}

// waitForChange returns true once the sources changed and then stayed the
// same for one interval, since editors save in steps. It returns false when
// ctx ends or a stop signal arrives.
func (w *watcher) waitForChange(ctx context.Context, signals <-chan os.Signal) bool {
	// The first poll comes one interval after the wait starts, not at
	// whatever phase the ticker kept during the build: a change saved right
	// after a rebuild is then seen on the first poll, not one interval late.
	w.ticker.Reset(w.interval)

	changed := false
	for w.tick(ctx, signals) {
		same := w.poll()
		if changed && same {
			return true
		}

		changed = changed || !same
	}

	return false
}

// tick waits for the next tick. It returns false when ctx ends or a stop
// signal arrives first.
func (w *watcher) tick(ctx context.Context, signals <-chan os.Signal) bool {
	select {
	case <-ctx.Done():
		return false
	case <-signals:
		return false
	case <-w.ticker.C:
		return true
	}
}

// poll takes a new snapshot of the sources and reports whether it equals
// the previous one.
func (w *watcher) poll() bool {
	now := sources(w.dir)
	same := maps.Equal(now, w.seen)
	w.seen = now

	return same
}

// sources maps what dev watches in the project at dir to its modification
// time: the .go files (tests don't restart the server), config/ and .env. It
// skips hidden directories, bin/ and node_modules/.
func sources(dir string) map[string]time.Time {
	files := map[string]time.Time{}
	filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() && path != dir && skippedDir(d.Name()) {
			return filepath.SkipDir
		}
		if d.IsDir() || !watched(dir, path) {
			return nil
		}
		if info, err := d.Info(); err == nil {
			files[path] = info.ModTime()
		}
		return nil
	})

	return files
}

// skippedDir reports whether dev ignores the directory name.
func skippedDir(name string) bool {
	return strings.HasPrefix(name, ".") || slices.Contains([]string{"bin", "node_modules"}, name)
}

// watched reports whether a change to the file at path restarts the project
// at dir.
func watched(dir, path string) bool {
	if strings.HasSuffix(path, ".go") {
		return !strings.HasSuffix(path, "_test.go")
	}

	return path == filepath.Join(dir, ".env") || strings.HasPrefix(path, filepath.Join(dir, "config")+string(filepath.Separator))
}
