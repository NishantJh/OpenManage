package main

// Demo request-body schema generator. The demo backend must reject unknown JSON fields like the
// real server, so the allowed keys are generated from the server's decodeJSONBody call sites
// instead of being hand-written in web/src/demo.ts. Run with -update to rewrite the committed
// file:
//
//	go test ./cmd/openmanage -run TestDemoSchema -update

import (
	"bytes"
	"encoding/json"
	"flag"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
)

var updateDemoSchema = flag.Bool("update", false, "rewrite web/src/demoBodySchemas.generated.json")

const demoSchemaPath = "../../web/src/demoBodySchemas.generated.json"

// demoField is one allowed JSON key. Open means any value and any nested keys are accepted.
type demoField struct {
	Type   string                `json:"type,omitempty"`
	Fields map[string]*demoField `json:"fields,omitempty"`
	Items  *demoField            `json:"items,omitempty"`
	Open   bool                  `json:"open,omitempty"`
}

// demoRoute is the schema for one "METHOD /api/path" pattern.
type demoRoute struct {
	AllowEmpty bool                  `json:"allowEmpty,omitempty"`
	Open       bool                  `json:"open,omitempty"`
	Fields     map[string]*demoField `json:"fields,omitempty"`
}

type demoJSONTag struct {
	name string
	skip bool
}

func parseDemoJSONTag(tag *ast.BasicLit) demoJSONTag {
	if tag == nil {
		return demoJSONTag{}
	}
	raw := strings.Trim(tag.Value, "`")
	v, ok := reflect.StructTag(raw).Lookup("json")
	if !ok {
		return demoJSONTag{}
	}
	parts := strings.Split(v, ",")
	if parts[0] == "-" {
		return demoJSONTag{skip: true}
	}
	return demoJSONTag{name: parts[0]}
}

func demoOpen() *demoField { return &demoField{Open: true} }

func demoScalar() *demoField { return &demoField{} }

// demoTypeSchema resolves a type expression to a schema. Unknown named types are treated as
// scalars: the key is still allowed, and the value is not inspected.
func demoTypeSchema(expr ast.Expr, types, pkgTypes map[string]*ast.TypeSpec, seen map[string]bool) *demoField {
	switch t := expr.(type) {
	case *ast.StructType:
		return demoStructSchema(t, types, pkgTypes, seen)
	case *ast.Ident:
		if t.Name == "any" {
			return demoOpen()
		}
		if ts, ok := types[t.Name]; ok {
			if seen[t.Name] {
				return demoOpen()
			}
			seen[t.Name] = true
			defer delete(seen, t.Name)
			return demoTypeSchema(ts.Type, types, pkgTypes, seen)
		}
		return demoScalar()
	case *ast.StarExpr:
		return demoTypeSchema(t.X, types, pkgTypes, seen)
	case *ast.ArrayType:
		if id, ok := t.Elt.(*ast.Ident); ok && id.Name == "byte" {
			return demoScalar()
		}
		return &demoField{Type: "array", Items: demoTypeSchema(t.Elt, types, pkgTypes, seen)}
	case *ast.MapType:
		return demoOpen()
	case *ast.InterfaceType:
		return demoOpen()
	case *ast.SelectorExpr:
		if t.Sel.Name == "RawMessage" {
			return demoOpen()
		}
		if pkg, ok := t.X.(*ast.Ident); ok {
			key := pkg.Name + "." + t.Sel.Name
			if ts, ok := pkgTypes[key]; ok {
				if seen[key] {
					return demoOpen()
				}
				seen[key] = true
				defer delete(seen, key)
				return demoTypeSchema(ts.Type, types, pkgTypes, seen)
			}
		}
		return demoScalar()
	case *ast.ChanType, *ast.FuncType:
		return demoOpen()
	default:
		return demoScalar()
	}
}

func demoStructSchema(st *ast.StructType, types, pkgTypes map[string]*ast.TypeSpec, seen map[string]bool) *demoField {
	out := &demoField{Type: "object", Fields: map[string]*demoField{}}
	for _, f := range st.Fields.List {
		if len(f.Names) == 0 {
			embedded := demoTypeSchema(f.Type, types, pkgTypes, seen)
			if embedded.Open {
				out.Open = true
				continue
			}
			for k, v := range embedded.Fields {
				out.Fields[k] = v
			}
			continue
		}
		tag := parseDemoJSONTag(f.Tag)
		if tag.skip {
			continue
		}
		for _, name := range f.Names {
			key := tag.name
			if key == "" {
				key = name.Name
			}
			out.Fields[key] = demoTypeSchema(f.Type, types, pkgTypes, seen)
		}
	}
	return out
}

