package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/urfave/cli/v3"
)

// frameworkModule is the module path of the framework's root module.
const frameworkModule = "github.com/prea-framework/prea"

// frameworkModules are the modules a project needs, relative to
// frameworkModule: the root (prea.Run) and the ones it requires. --local
// points each one at a clone.
var frameworkModules = []string{"", "config", "core", "database", "di", "logger", "security"}

// projectName is what prea new accepts as a project name.
var projectName = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_-]*$`)

func newCommand() *cli.Command {
	return &cli.Command{
		Name:      "new",
		Usage:     "Create a project: main.go, preas/, config/ with the profiles, tests/ and a health preá",
		ArgsUsage: "<name>",
		Flags: []cli.Flag{
			&cli.StringFlag{Name: "module", Usage: "Go module path of the project, the start of its imports (default: the name), e.g. github.com/you/shop"},
			&cli.BoolFlag{Name: "with-db", Usage: "configure a database in the profiles and generate a CRUD preá (item)"},
			&cli.StringFlag{Name: "local", Usage: "use the framework from a local clone instead of downloading it (to develop the framework)"},
		},
		Action: withName(projectName, "start with a letter, then letters, digits, - or _", func(ctx context.Context, cmd *cli.Command, name string) error {
			return createProject(ctx, name, cmp.Or(cmd.String("module"), name), cmd.Bool("with-db"), cmd.String("local"))
		}),
	}
}

// createProject creates the project name: it renders templates/new into
// the directory name and resolves the framework, from a clone at local or,
// when local is empty, the latest published version. Every check runs before
// it writes a file, and a failed step removes the project.
func createProject(ctx context.Context, name, module string, withDB bool, local string) error {
	p, err := newProject(name, module, withDB, local)
	if err != nil {
		return err
	}

	if err := p.write(ctx); err != nil {
		return err
	}

	fmt.Printf("project %s created: cd %s && cp .env.example .env && prea dev\n", name, name)

	return nil
}

// project is a project that passed every check and is ready to be written.
type project struct {
	dir   string
	clone string // absolute path of a framework clone, or "" for the published framework
	data  templateData
}

// newProject checks that the project name can be created: its directory
// must not exist or must be empty, and local, if set, must be a clone of the
// framework. It writes nothing.
func newProject(name, module string, withDB bool, local string) (*project, error) {
	if hasFiles(name) {
		return nil, fmt.Errorf("%s already exists and is not empty", name)
	}

	clone, err := frameworkClone(local)
	if err != nil {
		return nil, err
	}

	data := templateData{Name: name, Module: module, Framework: frameworkModule, WithDB: withDB}

	return &project{dir: name, clone: clone, data: data}, nil
}

// write creates the project's directory and runs every step in it. On
// failure it removes the directory.
func (p *project) write(ctx context.Context) (err error) {
	if err := os.MkdirAll(p.dir, 0o755); err != nil {
		return err
	}
	defer removeOnFailure(&err, p.dir)

	steps := []func(context.Context) error{p.render, p.requireClone, p.generateItem, p.tidy}
	for _, step := range steps {
		if err := step(ctx); err != nil {
			return err
		}
	}

	return nil
}

// render renders templates/new into the project.
func (p *project) render(context.Context) error {
	return renderTree(newTemplates, p.dir, p.data)
}

// requireClone takes every framework module from the clone, if there is one.
func (p *project) requireClone(context.Context) error {
	if p.clone == "" {
		return nil
	}

	return appendFile(filepath.Join(p.dir, "go.mod"), cloneRequires(p.clone))
}

// generateItem generates the CRUD preá item, if the project has a database.
func (p *project) generateItem(context.Context) error {
	if !p.data.WithDB {
		return nil
	}

	return generatePrea(p.dir, "item")
}

// tidy resolves the project's dependencies. Without a require, go mod tidy
// resolves the framework to its latest version.
func (p *project) tidy(ctx context.Context) error {
	if err := goCmd(ctx, p.dir, nil, "mod", "tidy"); err != nil {
		return fmt.Errorf("go mod tidy: %w", err)
	}

	return nil
}

// frameworkClone returns the absolute path of the framework clone at dir,
// or "" if dir is empty. It fails if dir has no prea.go.
func frameworkClone(dir string) (string, error) {
	if dir == "" {
		return "", nil
	}

	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}

	if !exists(filepath.Join(abs, "prea.go")) {
		return "", fmt.Errorf("--local %s: not a clone of the framework (no prea.go)", abs)
	}

	return abs, nil
}

// cloneRequires returns the go.mod lines that take every framework module
// from the clone at dir.
func cloneRequires(dir string) string {
	var b strings.Builder

	fmt.Fprintf(&b, "\nrequire %s v0.0.0\n", frameworkModule)
	for _, m := range frameworkModules {
		fmt.Fprintf(&b, "\nreplace %s => %s\n", path.Join(frameworkModule, m), filepath.Join(dir, m))
	}

	return b.String()
}

// appendFile appends text to the existing file name.
func appendFile(name, text string) error {
	f, err := os.OpenFile(name, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		return err
	}

	_, err = f.WriteString(text)

	return errors.Join(err, f.Close())
}

// hasFiles reports whether dir exists and has any entry.
func hasFiles(dir string) bool {
	entries, err := os.ReadDir(dir)

	return err == nil && len(entries) > 0
}

// projectModule returns the module path declared in the go.mod of the
// project at dir. It fails if there's no go.mod, which means dir isn't the
// project root.
func projectModule(dir string) (string, error) {
	data, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	if err != nil {
		return "", errors.New("go.mod not found: run prea from the project root")
	}

	for line := range strings.Lines(string(data)) {
		mod, ok := strings.CutPrefix(strings.TrimSpace(line), "module ")
		if ok {
			return strings.Trim(strings.TrimSpace(mod), `"`), nil
		}
	}

	return "", errors.New("go.mod: module directive not found")
}
