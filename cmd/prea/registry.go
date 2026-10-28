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

// The names the registry and the generated preás agree on: registryFile
// lists each preá's `var Module` in its `var Modules`.
const (
	modulesVar = "Modules"
	moduleVar  = "Module"
)

// registered returns the registryFile of the project at dir with pkg's
// module added to `var Modules` and importPath to its imports. It doesn't
// write the file, so every check runs before any file is generated. It fails
// if registryFile has no `var Modules` list or parenthesized import block,
// or already imports a package named pkg.
func registered(dir, pkg, importPath string) ([]byte, error) {
	r, err := parseRegistry(dir)
	if err != nil {
		return nil, err
	}

	if err := r.check(pkg); err != nil {
		return nil, err
	}

	return r.add(pkg, importPath)
}

// registry is a parsed registryFile, with the places a new preá goes.
type registry struct {
	src     []byte
	fset    *token.FileSet
	file    *ast.File
	modules *ast.CompositeLit // the list of `var Modules`, or nil
	imports *ast.GenDecl      // the parenthesized import block, or nil
}

// parseRegistry reads and parses the registryFile of the project at dir.
func parseRegistry(dir string) (*registry, error) {
	src, err := os.ReadFile(filepath.Join(dir, registryFile))
	if err != nil {
		return nil, fmt.Errorf("%w: run prea from the project root", err)
	}

	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, registryFile, src, parser.ParseComments)
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", registryFile, err)
	}

	return &registry{
		src:     src,
		fset:    fset,
		file:    file,
		modules: modulesList(file),
		imports: importBlock(file),
	}, nil
}

// check fails if the registry has no `var Modules` list or parenthesized
// import block, or already imports a package named pkg.
func (r *registry) check(pkg string) error {
	if r.modules == nil {
		return fmt.Errorf("%s: `var %s = []*core.Module{...}` not found", registryFile, modulesVar)
	}

	if r.imports == nil {
		return fmt.Errorf("%s: parenthesized import block not found", registryFile)
	}

	i := slices.IndexFunc(r.file.Imports, func(is *ast.ImportSpec) bool { return importName(is) == pkg })
	if i >= 0 {
		return fmt.Errorf("%s already imports a package named %s (%s): pick another name", registryFile, pkg, r.file.Imports[i].Path.Value)
	}

	return nil
}

// add returns the registry's source with pkg's module appended to the
// modules list and importPath added to the import block, formatted with
// gofmt.
func (r *registry) add(pkg, importPath string) ([]byte, error) {
	entry := r.moduleEntry(pkg)
	anchor := importAnchor(r.imports, importPath)

	// The modules list comes after the imports: inserting it first keeps
	// the import's offset valid.
	src := slices.Insert(r.src, r.offset(r.modules.Rbrace), []byte(entry)...)
	src = slices.Insert(src, r.offset(anchor.End()), fmt.Appendf(nil, "\n%q", importPath)...)

	out, err := format.Source(src)
	if err != nil {
		return nil, fmt.Errorf("format %s: %w", registryFile, err)
	}

	return out, nil
}

// moduleEntry returns the text to append to the modules list for pkg, with
// a leading comma if the list's last element has none.
func (r *registry) moduleEntry(pkg string) string {
	entry := fmt.Sprintf("%s.%s,\n", pkg, moduleVar)
	if r.lastHasComma() {
		return entry
	}

	return ", " + entry
}

// lastHasComma reports whether the modules list is empty or a comma follows
// its last element.
func (r *registry) lastHasComma() bool {
	elts := r.modules.Elts
	if len(elts) == 0 {
		return true
	}

	tail := r.src[r.offset(elts[len(elts)-1].End()):r.offset(r.modules.Rbrace)]

	return bytes.Contains(tail, []byte(","))
}

// offset returns the byte offset of p in the registry's source.
func (r *registry) offset(p token.Pos) int {
	return r.fset.Position(p).Offset
}

// modulesList returns the list `var Modules = []*core.Module{...}` assigns,
// or nil if file doesn't declare it.
func modulesList(file *ast.File) *ast.CompositeLit {
	for _, spec := range declSpecs(file, token.VAR) {
		if list := modulesValue(spec.(*ast.ValueSpec)); list != nil {
			return list
		}
	}

	return nil
}

// modulesValue returns the list vs assigns to Modules, or nil if vs doesn't
// declare Modules alone with a composite literal.
func modulesValue(vs *ast.ValueSpec) *ast.CompositeLit {
	if len(vs.Names) != 1 || vs.Names[0].Name != modulesVar || len(vs.Values) != 1 {
		return nil
	}

	list, _ := vs.Values[0].(*ast.CompositeLit)

	return list
}

// importBlock returns the first parenthesized, non-empty import declaration
// of file, or nil if it has none.
func importBlock(file *ast.File) *ast.GenDecl {
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if ok && gen.Tok == token.IMPORT && gen.Lparen.IsValid() && len(gen.Specs) > 0 {
			return gen
		}
	}

	return nil
}

// importAnchor returns the import of block after which importPath goes:
// the last one under the same parent path, which keeps the project's preás
// together, or the block's last import if there is none.
func importAnchor(block *ast.GenDecl, importPath string) *ast.ImportSpec {
	parent := path.Dir(importPath) + "/"
	anchor := block.Specs[len(block.Specs)-1].(*ast.ImportSpec)

	for _, spec := range block.Specs {
		is := spec.(*ast.ImportSpec)
		if strings.HasPrefix(importPathOf(is), parent) {
			anchor = is
		}
	}

	return anchor
}

// declSpecs returns the specs of every top-level declaration of file of
// kind tok, such as token.VAR or token.IMPORT.
func declSpecs(file *ast.File, tok token.Token) []ast.Spec {
	var specs []ast.Spec

	for _, decl := range file.Decls {
		if gen, ok := decl.(*ast.GenDecl); ok && gen.Tok == tok {
			specs = append(specs, gen.Specs...)
		}
	}

	return specs
}

// importName returns the name is is used by in the file: its explicit name,
// or the last element of its path.
func importName(is *ast.ImportSpec) string {
	if is.Name != nil {
		return is.Name.Name
	}

	return path.Base(importPathOf(is))
}

// importPathOf returns the unquoted path of is.
func importPathOf(is *ast.ImportSpec) string {
	p, _ := strconv.Unquote(is.Path.Value)

	return p
}