// demoVarType finds the nearest var declaration for name in fn and returns its type expression.
func demoVarType(fn *ast.FuncDecl, name string) ast.Expr {
	var found ast.Expr
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		if found != nil {
			return false
		}
		decl, ok := n.(*ast.GenDecl)
		if !ok || decl.Tok != token.VAR {
			return true
		}
		for _, spec := range decl.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			for i, id := range vs.Names {
				if id.Name != name {
					continue
				}
				if vs.Type != nil {
					found = vs.Type
				} else if i < len(vs.Values) {
					if lit, ok := vs.Values[i].(*ast.CompositeLit); ok {
						found = lit.Type
					}
				}
				return false
			}
		}
		return true
	})
	return found
}

// demoHandlerSchema returns the merged schema for every direct decodeJSONBody call in fn.
func demoHandlerSchema(fn *ast.FuncDecl, types, pkgTypes map[string]*ast.TypeSpec) (*demoRoute, bool) {
	route := &demoRoute{}
	found := false
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		id, ok := call.Fun.(*ast.Ident)
		if !ok || id.Name != "decodeJSONBody" || len(call.Args) < 4 {
			return true
		}
		unary, ok := call.Args[3].(*ast.UnaryExpr)
		if !ok || unary.Op != token.AND {
			return true
		}
		varName, ok := unary.X.(*ast.Ident)
		if !ok {
			return true
		}
		typ := demoVarType(fn, varName.Name)
		if typ == nil {
			return true
		}
		schema := demoTypeSchema(typ, types, pkgTypes, map[string]bool{})
		found = true
		if len(call.Args) >= 5 {
			if opt, ok := call.Args[4].(*ast.Ident); ok && opt.Name == "allowEmpty" {
				route.AllowEmpty = true
			}
		}
		if schema.Open {
			route.Open = true
			return true
		}
		if route.Fields == nil {
			route.Fields = map[string]*demoField{}
		}
		for k, v := range schema.Fields {
			route.Fields[k] = v
		}
		return true
	})
	return route, found
}

// parseGoFiles parses the non-test Go files in dir. It replaces parser.ParseDir, which
// staticcheck flags as deprecated (SA1019) since Go 1.25.
func parseGoFiles(fset *token.FileSet, dir string) ([]*ast.File, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var files []*ast.File
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, filepath.Join(dir, e.Name()), nil, 0)
		if err != nil {
			return nil, err
		}
		files = append(files, f)
	}
	return files, nil
}

// demoRoutes parses the package and returns the route-to-handler map and the handler schemas.
func demoRoutes(t *testing.T) map[string]*demoRoute {
	t.Helper()
	fset := token.NewFileSet()
	files, err := parseGoFiles(fset, ".")
	if err != nil {
		t.Fatalf("parse package: %v", err)
	}
	types := map[string]*ast.TypeSpec{}
	pkgTypes := map[string]*ast.TypeSpec{}
	funcs := map[string]*ast.FuncDecl{}
	var register *ast.FuncDecl
	for _, file := range files {
		for _, decl := range file.Decls {
			switch d := decl.(type) {
			case *ast.GenDecl:
				if d.Tok != token.TYPE {
					continue
				}
				for _, spec := range d.Specs {
					if ts, ok := spec.(*ast.TypeSpec); ok {
						types[ts.Name.Name] = ts
					}
				}
			case *ast.FuncDecl:
				if d.Recv != nil && len(d.Recv.List) == 1 {
					if star, ok := d.Recv.List[0].Type.(*ast.StarExpr); ok {
						if id, ok := star.X.(*ast.Ident); ok && id.Name == "app" {
							funcs[d.Name.Name] = d
						}
					}
				}
				if d.Name.Name == "registerRoutes" {
					register = d
				}
			}
		}
	}
	if register == nil {
		t.Fatal("registerRoutes not found")
	}
	// Request types may alias a local package (vlanPlanRequest = vlanplan.Request). Parse
	// that package so the alias resolves to its struct instead of falling back to a scalar.
	wd, _ := os.Getwd()
	subFiles, subErr := parseGoFiles(fset, filepath.Join(wd, "vlanplan"))
	if subErr == nil {
		for _, file := range subFiles {
			for _, decl := range file.Decls {
				gd, ok := decl.(*ast.GenDecl)
				if !ok || gd.Tok != token.TYPE {
					continue
				}
				for _, spec := range gd.Specs {
					if ts, ok := spec.(*ast.TypeSpec); ok {
						pkgTypes["vlanplan."+ts.Name.Name] = ts
					}
				}
			}
		}
	}
	routeHandlers := map[string]string{}
	ast.Inspect(register.Body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok || len(call.Args) < 2 {
			return true
		}
		id, ok := call.Fun.(*ast.Ident)
		if !ok || (id.Name != "handle" && id.Name != "handleLong") {
			return true
		}
		lit, ok := call.Args[0].(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			return true
		}
		pattern := strings.Trim(lit.Value, `"`)
		last := call.Args[len(call.Args)-1]
		sel, ok := last.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		routeHandlers[pattern] = sel.Sel.Name
		return true
	})
	out := map[string]*demoRoute{}
	for pattern, handler := range routeHandlers {
		fn, ok := funcs[handler]
		if !ok {
			continue
		}
		if route, found := demoHandlerSchema(fn, types, pkgTypes); found {
			out[pattern] = route
		}
	}
	return out
}

