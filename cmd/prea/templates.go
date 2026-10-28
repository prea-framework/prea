package main

import (
	"bytes"
	"embed"
	"fmt"
	"go/format"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"text/template"
)

// templatesFS holds the templates of the generated code. The all: prefix
// keeps the dotfiles, like .gitignore.
//
//go:embed all:templates
var templatesFS embed.FS

// templateData is what the templates see.
type templateData struct {
	Pkg       string // package and directory: orderitem (Go packages have no "_")
	Name      string // types: OrderItem
	Table     string // order_item
	Route     string // order-item
	Framework string
	Import    string
	Module    string // the project's module path, for prea new
	WithDB    bool   // prea new --with-db
}

// renderTree renders every template under root, a directory of
// templatesFS, into dst: root/<path>.tmpl becomes dst/<path>.
func renderTree(root, dst string, data templateData) error {
	return fs.WalkDir(templatesFS, root, func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		rel := strings.TrimSuffix(strings.TrimPrefix(name, root+"/"), ".tmpl")
		return render(filepath.Join(dst, filepath.FromSlash(rel)), name, data)
	})
}

// render executes the template name with data into dst, creating its
// directory. A .go dst is formatted with gofmt; a template that doesn't
// produce valid Go fails.
func render(dst, name string, data templateData) error {
	tmpl, err := template.ParseFS(templatesFS, name)
	if err != nil {
		return fmt.Errorf("parse %s: %w", name, err)
	}

	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, data); err != nil {
		return fmt.Errorf("render %s: %w", name, err)
	}

	src := buf.Bytes()
	if strings.HasSuffix(dst, ".go") {
		if src, err = format.Source(src); err != nil {
			return fmt.Errorf("format %s: %w", name, err)
		}
	}

	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	return os.WriteFile(dst, src, 0o644)
}
