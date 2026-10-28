package main

import (
	"context"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"

	"github.com/urfave/cli/v3"
)

const (
	preasDir      = "preas"
	middlewareDir = "middleware"
)

func generateCommand() *cli.Command {
	return &cli.Command{
		Name:    "generate",
		Aliases: []string{"gen", "g"},
		Usage:   "Generate framework code",
		Commands: []*cli.Command{
			{
				Name:      "prea",
				Aliases:   []string{"p"},
				Usage:     "Create a new preá (module, handler, service, repository, model and dtos)",
				ArgsUsage: "<name>",
				Action: withName(validName, validNameHint, func(_ context.Context, _ *cli.Command, name string) error {
					return generatePrea(".", name)
				}),
			},
			{
				Name:      "middleware",
				Aliases:   []string{"m"},
				Usage:     "Create a middleware component in " + middlewareDir,
				ArgsUsage: "<name>",
				Flags: []cli.Flag{&cli.BoolFlag{
					Name:  "func",
					Usage: "plain function instead of a component (no injection; usable as a global middleware)",
				}},
				Action: withName(validName, validNameHint, func(_ context.Context, cmd *cli.Command, name string) error {
					return generateMiddleware(".", name, cmd.Bool("func"))
				}),
			},
		},
	}
}

// withName returns an action that calls action with the command's only
// argument. It fails if there isn't exactly one argument, or if it doesn't
// match valid, telling the user the hint.
func withName(valid *regexp.Regexp, hint string, action func(ctx context.Context, cmd *cli.Command, name string) error) cli.ActionFunc {
	return func(ctx context.Context, cmd *cli.Command) error {
		if cmd.NArg() != 1 {
			return errors.New("expected exactly one argument: <name>")
		}
		name := cmd.Args().First()
		if !valid.MatchString(name) {
			return fmt.Errorf("invalid name %q: %s", name, hint)
		}
		return action(ctx, cmd, name)
	}
}

// generatePrea creates the preá name in preas/ of the project at dir and
// registers it in preas/preas.go. Every check runs before it writes a file,
// and a failed write removes the preá.
func generatePrea(dir, name string) error {
	p, err := newPrea(dir, name)
	if err != nil {
		return err
	}

	if err := p.write(dir); err != nil {
		return err
	}

	fmt.Printf("preá %q created at %s and registered in %s\n", p.data.Pkg, p.rel, registryFile)

	return nil
}

// generateMiddleware creates the middleware name in middleware/ of the
// project at dir: a component or, with plainFunc, a function. Every check
// runs before it writes the file.
func generateMiddleware(dir, name string, plainFunc bool) error {
	m, err := newMiddleware(dir, name, plainFunc)
	if err != nil {
		return err
	}

	if err := m.write(dir); err != nil {
		return err
	}

	fmt.Printf("middleware %s created at %s\n", m.data.Name, m.rel)

	return nil
}

// prea is a preá that passed every check and is ready to be written.
type prea struct {
	data     templateData
	rel      string // its directory, relative to the project
	registry []byte // preas/preas.go with the preá registered
}

// newPrea checks that the preá name can be created in the project at dir.
// It fails if the name is a Go keyword, the preá exists, or preas/preas.go
// can't register it. It writes nothing.
func newPrea(dir, name string) (*prea, error) {
	project, err := projectModule(dir)
	if err != nil {
		return nil, err
	}

	p := &prea{data: names(name)}
	p.data.Import = path.Join(project, preasDir, p.data.Pkg)
	p.rel = filepath.Join(preasDir, p.data.Pkg)

	if err := p.check(dir, name); err != nil {
		return nil, err
	}

	if p.registry, err = registered(dir, p.data.Pkg, p.data.Import); err != nil {
		return nil, fmt.Errorf("register module: %w", err)
	}

	return p, nil
}

