package starter

import (
	"fmt"
	"strings"
)

// skeleton supplies application-owned packages, including empty typed registries.
func skeleton(o Options) map[string]string {
	files := map[string]string{
		"bootstrap/providers.go": `// Package bootstrap wires application services.
package bootstrap
import("context";"github.com/go-hypercube/go-hypercube/app")
// RegisterProviders registers services, plugins and schedules before application setup.
func RegisterProviders(ctx context.Context, application *app.App) error { return ctx.Err() }
`,
		"app/handlers/welcome.go": `// Package handlers contains application HTTP handlers.
package handlers
import "github.com/go-hypercube/go-hypercube/web"
// Welcome renders the embedded welcome page.
func Welcome(c *web.Context) error { return c.View("welcome.html",nil) }
`,
		"routes/web.go": `// Package routes mounts application handlers.
package routes
import("MODULE/app/handlers";"github.com/go-hypercube/go-hypercube/web")
// Web registers browser routes.
func Web(r *web.Router) { r.Get("/",handlers.Welcome).Name("home") }
`,
		"routes/api.go": `package routes
import "github.com/go-hypercube/go-hypercube/web"
// API registers stateless routes.
func API(r *web.Router) {}
`,
		"database/embed.go": `// Package database embeds application migrations.
package database
import("embed";"io/fs")
// files contains migration sources, including the empty-directory README.
//go:embed migrations
var files embed.FS
// Migrations returns the migration directory without its prefix.
func Migrations()(fs.FS,error){return fs.Sub(files,"migrations")}
`,
		"resources/embed.go": `// Package resources embeds deployable application assets.
package resources
import("embed";"io/fs")
// files contains compiled application views.
//go:embed views
var files embed.FS
// Views returns template paths relative to the views directory.
func Views()(fs.FS,error){return fs.Sub(files,"views")}
`,
		"database/migrations/README.md": "Add SQL migrations with `hypercube make migration create_users_table`. Complete both up and down sections before starting the application. Rebuild after adding SQL.\n",
		"app/services/doc.go":           "// Package services contains application services registered in bootstrap.RegisterProviders.\npackage services\n",
		"storage/app/.gitkeep":          "", "storage/logs/.gitkeep": "", "tests/.gitkeep": "",
		"Makefile": `NAME ?=
.PHONY: outbox-relay outbox-status serve routes migrate rollback seed worker command make-migration make-seeder make-handler make-job make-command build
serve:
	hypercube serve
routes:
	hypercube routes
migrate:
	hypercube migrate up
rollback:
	hypercube migrate rollback
seed:
	hypercube seed
outbox-relay:
	hypercube outbox relay
outbox-status:
	hypercube outbox status
worker:
	hypercube worker --queue default
command:
	hypercube command run $(NAME) -- $(ARGS)
make-migration:
	hypercube make migration $(NAME)
make-seeder:
	hypercube make seeder $(NAME)
make-handler:
	hypercube make handler $(NAME)
make-job:
	hypercube make job $(NAME)
make-command:
	hypercube make command $(NAME)
build:
	go build -o bin/app ./cmd/app
`,
	}
	for _, r := range []struct{ path, pkg, typ string }{{"app/commands", "commands", "cmd.Command"}, {"app/jobs", "jobs", "job.Job"}, {"database/seeders", "seeders", "seeder.Seeder"}} {
		framework := strings.Split(r.typ, ".")[0]
		files[r.path+"/registry.go"] = "// Package " + r.pkg + " contains application components.\npackage " + r.pkg + "\nimport \"github.com/go-hypercube/go-hypercube/" + framework + "\"\n// Registry returns explicitly registered application components.\nfunc Registry() []" + r.typ + " { return []" + r.typ + "{} }\n"
	}
	for path, content := range configuration(o) {
		files[path] = content
	}
	for path, content := range files {
		files[path] = strings.ReplaceAll(content, "MODULE", o.Module)
	}
	return files
}

