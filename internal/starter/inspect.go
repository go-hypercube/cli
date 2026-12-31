package starter

import "strings"

// inspectFiles renders application-owned privacy, authorization and SQL plumbing.
func inspectFiles(o Options) map[string]string {
	drivers := inspectDriversTemplate
	store := "var store inspect.Store"
	if o.InspectStore == "sql" {
		store += `;store,err:=inspect.NewSQLStore(db,dialect,cfg.Inspect.Application,inspect.StoreOptions{});if err!=nil{return nil,err}`
	}
	drivers = strings.Replace(drivers, "STORE", store, 1)
	return map[string]string{
		"bootstrap/drivers/inspect.go": strings.ReplaceAll(drivers, "MODULE", o.Module),
		"bootstrap/inspect.go":         inspectMountTemplate,
	}
}

// inspectConfigTemplate defines opt-in settings without a generated access secret.
const inspectConfigTemplate = `package config
// InspectSettings configures optional authenticated developer history.
type InspectSettings struct {
 // Enabled starts collection and mounts the read-only dashboard; false by default.
 Enabled bool
 // AccessKey authorizes Basic developer or Bearer requests; never stored in the manifest.
 AccessKey string
 // Application isolates shared SQL history; all application processes must agree.
 Application string
}
`

// inspectDriversTemplate wraps injected clients and retains caller-owned history resources.
const inspectDriversTemplate = `package drivers
import("context";"database/sql";"database/sql/driver";"errors";"net/http";"time";"MODULE/config";"github.com/go-hypercube/go-hypercube/database";"github.com/go-hypercube/go-hypercube/inspect")
// newInspector constructs bounded history without creating or migrating SQL schemas.
func newInspector(cfg config.Config,db *sql.DB,dialect database.Dialect)(*inspect.Inspector,error){
 STORE
 return inspect.New(inspect.Options{Store:store,Redactor:redactInspect,Previews:inspect.Previews{}})
}
// redactInspect deliberately omits all free-form text, errors, SQL and metadata.
// Replace this prompt-return, cancellation-cooperative policy only after reviewing
// application secrets. Public correlation IDs and fixed category/status survive.
func redactInspect(ctx context.Context,field,value string)(string,error){
 if err:=ctx.Err();err!=nil{return "",err}
 switch field{case "id","category","status","activity_id","parent_id","root_id","message_id":return value,nil;case "field":return field,nil;default:return "[application text omitted]",nil}
}
// openDatabase wraps a connector before any application connection is opened.
// History uses a separate unwrapped pool to prevent collection feedback loops.
func openDatabase(name,dsn string,inspector *inspect.Inspector)(*sql.DB,error){
 if inspector==nil{return sql.Open(name,dsn)}
 probe,err:=sql.Open(name,dsn);if err!=nil{return nil,err};d:=probe.Driver();if err:=probe.Close();err!=nil{return nil,err}
 var connector driver.Connector
 if dc,ok:=d.(driver.DriverContext);ok{connector,err=dc.OpenConnector(dsn);if err!=nil{return nil,err}}else{connector=&dsnConnector{driver:d,dsn:dsn}}
 return sql.OpenDB(inspector.Connector(connector)),nil
}
// dsnConnector adapts legacy local drivers such as SQLite without global registration.
type dsnConnector struct{
 // driver owns the original driver's connection behavior.
 driver driver.Driver
 // dsn is private connection configuration, never captured by Inspect.
 dsn string
}
// Connect honors cancellation before opening a legacy connection.
func(c *dsnConnector)Connect(ctx context.Context)(driver.Conn,error){if err:=ctx.Err();err!=nil{return nil,err};conn,err:=c.driver.Open(c.dsn);if err!=nil{return nil,err};if err:=ctx.Err();err!=nil{return nil,errors.Join(err,conn.Close())};return conn,nil}
// Driver preserves the original registered driver.
func(c *dsnConnector)Driver()driver.Driver{return c.driver}
// HTTPClient constructs an application-owned bounded outbound client. The caller
// supplies and owns its transport, including idle connection cleanup. Register
// this client with your services explicitly; it never changes global transports.
func(r *Resources)HTTPClient(transport http.RoundTripper,timeout time.Duration)(*http.Client,error){
 if transport==nil||timeout<=0{return nil,errors.New("outbound HTTP client requires an explicit transport and positive timeout")}
 if r.Inspector!=nil{transport=r.Inspector.Transport(transport)}
 return &http.Client{Transport:transport,Timeout:timeout},nil
}
`

