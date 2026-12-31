package starter

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"path"
	"strconv"
	"strings"
)

// splitFactories separates adapter ownership from application registration.
func splitFactories(source, module string) (string, string, error) {
	start := strings.Index(source, " closers:=")
	hasInspect := strings.Contains(source, " var inspector *inspect.Inspector")
	if hasInspect {
		start = strings.Index(source, " var inspector *inspect.Inspector")
	}
	end := strings.Index(source, " resourceCount:=")
	if start < 0 || end < 0 {
		return "", "", fmt.Errorf("missing driver boundaries")
	}
	header := source[:strings.Index(source, "// New constructs")]
	factory := strings.Replace(header, "package bootstrap", "package drivers", 1) + `// Resources owns the explicitly selected adapters.
type Resources struct {
 // Options supplies typed framework dependencies.
 Options *app.Options
 // Close releases owned adapters in reverse order.
 Close func(context.Context)error
 // Infrastructure initializes adapter-owned schemas on explicit migration commands.
 Infrastructure []func(context.Context)error
}
// New opens configured adapters without registering application components.
func New(ctx context.Context,cfg config.Config)(result *Resources,err error){
` + source[start:end] + "return &Resources{Options:op,Close:closeResources,Infrastructure:infrastructure},nil\n}\n"
	prefix := source[start:strings.Index(source, " op:=")]
	if hasInspect {
		factory = strings.Replace(factory, "type Resources struct {", "type Resources struct {\n // Inspector is optional activity collection owned by Close.\n Inspector *inspect.Inspector", 1)
		factory = strings.Replace(factory, "return &Resources{Options:op,", "return &Resources{Inspector:inspector,Options:op,", 1)
		prefix = strings.Replace(prefix, " var inspector *inspect.Inspector\n", "", 1)
		prefix = strings.Replace(prefix, "if inspector!=nil{if err:=inspector.Close(ctx);err!=nil{return err}};", "", 1)
	}
	application := source[:start] + prefix + ` owned,err:=drivers.New(ctx,cfg);if err!=nil{return nil,err};closers=append(closers,owned.Close);op:=owned.Options;infrastructure:=owned.Infrastructure
` + source[end:]
	if hasInspect {
		application = strings.Replace(application, "op:=owned.Options;", "inspector:=owned.Inspector;op:=owned.Options;", 1)
	}
	application = strings.Replace(application, "import(", "import(\n drivers "+strconv.Quote(module+"/bootstrap/drivers")+"\n", 1)
	application, err := pruneImports(application)
	if err != nil {
		return "", "", err
	}
	factory, err = pruneImports(factory)
	return application, factory, err
}

// pruneImports retains only package selectors used by each generated factory.
func pruneImports(source string) (string, error) {
	set := token.NewFileSet()
	file, err := parser.ParseFile(set, "generated.go", source, parser.ParseComments)
	if err != nil {
		return "", err
	}
	used := map[string]bool{}
	ast.Inspect(file, func(n ast.Node) bool {
		if selector, ok := n.(*ast.SelectorExpr); ok {
			if id, ok := selector.X.(*ast.Ident); ok {
				used[id.Name] = true
			}
		}
		return true
	})
	for _, decl := range file.Decls {
		group, ok := decl.(*ast.GenDecl)
		if !ok || group.Tok != token.IMPORT {
			continue
		}
		kept := group.Specs[:0]
		for _, spec := range group.Specs {
			imp := spec.(*ast.ImportSpec)
			value, _ := strconv.Unquote(imp.Path.Value)
			name := path.Base(value)
			if imp.Name != nil {
				name = imp.Name.Name
			}
			if name == "_" || used[name] {
				kept = append(kept, spec)
			}
		}
		group.Specs = kept
	}
	var buffer bytes.Buffer
	err = format.Node(&buffer, set, file)
	return buffer.String(), err
}