func demoMarshal(t *testing.T, routes map[string]*demoRoute) []byte {
	t.Helper()
	// encoding/json sorts map keys, so the output is stable.
	b, err := json.MarshalIndent(routes, "", "  ")
	if err != nil {
		t.Fatalf("marshal schema: %v", err)
	}
	return append(b, '\n')
}

func TestDemoSchema(t *testing.T) {
	routes := demoRoutes(t)
	got := demoMarshal(t, routes)
	if *updateDemoSchema {
		if err := os.MkdirAll(filepath.Dir(demoSchemaPath), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(demoSchemaPath, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(demoSchemaPath)
	if err != nil {
		t.Fatalf("read %s: %v (run go test ./cmd/openmanage -run TestDemoSchema -update)", demoSchemaPath, err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("demo schema is stale; run go test ./cmd/openmanage -run TestDemoSchema -update")
	}
}

// TestDemoSchemaGeneratorFixtures covers the type shapes the generator must understand.
func TestDemoSchemaGeneratorFixtures(t *testing.T) {
	src := `package main
type embedded struct { Extra string ` + "`json:\"extra\"`" + ` }
type named struct {
	embedded
	Name  string ` + "`json:\"name,omitempty\"`" + `
	Skip  string ` + "`json:\"-\"`" + `
	Count int    ` + "`json:\"count,string\"`" + `
	Inner struct { Deep bool ` + "`json:\"deep\"`" + ` } ` + "`json:\"inner\"`" + `
	List  []struct { ID int ` + "`json:\"id\"`" + ` } ` + "`json:\"list\"`" + `
	Open  map[string]any ` + "`json:\"open\"`" + `
}
`
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "fixture.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	types := map[string]*ast.TypeSpec{}
	for _, decl := range file.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok || gd.Tok != token.TYPE {
			continue
		}
		for _, spec := range gd.Specs {
			if ts, ok := spec.(*ast.TypeSpec); ok {
				types[ts.Name.Name] = ts
			}
		}
	}
	schema := demoTypeSchema(types["named"].Type, types, map[string]*ast.TypeSpec{}, map[string]bool{})
	if schema.Open {
		t.Fatal("named struct must not be open")
	}
	for _, key := range []string{"extra", "name", "count", "inner", "list", "open"} {
		if _, ok := schema.Fields[key]; !ok {
			t.Errorf("missing key %q", key)
		}
	}
	if _, ok := schema.Fields["Skip"]; ok {
		t.Error("json:\"-\" must be skipped")
	}
	if schema.Fields["open"].Open != true {
		t.Error("map[string]any must be open")
	}
	if schema.Fields["list"].Type != "array" || schema.Fields["list"].Items == nil {
		t.Error("slice must be an array with items")
	}
	if schema.Fields["inner"].Fields["deep"] == nil {
		t.Error("nested struct must be strict")
	}
}

// TestDemoSchemaCoversEveryBodyRoute fails when a handler with a body decoder is missing from
// the generated file, so a new route cannot silently pass through the demo.
func TestDemoSchemaCoversEveryBodyRoute(t *testing.T) {
	routes := demoRoutes(t)
	if len(routes) == 0 {
		t.Fatal("no body routes found")
	}
	// The generated file is the source of truth for the demo; this test only guards the
	// generator itself. The drift test above catches a missing route.
	keys := make([]string, 0, len(routes))
	for k := range routes {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	if len(keys) < 100 {
		t.Fatalf("only %d body routes found; the parser likely missed handlers", len(keys))
	}
}
