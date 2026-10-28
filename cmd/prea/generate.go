package main

import (
	"cmp"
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
					return generatePrea(name)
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
					return generateMiddleware(name, cmd.Bool("func"))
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

// generatePrea creates the preá name in preas/ and registers it in
// preas/preas.go. Every check runs before it writes a file, and a failed
// write removes the preá.
func generatePrea(name string) error {
	project, err := projectModule()
	if err != nil {
		return err
	}

	data := names(name)
	pkg := data.Pkg
	if token.IsKeyword(pkg) {
		return fmt.Errorf("invalid name %q: %s is a Go keyword", name, pkg)
	}
	data.Import = path.Join(project, preasDir, pkg)
	dir := filepath.Join(preasDir, pkg)

	if _, err := os.Stat(dir); err == nil {
		return fmt.Errorf("preá %q already exists", pkg)
	}
	registry, err := registered(pkg, data.Import)
	if err != nil {
		return fmt.Errorf("register module: %w", err)
	}

	if err := renderAll(dir, data); err != nil {
		os.RemoveAll(dir)
		return err
	}

	if err := os.WriteFile(registryFile, registry, 0o644); err != nil {
		os.RemoveAll(dir)
		return fmt.Errorf("register module: %w", err)
	}

	fmt.Printf("preá %q created at %s and registered in %s\n", pkg, dir, registryFile)
	return nil
}

// generateMiddleware creates the middleware name in middleware/: a component
// or, with plainFunc, a function. It fails without writing if the file or a
// declaration with the type's name already exists.
func generateMiddleware(name string, plainFunc bool) error {
	if _, err := projectModule(); err != nil {
		return err
	}

	data := names(name)
	data.Pkg = "middleware"
	dst := filepath.Join(middlewareDir, data.Table+".go")
	if _, err := os.Stat(dst); err == nil {
		return fmt.Errorf("middleware %s already exists", dst)
	}
	if file, ok, err := declaredIn(middlewareDir, data.Name); err != nil || ok {
		return cmp.Or(err, fmt.Errorf("%s is already declared in %s", data.Name, file))
	}

	tmpl := "templates/middleware.tmpl"
	if plainFunc {
		tmpl = "templates/middleware_func.tmpl"
	}
	if err := render(dst, tmpl, data); err != nil {
		return err
	}

	fmt.Printf("middleware %s created at %s\n", data.Name, dst)
	return nil
}

// declaredIn reports the file of dir that declares name at the top level.
func declaredIn(dir, name string) (string, bool, error) {
	files, _ := filepath.Glob(filepath.Join(dir, "*.go"))
	for _, f := range files {
		file, err := parser.ParseFile(token.NewFileSet(), f, nil, parser.SkipObjectResolution)
		if err != nil {
			return "", false, err
		}
		for _, decl := range file.Decls {
			switch d := decl.(type) {
			case *ast.FuncDecl:
				if d.Recv == nil && d.Name.Name == name {
					return f, true, nil
				}
			case *ast.GenDecl:
				for _, spec := range d.Specs {
					switch sp := spec.(type) {
					case *ast.TypeSpec:
						if sp.Name.Name == name {
							return f, true, nil
						}
					case *ast.ValueSpec:
						for _, n := range sp.Names {
							if n.Name == name {
								return f, true, nil
							}
						}
					}
				}
			}
		}
	}
	return "", false, nil
}