// inspectMountTemplate authenticates every Inspect request, including embedded assets.
const inspectMountTemplate = `package bootstrap
import("crypto/sha256";"crypto/subtle";"net/http";"strings";"github.com/go-hypercube/go-hypercube/inspect";"github.com/go-hypercube/go-hypercube/web")
// mountInspect installs a read-only dashboard before server setup.
// Basic uses username developer; Bearer supports authenticated terminal clients.
// Use loopback for development and application authentication/TLS in production.
func mountInspect(inspector *inspect.Inspector,site *web.Server,key string)error{
 expected:=sha256.Sum256([]byte(key))
 return inspector.Mount(site,"/inspect",func(r *http.Request)bool{
  supplied,ok:=strings.CutPrefix(r.Header.Get("Authorization"),"Bearer ")
  if !ok{user,password,basic:=r.BasicAuth();if !basic||user!="developer"{return false};supplied=password}
  actual:=sha256.Sum256([]byte(supplied));return subtle.ConstantTimeCompare(actual[:],expected[:])==1
 })
}
`

// inspectReadme explains explicit activation, storage ownership and privacy defaults.
func inspectReadme(o Options) string {
	text := `
Inspect support was generated with the ` + o.InspectStore + ` history store. It is
disabled at runtime by default: no collector, wrapped clients or dashboard routes
are installed until INSPECT_ENABLED=true. Set INSPECT_ACCESS_KEY to a private
value of at least 16 characters first; there is no generated default key.
Use http://127.0.0.1:8080/inspect with Basic username developer and that key,
or send Authorization: Bearer <key> from a terminal client. Keep the listener on
loopback during development; use your application's authentication and TLS for
remote access. Every page, asset and API path requires authorization. Writes to
the Inspect dashboard/API are prohibited. HTTP_DEVELOPMENT never grants access.

All content previews remain disabled. bootstrap/drivers/inspect.go owns a
conservative redactor which omits all free-form strings, including errors, SQL,
log messages and metadata. Only public correlation IDs and fixed category/status
values survive. Review your application secrets before changing that policy;
custom callbacks must return promptly and honor context cancellation. Inspect
redaction applies to captured history; the normal application logger retains its
own output policy. Collection is bounded, best effort history, not an audit log.
The generated bootstrap wraps logger/cache/SQL before app setup, attaches before
setup, and closes Inspect after app shutdown but before borrowed adapters.
Use the generated drivers.Resources.HTTPClient helper when constructing outbound
services: supply an explicit application-owned transport and positive timeout,
inject the returned client into your services, and close idle transport connections
with your other resources. The helper wraps only when Inspect is enabled and
never changes the default HTTP client or global transport.
`
	if o.InspectStore == "sql" {
		text += `
SQL history shares DATABASE_DSN and INSPECT_APPLICATION across serve, workers,
schedulers and commands. Keep that stable identity identical in every process;
different identities isolate history. History uses an unwrapped borrowed pool
and never creates schema on construction, serving, listing routes or status.
With INSPECT_ENABLED=true explicitly run hypercube migrate up before collecting
history. This administrative command creates the Inspect schema without deleting
history; it also applies your other selected adapter/application migrations.
Run one migration process at a time before starting application workers.
Use appropriate administrative credentials and back up persistent data first.
Do not expect memory-only SQLite DSNs to share two pools: use a file database or
a named shared-memory SQLite DSN with cache=shared. SQLite needs foreign keys and
a bounded busy timeout; keep those DSN options for reliable shared history.
Inspect schema and application history are retained across process restarts.
`
	} else {
		text += "\nMemory history is bounded and process-local; it cannot join separate serve and worker histories and disappears on exit. Generate --inspect-store sql with a SQL database for shared history.\n"
	}
	return text
}
