package starter

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestGeneratedProjects compiles every adapter against the explicit framework worktree.
// This development check supplements, never replaces, published-revision CI.
func TestGeneratedProjects(t *testing.T) {
	framework := os.Getenv("HYPERCUBE_FRAMEWORK_DIR")
	published := os.Getenv("HYPERCUBE_TEST_PUBLISHED") == "1"
	if framework == "" && !published {
		t.Skip("set HYPERCUBE_FRAMEWORK_DIR for generated-project integration")
	}
	cases := []struct{ db, cache, queue, storage string }{{"none", "memory", "memory", "none"}, {"sqlite", "sql", "sql", "local"}, {"postgres", "sql", "sql", "none"}, {"mysql", "sql", "sql", "none"}, {"none", "redis", "redis", "none"}, {"none", "valkey", "valkey", "none"}, {"none", "memory", "rabbitmq", "none"}, {"none", "memory", "sqs", "none"}, {"none", "memory", "none", "s3"}}
	for _, c := range cases {
		t.Run(c.db+"-"+c.cache+"-"+c.queue+"-"+c.storage, func(t *testing.T) {
			o := testOptions()
			if published {
				o.FrameworkVersion = FrameworkVersion
			}
			o.Database = c.db
			o.Cache = c.cache
			o.Queue = c.queue
			o.Storage = c.storage
			directory := filepath.Join(t.TempDir(), "project")
			if err := Generate(directory, o); err != nil {
				t.Fatal(err)
			}
			if c.db == "sqlite" {
				m := Manifest{Version: 2, Skeleton: 2, SQL: true, Queue: true}
				for _, component := range []struct{ kind, name string }{{"migration", "create_users"}, {"seeder", "AdminSeeder"}, {"job", "SendWelcomeEmail"}, {"command", "SendReport"}, {"handler", "UsersHandler"}} {
					path, err := Scaffold(directory, m, component.kind, component.name)
					if err != nil {
						t.Fatal(err)
					}
					target := filepath.Join(directory, path)
					data, err := os.ReadFile(target)
					if err != nil {
						t.Fatal(err)
					}
					text := string(data)
					switch component.kind {
					case "migration":
						text = "-- +migrate up\nCREATE TABLE users(id INT);\n-- +migrate down\nDROP TABLE users;\n"
					case "handler":
						text = strings.ReplaceAll(text, `c.Text(501, "not implemented")`, `c.Text(200, "users ready")`)
					case "seeder":
						text = strings.ReplaceAll(text, `return errors.New("not implemented")`, `_,err:=scope.DB.ExecContext(ctx,"INSERT INTO users(id) VALUES (1)");return err`)
					case "job":
						text = strings.ReplaceAll(text, `return errors.New("not implemented")`, `close(Delivered);return ctx.Err()`) + "\n// Delivered signals test delivery.\nvar Delivered = make(chan struct{})\n"
					case "command":
						text = strings.ReplaceAll(text, `return nil, errors.New("not implemented")`, `return scope.Args(),ctx.Err()`)
					}
					text = strings.ReplaceAll(text, `"errors"`, "")
					if err = os.WriteFile(target, []byte(text), 0o644); err != nil {
						t.Fatal(err)
					}
				}
				routePath := filepath.Join(directory, "routes/web.go")
				data, err := os.ReadFile(routePath)
				if err != nil {
					t.Fatal(err)
				}
				data = []byte(strings.Replace(string(data), `r.Get("/", handlers.Welcome).Name("home")`, `r.Get("/", handlers.Welcome).Name("home");r.Get("/users",handlers.UsersHandler)`, 1))
				if err = os.WriteFile(routePath, data, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			env := append(os.Environ(), "GOWORK=off", "DATABASE_DSN=file:test.db?_busy_timeout=5000", "HTTP_ADDR=127.0.0.1:0")
			run := func(program string, args ...string) string {
				t.Helper()
				ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
				defer cancel()
				command := exec.CommandContext(ctx, program, args...)
				command.Dir = directory
				command.Env = env
				output, err := command.CombinedOutput()
				if err != nil {
					t.Fatalf("%s %v: %v\n%s", program, args, err, output)
				}
				return string(output)
			}
			if !published {
				run("go", "mod", "edit", "-replace=github.com/go-hypercube/go-hypercube="+framework)
				if local := os.Getenv("HYPERCUBE_STORAGE_LOCAL_DIR"); local != "" && c.storage == "local" {
					run("go", "mod", "edit", "-replace=github.com/go-hypercube/hypercube-storage-local="+local)
				}
			}
			run("go", "mod", "tidy")
			if err := os.WriteFile(filepath.Join(directory, "config/config_test.go"), []byte(configIntegrationTest), 0o644); err != nil {
				t.Fatal(err)
			}
			run("go", "test", "./config")
			if c.db == "sqlite" || (c.db == "none" && c.cache == "memory" && c.queue == "memory") {
				if err := os.WriteFile(filepath.Join(directory, "bootstrap/runtime_test.go"), []byte("// Package bootstrap integration checks generated HTTP, queue, and resource ownership.\npackage bootstrap\nimport(\"context\";\"io\";\"net/http/httptest\";\"strings\";\"testing\";\"time\";\"github.com/go-hypercube/go-hypercube/app\";\"github.com/go-hypercube/go-hypercube/job\")\n// fixtureJob signals confirmed handler execution.\ntype fixtureJob struct{done chan struct{}}\n// Name identifies the test job.\nfunc(fixtureJob)Name()string{return \"fixture\"}\n// Handle acknowledges handler entry without timer-based synchronization.\nfunc(j fixtureJob)Handle(context.Context,*job.App,[]byte)error{close(j.done);return nil}\n// TestGeneratedRuntime checks the real generated bootstrap with HTTP and workers.\nfunc TestGeneratedRuntime(t *testing.T){\n t.Chdir(\"..\")\n a,err:=New(t.Context());if err!=nil{t.Fatal(err)}\n defer func(){cleanup,cancel:=context.WithTimeout(context.Background(),30*time.Second);defer cancel();if err:=a.Scheduler.Shutdown();err!=nil{t.Error(err)};if err:=a.App.Shutdown(cleanup);err!=nil{t.Error(err)};if err:=a.Close(cleanup);err!=nil{t.Error(err)}}()\n done:=make(chan struct{});if err:=a.App.RegisterJob(fixtureJob{done});err!=nil{t.Fatal(err)}\n if err:=a.MigrateInfrastructure(t.Context());err!=nil{t.Fatal(err)}\n site,err:=a.Web();if err!=nil{t.Fatal(err)};handler,err:=site.Handler(t.Context());if err!=nil{t.Fatal(err)}\n server:=httptest.NewServer(handler);defer server.Close();client:=server.Client();client.Timeout=5*time.Second\n response,err:=client.Get(server.URL+\"/\");if err!=nil{t.Fatal(err)};data,err:=io.ReadAll(response.Body);_ = response.Body.Close();if err!=nil{t.Fatal(err)};if response.StatusCode!=200||!strings.Contains(string(data),\"Your Hypercube project is running\"){t.Fatalf(\"response %d %s\",response.StatusCode,data)}\n ctx,cancel:=context.WithTimeout(t.Context(),10*time.Second);defer cancel();finished:=make(chan error,1);go func(){finished<-a.App.Worker(ctx,app.WorkerOptions{QueueName:\"default\"})}()\n if err:=a.App.Dispatch(ctx,\"fixture\",nil,job.DispatchConfig{});err!=nil{cancel();<-finished;t.Fatal(err)}\n select{case <-done:case <-ctx.Done():cancel();<-finished;t.Fatal(\"handler did not execute\")};cancel();if err:=<-finished;err!=nil{t.Fatal(err)}\n}\n"), 0o644); err != nil {
					t.Fatal(err)
				}
				if c.db == "sqlite" {
					if err := os.WriteFile(filepath.Join(directory, "bootstrap/workflow_test.go"), []byte(workflowIntegrationTest), 0o644); err != nil {
						t.Fatal(err)
					}
				}
				run("go", "test", "-count=1", "./bootstrap")
			}
			binary := filepath.Join(directory, "app.exe")
			run("go", "build", "-buildvcs=false", "-o", binary, "./cmd/app")
			run(binary, "--help")
			if c.db == "sqlite" {
				for _, args := range [][]string{{"migrate", "status", "--json"}, {"seed", "status", "--json"}, {"migrate"}, {"seed"}, {"seed"}, {"routes", "--json"}, {"command", "run", "SendReport", "--", "world"}, {"migrate", "rollback"}, {"migrate"}, {"migrate", "down"}} {
					run(binary, args...)
				}
			}
			if c.db == "none" && c.cache == "memory" && c.queue == "memory" {
				run(binary, "routes", "--json")
				run(binary, "command", "list")
			}
		})
	}
}

// configIntegrationTest verifies generated configuration independently of external services.
const configIntegrationTest = `package config
import("encoding/base64";"os";"path/filepath";"strings";"testing")
func TestLoadValues(t *testing.T){
 t.Setenv("APP_KEY",base64.StdEncoding.EncodeToString(make([]byte,32)))
 t.Setenv("HTTP_DEVELOPMENT","false");t.Setenv("HTTP_ADDR","");if err:=os.Unsetenv("HTTP_ADDR");err!=nil{t.Fatal(err)}
 t.Setenv("DATABASE_DSN","file:test.db");t.Setenv("S3_BUCKET","test");t.Setenv("AWS_REGION","us-east-1")
 c,err:=Load(filepath.Join(t.TempDir(),"missing"));if err!=nil{t.Fatal(err)};if c.App.Development{t.Fatal("false lost")}
 file:=filepath.Join(t.TempDir(),".env");if err:=os.WriteFile(file,[]byte("HTTP_ADDR=127.0.0.1:1234\nHTTP_DEVELOPMENT=true\n"),0600);err!=nil{t.Fatal(err)}
 c,err=Load(file);if err!=nil||c.App.Development||c.App.Address!="127.0.0.1:1234"{t.Fatal(c.App,err)}
 t.Setenv("QUEUE_PREFIX","");t.Setenv("QUEUE_POLLING_TIMEOUT","0s");t.Setenv("S3_PATH_STYLE","false")
 c,err=Load(file);if err!=nil||c.Queue.Prefix==nil||*c.Queue.Prefix!=""||c.Queue.PollingTimeout==nil||*c.Queue.PollingTimeout!=0||c.Storage.PathStyle==nil||*c.Storage.PathStyle{t.Fatal("optional value lost",err)}
 t.Setenv("QUEUE_POLLING_TIMEOUT","secret-invalid-duration");_,err=Load(file);if err==nil||!strings.Contains(err.Error(),"QUEUE_POLLING_TIMEOUT")||strings.Contains(err.Error(),"secret-invalid-duration"){t.Fatal(err)}
}
`

// workflowIntegrationTest exercises the implemented generated handler and job registry.
const workflowIntegrationTest = `package bootstrap
import("context";"net/http/httptest";"testing";"time";"example.com/demo/app/jobs";"github.com/go-hypercube/go-hypercube/app";"github.com/go-hypercube/go-hypercube/job")
func TestScaffoldWorkflow(t *testing.T){
 t.Chdir("..")
 a,err:=New(t.Context());if err!=nil{t.Fatal(err)}
 defer func(){ctx,cancel:=context.WithTimeout(context.Background(),30*time.Second);defer cancel();if err:=a.Scheduler.Shutdown();err!=nil{t.Error(err)};if err:=a.App.Shutdown(ctx);err!=nil{t.Error(err)};if err:=a.Close(ctx);err!=nil{t.Error(err)}}()
 if err:=a.MigrateInfrastructure(t.Context());err!=nil{t.Fatal(err)}
 site,err:=a.Web();if err!=nil{t.Fatal(err)};handler,err:=site.Handler(t.Context());if err!=nil{t.Fatal(err)}
 response:=httptest.NewRecorder();handler.ServeHTTP(response,httptest.NewRequest("GET","/users",nil));if response.Code!=200||response.Body.String()!="users ready"{t.Fatal(response.Code,response.Body.String())}
 ctx,cancel:=context.WithTimeout(t.Context(),10*time.Second);defer cancel()
 finished:=make(chan error,1);go func(){finished<-a.App.Worker(ctx,app.WorkerOptions{QueueName:"default"})}()
 defer func(){cancel();if err:=<-finished;err!=nil{t.Error(err)}}()
 if err:=a.App.Dispatch(ctx,"SendWelcomeEmail",nil,job.DispatchConfig{});err!=nil{t.Fatal(err)}
 select{case <-jobs.Delivered:case <-ctx.Done():t.Fatal("generated job was not delivered")}
}
`