// check fails if the preá's package is a Go keyword or the preá exists.
func (p *prea) check(dir, name string) error {
	if token.IsKeyword(p.data.Pkg) {
		return fmt.Errorf("invalid name %q: %s is a Go keyword", name, p.data.Pkg)
	}

	if exists(filepath.Join(dir, p.rel)) {
		return fmt.Errorf("preá %q already exists", p.data.Pkg)
	}

	return nil
}

// write renders the preá into the project at dir and registers it. On
// failure it removes the preá.
func (p *prea) write(dir string) (err error) {
	dst := filepath.Join(dir, p.rel)
	defer removeOnFailure(&err, dst)

	if err := renderTree(preaTemplates, dst, p.data); err != nil {
		return err
	}

	if err := os.WriteFile(filepath.Join(dir, registryFile), p.registry, 0o644); err != nil {
		return fmt.Errorf("register module: %w", err)
	}

	return nil
}

// middleware is a middleware that passed every check and is ready to be
// written.
type middleware struct {
	data     templateData
	rel      string // its file, relative to the project
	template string
}

// newMiddleware checks that the middleware name can be created in the
// project at dir. It fails if its file exists or its type is already
// declared in middleware/. It writes nothing.
func newMiddleware(dir, name string, plainFunc bool) (*middleware, error) {
	if _, err := projectModule(dir); err != nil {
		return nil, err
	}

	m := &middleware{data: names(name), template: middlewareTemplate(plainFunc)}
	m.data.Pkg = middlewareDir
	m.rel = filepath.Join(middlewareDir, m.data.Table+".go")

	if err := m.check(dir); err != nil {
		return nil, err
	}

	return m, nil
}

// check fails if the middleware's file exists or its type is already
// declared in middleware/.
func (m *middleware) check(dir string) error {
	if exists(filepath.Join(dir, m.rel)) {
		return fmt.Errorf("middleware %s already exists", m.rel)
	}

	file, err := declaredIn(filepath.Join(dir, middlewareDir), m.data.Name)
	if err != nil {
		return err
	}

	if file != "" {
		return fmt.Errorf("%s is already declared in %s", m.data.Name, file)
	}

	return nil
}

// write renders the middleware into the project at dir.
func (m *middleware) write(dir string) error {
	return render(filepath.Join(dir, m.rel), m.template, m.data)
}

// declaredIn returns the Go file of dir that declares name at the top
// level, or "" if none does.
func declaredIn(dir, name string) (string, error) {
	files, _ := filepath.Glob(filepath.Join(dir, "*.go"))
	for _, f := range files {
		found, err := declares(f, name)
		if err != nil {
			return "", err
		}
		if found {
			return f, nil
		}
	}

	return "", nil
}

// declares reports whether the Go file at path declares name at the top
// level.
func declares(path, name string) (bool, error) {
	file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
	if err != nil {
		return false, err
	}

	return slices.ContainsFunc(topLevelIdents(file), func(id *ast.Ident) bool { return id.Name == name }), nil
}

// topLevelIdents returns the identifiers file declares at the top level:
// functions, types, variables and constants. Methods are left out, since
// their names belong to their types.
func topLevelIdents(file *ast.File) []*ast.Ident {
	var idents []*ast.Ident
	for _, decl := range file.Decls {
		if fn, ok := decl.(*ast.FuncDecl); ok && fn.Recv == nil {
			idents = append(idents, fn.Name)
		}
		if gen, ok := decl.(*ast.GenDecl); ok {
			idents = append(idents, specIdents(gen.Specs)...)
		}
	}

	return idents
}

// specIdents returns the identifiers that type, variable and constant specs
// declare.
func specIdents(specs []ast.Spec) []*ast.Ident {
	var idents []*ast.Ident
	for _, spec := range specs {
		if ts, ok := spec.(*ast.TypeSpec); ok {
			idents = append(idents, ts.Name)
		}
		if vs, ok := spec.(*ast.ValueSpec); ok {
			idents = append(idents, vs.Names...)
		}
	}

	return idents
}
