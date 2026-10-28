package main

import (
	"context"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/urfave/cli/v3"
)

func buildCommand() *cli.Command {
	return &cli.Command{
		Name:            "build",
		Usage:           "Build the project into bin/<name>; go build flags pass through (-o, -trimpath...)",
		ArgsUsage:       "[go build flags]",
		SkipFlagParsing: true,
		Action: func(ctx context.Context, cmd *cli.Command) error {
			args := cmd.Args().Slice()
			if !hasFlag(args, "-o") {
				project, err := projectModule(".")
				if err != nil {
					return err
				}
				args = append([]string{"-o", filepath.Join("bin", path.Base(project))}, args...)
			}
			return goCmd(ctx, ".", nil, append(append([]string{"build"}, args...), ".")...)
		},
	}
}

func testsCommand() *cli.Command {
	return &cli.Command{
		Name:            "tests",
		Usage:           "Run the tests with the tests profile, one package at a time; go test flags and packages pass through (default ./...)",
		ArgsUsage:       "[go test flags] [packages]",
		SkipFlagParsing: true,
		Action: func(ctx context.Context, cmd *cli.Command) error {
			args := cmd.Args().Slice()
			// Packages are paths (./preas/...); flag values like -run TestX are not.
			if !slices.ContainsFunc(args, func(a string) bool { return strings.HasPrefix(a, ".") }) {
				args = append(args, "./...")
			}
			// One package at a time: the packages share the tests database,
			// and two of them creating the same tables at once (schema:
			// create-drop) collide.
			// ponytail: serializes every package; a database per test would
			// let them run in parallel again.
			if !hasFlag(args, "-p") {
				args = append([]string{"-p", "1"}, args...)
			}
			return goCmd(ctx, ".", []string{envVar(profileEnv, "tests")}, append([]string{"test"}, args...)...)
		},
	}
}

// goCmd runs the go command with args in dir, with env added to the CLI's
// environment and the CLI's stdin, stdout and stderr.
func goCmd(ctx context.Context, dir string, env []string, args ...string) error {
	c := exec.CommandContext(ctx, "go", args...)
	c.Dir = dir
	c.Env = append(os.Environ(), env...)
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
	return c.Run()
}

// hasFlag reports whether args set the go flag name, as "name value" or
// "name=value".
func hasFlag(args []string, name string) bool {
	return slices.ContainsFunc(args, func(a string) bool { return a == name || strings.HasPrefix(a, name+"=") })
}
