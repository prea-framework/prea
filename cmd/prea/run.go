package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/urfave/cli/v3"
)

// The server reads these environment variables at startup: the config
// profile to load, and the migration command to run instead of serving.
// They repeat the names the config and database modules define, since the
// CLI does not depend on those modules.
const (
	profileEnv = "PREA_PROFILE"
	migrateEnv = "PREA_MIGRATE"
)

var profileFlag = &cli.StringFlag{
	Name:  "profile",
	Usage: "config profile: loads config/application-<profile>.yaml",
}

func runCommand() *cli.Command {
	return &cli.Command{
		Name:  "run",
		Usage: "Build and run the project (the main package at the root)",
		Flags: []cli.Flag{profileFlag},
		Action: func(ctx context.Context, cmd *cli.Command) error {
			return runServer(ctx, cmd)
		},
	}
}

// migrateCommand runs the server with migrateEnv set to the subcommand and
// its arguments: the server runs the migration with its own config instead
// of serving, and validates the arguments itself.
func migrateCommand() *cli.Command {
	sub := func(name, args, usage string) *cli.Command {
		return &cli.Command{
			Name:      name,
			Usage:     usage,
			ArgsUsage: args,
			Action: func(ctx context.Context, cmd *cli.Command) error {
				return runServer(ctx, cmd, migrateEnv+"="+strings.Join(append([]string{name}, cmd.Args().Slice()...), " "))
			},
		}
	}
	return &cli.Command{
		Name:  "migrate",
		Usage: "Manage the database migrations (database.migrations in the config)",
		Flags: []cli.Flag{profileFlag},
		Commands: []*cli.Command{
			sub("create", "<name>", "create an empty migration with the next version"),
			sub("up", "[version]", "apply the pending migrations, or up to version"),
			sub("down", "[n]", "undo the last n applied migrations (default 1)"),
			sub("status", "", "list the migrations: applied or pending"),
			sub("validate", "", "check the migration files without touching the database"),
		},
	}
}

// runServer builds the main package at the project root and runs it with
// the profile and env until it exits. It runs the binary directly, not via
// go run, so the server gets the signals and shuts down gracefully. When the
// server fails, runServer returns a [cli.ExitCoder] with its exit code and
// no message: the server already logged why it stopped.
func runServer(ctx context.Context, cmd *cli.Command, env ...string) error {
	dir, err := os.MkdirTemp("", "prea-run")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)

	bin := filepath.Join(dir, "server")
	if err := buildServer(ctx, bin); err != nil {
		return err
	}

	signals := make(chan os.Signal, 1)
	signal.Notify(signals, stopSignals...)
	defer signal.Stop(signals)

	server := exec.Command(bin)
	server.Env = append(os.Environ(), env...)
	if cmd.IsSet("profile") {
		server.Env = append(server.Env, profileEnv+"="+cmd.String("profile"))
	}
	server.Stdout, server.Stderr = os.Stdout, os.Stderr
	ownGroup(server)
	if err := server.Start(); err != nil {
		return err
	}
	go forward(signals, server)
	var exit *exec.ExitError
	if err := server.Wait(); errors.As(err, &exit) {
		return cli.Exit("", exit.ExitCode())
	} else if err != nil {
		return err
	}
	return nil
}

// stopSignals stop the server. The CLI forwards them, since the server runs
// in its own process group; SIGHUP is the terminal closing.
var stopSignals = []os.Signal{os.Interrupt, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGQUIT}

// forward passes every signal to server: the first one shuts it down
// gracefully, a second one stops it at once.
func forward(signals <-chan os.Signal, server *exec.Cmd) {
	for sig := range signals {
		// The server shuts down on SIGTERM, not on SIGHUP.
		if sig == syscall.SIGHUP {
			sig = syscall.SIGTERM
		}
		server.Process.Signal(sig)
	}
}

// buildServer builds the main package at the project root into bin.
func buildServer(ctx context.Context, bin string) error {
	if err := goRun(ctx, nil, "build", "-o", bin, "."); err != nil {
		return fmt.Errorf("build: %w", err)
	}
	return nil
}
