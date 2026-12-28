package starter

import (
	"bytes"
	"errors"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Scaffold creates a component without compiling or connecting to application services.
// An exclusive project lock serializes generators; registry publication uses atomic rename.
func Scaffold(root string, manifest Manifest, kind, name string) (string, error) {
	if manifest.Version != 2 || manifest.Skeleton != 2 {
		return "", errors.New("unsupported skeleton; regenerate with hypercube new")
	}
	if !token.IsIdentifier(name) || token.Lookup(name).IsKeyword() || name == "_" {
		return "", errors.New("name must be a Go identifier")
	}
	if (kind == "migration" || kind == "seeder") && !manifest.SQL {
		return "", errors.New("this scaffold requires a SQL database")
	}
	if kind == "job" && !manifest.Queue {
		return "", errors.New("this scaffold requires a queue")
	}
	lock := filepath.Join(root, ".hypercube-scaffold.lock")
	f, err := os.OpenFile(lock, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return "", fmt.Errorf("acquire scaffold lock: %w", err)
	}
	_ = f.Close()
	defer func() { _ = os.Remove(lock) }()
	var path, source, registry string
	switch kind {
	case "migration":
		if !regexp.MustCompile(`^[a-z][a-z0-9_]*$`).MatchString(name) {
			return "", errors.New("migration names must be lower snake_case")
		}
		path = "database/migrations/" + time.Now().UTC().Format("20060102150405.000000000") + "_" + name + ".sql"
		source = "-- +migrate up\n-- TODO: implement forward SQL\n\n-- +migrate down\n-- TODO: implement rollback SQL\n"
	case "handler":
		path = "app/handlers/" + strings.ToLower(name) + ".go"
		source = fmt.Sprintf("package handlers\nimport \"github.com/go-hypercube/go-hypercube/web\"\n// %s handles an application request.\nfunc %s(c *web.Context) error {return c.Text(501,\"not implemented\")}\n", name, name)
	case "seeder", "job", "command":
		directory, pkg, framework, method, signature := "database/seeders", "seeders", "seeder", "Run", "ctx context.Context, scope *seeder.App"
		result, body := "error", "return errors.New(\"not implemented\")"
		if kind == "job" {
			directory, pkg, framework, method, signature = "app/jobs", "jobs", "job", "Handle", "ctx context.Context, scope *job.App, payload []byte"
		}
		if kind == "command" {
			directory, pkg, framework, method, signature = "app/commands", "commands", "cmd", "Run", "ctx context.Context, scope *cmd.App"
			result = "(any,error)"
			body = "return nil,errors.New(\"not implemented\")"
		}
		path = directory + "/" + strings.ToLower(name) + ".go"
		registry = directory + "/registry.go"
		source = fmt.Sprintf("package %s\nimport(\"context\";\"errors\";\"github.com/go-hypercube/go-hypercube/%s\")\n// %s is an application %s.\ntype %s struct{}\n// Name identifies this %s.\nfunc(%s)Name()string{return %q}\n// %s executes this %s.\nfunc(%s)%s(%s)%s{%s}\n", pkg, framework, name, kind, name, kind, name, name, method, kind, name, method, signature, result, body)
	default:
		return "", fmt.Errorf("unknown scaffold %q", kind)
	}
	target := filepath.Join(root, path)
	if _, err := os.Lstat(target); err == nil {
		return "", errors.New("target already exists")
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	if kind != "migration" {
		// Parse all package declarations before writing to catch duplicate exported names.
		entries, err := os.ReadDir(filepath.Dir(target))
		if err != nil {
			return "", err
		}
		for _, entry := range entries {
			if !strings.HasSuffix(entry.Name(), ".go") {
				continue
			}
			file, err := parser.ParseFile(token.NewFileSet(), filepath.Join(filepath.Dir(target), entry.Name()), nil, 0)
			if err != nil {
				return "", err
			}
			if file.Scope.Lookup(name) != nil {
				return "", errors.New("declaration already exists")
			}
		}
		formatted, err := format.Source([]byte(source))
		if err != nil {
			return "", err
		}
		source = string(formatted)
	}
	var updated []byte
	if registry != "" {
		updated, err = appendRegistry(filepath.Join(root, registry), name, kind)
		if err != nil {
			return "", err
		}
	}
	// Prepare the new registry before creating the component. Failure leaves no target.
	var staged string
	if registry != "" {
		temp, err := os.CreateTemp(filepath.Dir(target), ".registry-*")
		if err != nil {
			return "", err
		}
		staged = temp.Name()
		defer func() { _ = os.Remove(staged) }()
		_, err = temp.Write(updated)
		if err == nil {
			err = temp.Chmod(0o644)
		}
		err = errors.Join(err, temp.Close())
		if err != nil {
			return "", err
		}
	}
	output, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return "", err
	}
	_, err = output.WriteString(source)
	err = errors.Join(err, output.Close())
	if err != nil {
		_ = os.Remove(target)
		return "", err
	}
	if registry != "" {
		if err = os.Rename(staged, filepath.Join(root, registry)); err != nil {
			_ = os.Remove(target)
			return "", err
		}
	}
	return path, nil
}

// appendRegistry accepts only the designated, explicit literal registry function.
func appendRegistry(path, name, kind string) ([]byte, error) {
	set := token.NewFileSet()
	file, err := parser.ParseFile(set, path, nil, parser.ParseComments)
	if err != nil {
		return nil, err
	}
	var registry *ast.FuncDecl
	for _, decl := range file.Decls {
		if fn, ok := decl.(*ast.FuncDecl); ok && fn.Name.Name == "Registry" && fn.Recv == nil {
			if registry != nil {
				return nil, errors.New("ambiguous registry")
			}
			registry = fn
		}
	}
	if registry == nil || registry.Body == nil || len(registry.Body.List) != 1 {
		return nil, errors.New("unsupported Registry: expected a single slice literal return")
	}
	statement, ok := registry.Body.List[0].(*ast.ReturnStmt)
	if !ok || len(statement.Results) != 1 {
		return nil, errors.New("unsupported Registry return")
	}
	literal, ok := statement.Results[0].(*ast.CompositeLit)
	if !ok {
		return nil, errors.New("unsupported Registry literal")
	}
	expected := map[string]string{"command": "cmd.Command", "job": "job.Job", "seeder": "seeder.Seeder"}[kind]
	var signature bytes.Buffer
	if registry.Type.Params.NumFields() != 0 || registry.Type.Results == nil || registry.Type.Results.NumFields() != 1 {
		return nil, errors.New("unsupported registry signature")
	}
	if err := format.Node(&signature, set, registry.Type.Results.List[0].Type); err != nil {
		return nil, err
	}
	if signature.String() != "[]"+expected {
		return nil, errors.New("unsupported registry result type")
	}
	signature.Reset()
	if err := format.Node(&signature, set, literal.Type); err != nil {
		return nil, err
	}
	if signature.String() != "[]"+expected {
		return nil, errors.New("unsupported registry literal type")
	}
	array, ok := literal.Type.(*ast.ArrayType)
	if !ok || array.Len != nil {
		return nil, errors.New("registry must return a slice literal")
	}
	for _, item := range literal.Elts {
		value, ok := item.(*ast.CompositeLit)
		if !ok {
			return nil, errors.New("unsupported Registry element")
		}
		id, ok := value.Type.(*ast.Ident)
		if !ok {
			return nil, errors.New("unsupported Registry element type")
		}
		if id.Name == name {
			return nil, errors.New("component already registered")
		}
	}
	// Insert at the literal's closing brace to preserve all unrelated source and comments byte for byte.
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	offset := set.Position(literal.Rbrace).Offset
	prefix := ""
	if len(literal.Elts) > 0 {
		last := set.Position(literal.Elts[len(literal.Elts)-1].End()).Offset
		if !bytes.Contains(data[last:offset], []byte(",")) {
			prefix = ","
		}
	}
	result := append([]byte{}, data[:offset]...)
	result = append(result, []byte(prefix+name+"{},")...)
	result = append(result, data[offset:]...)
	if _, err = parser.ParseFile(token.NewFileSet(), path, result, parser.AllErrors); err != nil {
		return nil, err
	}
	return result, nil
}