// configuration generates typed settings and validates them before resource construction.
func configuration(o Options) map[string]string {
	files := map[string]string{
		"config/app.go": `package config
// AppSettings configures HTTP and browser security.
type AppSettings struct {
 // Address is the HTTP listener address.
 Address string
 // Development enables development browser behavior.
 Development bool
 // Key is the decoded browser signing key.
 Key []byte
}
`,
		"config/database.go": `package config
// DatabaseSettings configures the selected SQL adapter.
type DatabaseSettings struct {
 // DSN is the SQL connection string.
 DSN string
}
`,
		"config/cache.go": `package config
// CacheSettings configures cache and shared network clients.
type CacheSettings struct {
 // Namespace overrides SQL cache storage isolation when supplied.
 Namespace *string
 // RedisURL supplies Redis connection options.
 RedisURL string
 // ValkeyAddress is the Valkey host and port.
 ValkeyAddress string
}
`,
		"config/queue.go": `package config
import "time"
// QueueSettings configures the selected queue adapter.
type QueueSettings struct {
 // Prefix overrides the queue namespace when supplied, including an empty prefix.
 Prefix *string
 // PollingTimeout bounds polling when supplied.
 PollingTimeout *time.Duration
 // PollingInterval controls persistent queue polling when supplied.
 PollingInterval *time.Duration
 // VisibilityTimeout overrides delivery visibility when supplied.
 VisibilityTimeout *time.Duration
 // RabbitURL supplies RabbitMQ connection credentials.
 RabbitURL string
 // Endpoint optionally overrides the SQS service endpoint.
 Endpoint string
}
`,
		"config/storage.go": `package config
// StorageSettings configures local or S3 storage and AWS services.
type StorageSettings struct {
 // Root is the local disk directory.
 Root string
 // AccessKey supplies optional explicit AWS credentials.
 AccessKey string
 // SecretKey is the corresponding secret.
 SecretKey string
 // SessionToken supports temporary AWS credentials.
 SessionToken string
 // PathStyle explicitly controls S3 path addressing.
 PathStyle *bool
 // SigningURL enables local disk signing when nonempty.
 SigningURL string
 // SigningKey is the base64 decoded local signing secret.
 SigningKey []byte
 // Region selects the AWS region for S3 and SQS.
 Region string
 // Bucket is the existing S3 bucket.
 Bucket string
 // Endpoint optionally overrides the S3 endpoint.
 Endpoint string
}
`,
	}
	source := `// Package config loads validated application-owned typed settings.
package config
import("encoding/base64";"errors";"fmt";"os";"strconv";"time";env "github.com/go-hypercube/go-hypercube/config")
// Config contains the selected application's settings.
type Config struct {
 // App configures HTTP.
 App AppSettings
 // Database configures SQL.
 Database DatabaseSettings
 // Cache configures cache clients.
 Cache CacheSettings
 // Queue configures queue clients.
 Queue QueueSettings
 // Storage configures disks and AWS.
 Storage StorageSettings
}
// Load merges Go defaults, optional dotenv values and process environment without changing the environment.
func Load(envPath string)(Config,error){
 var c Config
 values,err:=env.NewEnvConfig(envPath);if errors.Is(err,os.ErrNotExist){values,err=env.NewEnvConfig("")};if err!=nil{return c,err}
 c.App.Address=env.StringOr(values,"HTTP_ADDR","127.0.0.1:8080")
 c.App.Development,err=strconv.ParseBool(env.StringOr(values,"HTTP_DEVELOPMENT","false"));if err!=nil{return c,fmt.Errorf("HTTP_DEVELOPMENT: invalid boolean")}
 c.App.Key,err=base64.StdEncoding.DecodeString(values.ReadString("APP_KEY"));if err!=nil||len(c.App.Key)!=32{return c,fmt.Errorf("APP_KEY: requires base64 encoded 32 bytes")}
 for key,target:=range map[string]**string{"CACHE_NAMESPACE":&c.Cache.Namespace,"QUEUE_PREFIX":&c.Queue.Prefix}{if value,ok:=values.Lookup(key);ok{copy:=value;*target=&copy}}
 for key,target:=range map[string]**time.Duration{"QUEUE_POLLING_TIMEOUT":&c.Queue.PollingTimeout,"QUEUE_POLLING_INTERVAL":&c.Queue.PollingInterval,"QUEUE_VISIBILITY_TIMEOUT":&c.Queue.VisibilityTimeout}{if raw,ok:=values.Lookup(key);ok{value,err:=time.ParseDuration(raw);if err!=nil||value<0{return c,fmt.Errorf("%s: invalid duration",key)};*target=&value}}
 c.Storage.AccessKey=values.ReadString("AWS_ACCESS_KEY_ID");c.Storage.SecretKey=values.ReadString("AWS_SECRET_ACCESS_KEY");c.Storage.SessionToken=values.ReadString("AWS_SESSION_TOKEN")
 if (c.Storage.AccessKey=="")!=(c.Storage.SecretKey==""){return c,fmt.Errorf("AWS_ACCESS_KEY_ID and AWS_SECRET_ACCESS_KEY: both required")}
 if raw,ok:=values.Lookup("S3_PATH_STYLE");ok{value,err:=strconv.ParseBool(raw);if err!=nil{return c,fmt.Errorf("S3_PATH_STYLE: invalid boolean")};c.Storage.PathStyle=&value}
 c.Storage.SigningURL=values.ReadString("STORAGE_SIGNING_URL")
 if c.Storage.SigningURL!=""{c.Storage.SigningKey,err=base64.StdEncoding.DecodeString(values.ReadString("STORAGE_SIGNING_KEY"));if err!=nil||len(c.Storage.SigningKey)<32{return c,fmt.Errorf("STORAGE_SIGNING_KEY: requires base64 encoded secret of at least 32 bytes")}}
 c.Database.DSN=values.ReadString("DATABASE_DSN")
 c.Cache.RedisURL=env.StringOr(values,"REDIS_URL","redis://127.0.0.1:6379/0")
 c.Cache.ValkeyAddress=env.StringOr(values,"VALKEY_ADDR","127.0.0.1:6379")
 c.Queue.RabbitURL=env.StringOr(values,"RABBITMQ_URL","amqp://guest:guest@127.0.0.1:5672/")
 c.Queue.Endpoint=values.ReadString("SQS_ENDPOINT")
 c.Storage.Root=env.StringOr(values,"STORAGE_ROOT","storage/app")
 c.Storage.Region=env.StringOr(values,"AWS_REGION","us-east-1")
 c.Storage.Bucket=values.ReadString("S3_BUCKET")
 c.Storage.Endpoint=values.ReadString("S3_ENDPOINT")
`
	if o.Outbox {
		files["config/outbox.go"] = `// Package config contains application-owned persistent outbox settings.
package config
// OutboxSettings selects the durable scope and immutable encryption keyring.
type OutboxSettings struct {
 // Scope isolates this application's records.
 Scope string
 // ActiveKeyID selects the key used for new intents.
 ActiveKeyID string
 // Keys maps IDs to persistent 32-byte secrets.
 Keys map[string][]byte
}
`
		source = strings.Replace(source, `import("encoding/base64"`, `import("encoding/json";"encoding/base64"`, 1)
		source = strings.Replace(source, "type Config struct {", "type Config struct {\n // Outbox configures encrypted transactional dispatch.\n Outbox OutboxSettings", 1)
		source += ` c.Outbox.Scope=values.ReadString("OUTBOX_SCOPE");c.Outbox.ActiveKeyID=values.ReadString("OUTBOX_ACTIVE_KEY_ID")
 if c.Outbox.Scope==""||c.Outbox.ActiveKeyID==""{return c,errors.New("OUTBOX_SCOPE and OUTBOX_ACTIVE_KEY_ID are required")}
 if err:=json.Unmarshal([]byte(values.ReadString("OUTBOX_KEYS")),&c.Outbox.Keys);err!=nil{return c,errors.New("OUTBOX_KEYS must be a JSON map of base64 secrets")}
 if len(c.Outbox.Keys)==0{return c,errors.New("OUTBOX_KEYS requires persistent keys")}
 for _,key:=range c.Outbox.Keys{if len(key)!=32{return c,errors.New("OUTBOX_KEYS requires 32-byte secrets")}}
 if _,ok:=c.Outbox.Keys[c.Outbox.ActiveKeyID];!ok{return c,errors.New("OUTBOX_ACTIVE_KEY_ID is missing from OUTBOX_KEYS")}
 `
	}
	if o.Inspect {
		files["config/inspect.go"] = inspectConfigTemplate
		source = strings.Replace(source, "import(", "import(\"strings\";", 1)
		source = strings.Replace(source, "type Config struct {", "type Config struct {\n // Inspect configures optional private developer history.\n Inspect InspectSettings", 1)
		source += ` c.Inspect.Enabled,err=strconv.ParseBool(env.StringOr(values,"INSPECT_ENABLED","false"));if err!=nil{return c,errors.New("INSPECT_ENABLED: invalid boolean")}
 c.Inspect.AccessKey=values.ReadString("INSPECT_ACCESS_KEY")
 c.Inspect.Application=env.StringOr(values,"INSPECT_APPLICATION",` + fmt.Sprintf("%q", o.Module) + `)
 if c.Inspect.Enabled&&len(c.Inspect.AccessKey)<16{return c,errors.New("INSPECT_ACCESS_KEY: requires a private value of at least 16 characters")}
 if c.Inspect.Enabled&&(strings.TrimSpace(c.Inspect.Application)==""||len(c.Inspect.Application)>191){return c,errors.New("INSPECT_APPLICATION: requires a nonempty identity of at most 191 bytes")}
 `
	}
	for _, pair := range []struct {
		needed     bool
		field, key string
	}{{o.Database != "none", "Database.DSN", "DATABASE_DSN"}, {o.Storage == "local", "Storage.Root", "STORAGE_ROOT"}, {o.Storage == "s3", "Storage.Bucket", "S3_BUCKET"}, {o.Storage == "s3" || o.Queue == "sqs", "Storage.Region", "AWS_REGION"}} {
		if pair.needed {
			source += "if c." + pair.field + "==\"\" {return c,fmt.Errorf(\"" + pair.key + ": required\")}\n"
		}
	}
	files["config/config.go"] = source + "return c,nil\n}\n"
	return files
}
