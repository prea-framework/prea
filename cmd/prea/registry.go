package main

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// registryFile is the file, relative to the project, that declares its preás
// in `var Modules`.
var registryFile = filepath.Join(preasDir, "preas.go")

// registered returns the registryFile of the project at dir with pkg.Module added to `var Modules` and
// importPath to its imports. It doesn't write the file, so every check runs
// before any file is generated. It fails if registryFile has no `var Modules`
// list or parenthesized import block, or already imports a package named pkg.
func registered(dir, pkg, importPath string) ([]byte, error) {
	src, err := os.ReadFile(filepath.Join(dir, registryFile))
	if err != nil {
		return nil, fmt.Errorf("%w: run prea from the project root", err)
	}

	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, registryFile, src, parser.ParseComments)
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", registryFile, err)
	}

	modules := findModulesList(file)
	if modules == nil {
		return nil, fmt.Errorf("%s: `var Modules = []*core.Module{...}` not found", registryFile)
	}
	for _, is := range file.Imports {
		if importName(is) == pkg {
			return nil, fmt.Errorf("%s already imports a package named %s (%s): pick another name", registryFile, pkg, is.Path.Value)
		}
	}
	lastImport := findLastImport(file, path.Dir(importPath)+"/")
	if lastImport == nil {
		return nil, fmt.Errorf("%s: parenthesized import block not found", registryFile)
	}

	offset := func(p token.Pos) int { return fset.Position(p).Offset }

	// Insert from the end of the file backwards so earlier offsets stay valid.
	entry := pkg + ".Module,\n"
	if n := len(modules.Elts); n > 0 && !bytes.Contains(src[offset(modules.Elts[n-1].End()):offset(modules.Rbrace)], []byte(",")) {
		entry = ", " + entry
	}
	src = slices.Insert(src, offset(modules.Rbrace), []byte(entry)...)
	src = slices.Insert(src, offset(lastImport.End()), []byte("\n"+strconv.Quote(importPath))...)

	out, err := format.Source(src)
	if err != nil {
		return nil, fmt.Errorf("format %s: %w", registryFile, err)
	}
	return out, nil
}

func importName(is *ast.ImportSpec) string {
	if is.Name != nil {
		return is.Name.Name
	}
	p, _ := strconv.Unquote(is.Path.Value)
	return path.Base(p)
}

// findModulesList returns the list of `var Modules`, or nil if file doesn't
// declare it.
func findModulesList(file *ast.File) *ast.CompositeLit {
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.VAR {
			continue
		}
		for _, spec := range gen.Specs {
			vs := spec.(*ast.ValueSpec)
			if len(vs.Names) == 1 && vs.Names[0].Name == "Modules" && len(vs.Values) == 1 {
				lit, _ := vs.Values[0].(*ast.CompositeLit)
				return lit
			}
		}
	}
	return nil
}

// findLastImport returns the last import of the parenthesized import block
// that starts with prefix, or the block's last import if none does. It
// returns nil if file has no such block.
func findLastImport(file *ast.File, prefix string) *ast.ImportSpec {
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.IMPORT || !gen.Lparen.IsValid() || len(gen.Specs) == 0 {
			continue
		}
		last := gen.Specs[len(gen.Specs)-1].(*ast.ImportSpec)
		for _, spec := range gen.Specs {
			if is := spec.(*ast.ImportSpec); strings.HasPrefix(is.Path.Value, `"`+prefix) {
				last = is
			}
		}
		return last
	}
	return nil
}
