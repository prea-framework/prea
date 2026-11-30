// Prea is the command-line tool of the Preá framework. It creates projects,
// generates code in them, and builds, runs and tests them with the go
// command.
//
// Usage:
//
//	prea <command> [arguments]
//
// The commands are:
//
//	new        create a project
//	run        build and run the project
//	dev        run the project and restart it when its sources change
//	build      build the project into bin/<name>
//	tests      run the tests with the tests profile
//	generate   generate a preá or a middleware
//	migrate    manage the database migrations
//
// Run prea <command> --help for the arguments and flags of a command.
package main

import (
	"context"
	"fmt"
	"os"

	"github.com/urfave/cli/v3"
)

func main() {
	if err := app().Run(context.Background(), os.Args); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func app() *cli.Command {
	return &cli.Command{
		Name:  "prea",
		Usage: "Preá framework CLI",
		Commands: []*cli.Command{
			newCommand(),
			runCommand(),
			devCommand(),
			buildCommand(),
			testsCommand(),
			generateCommand(),
			migrateCommand(),
		},
	}
}
