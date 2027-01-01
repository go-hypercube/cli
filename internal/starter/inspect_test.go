package starter

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestInspectSelection checks opt-in validation and secret-free capabilities.
func TestInspectSelection(t *testing.T) {
	for _, selection := range []struct {
		inspect bool
		store   string
		db      string
		valid   bool
	}{{false, "memory", "none", false}, {true, "invalid", "none", false}, {true, "sql", "none", false}, {true, "", "none", true}, {true, "memory", "sqlite", true}, {true, "sql", "sqlite", true}, {true, "sql", "postgres", true}, {true, "sql", "mysql", true}} {
		o := testOptions()
		o.Inspect, o.InspectStore, o.Database = selection.inspect, selection.store, selection.db
		files, err := Render(o)
		if !selection.valid {
			if err == nil {
				t.Fatalf("accepted %+v", selection)
			}
			continue
		}
		if err != nil {
			t.Fatalf("%+v: %v", selection, err)
		}
		var manifest Manifest
		if err := json.Unmarshal([]byte(files[".hypercube.json"]), &manifest); err != nil {
			t.Fatal(err)
		}
		if !manifest.Inspect || manifest.InspectStore == "" || manifest.Storage != "none" || strings.Contains(files[".hypercube.json"], "ACCESS_KEY") {
			t.Fatal(manifest)
		}
		if !strings.Contains(files[".env"], "INSPECT_ENABLED=false\nINSPECT_ACCESS_KEY=\n") || !strings.Contains(files["bootstrap/app.go"], "inspector.Attach(application)") || !strings.Contains(files["bootstrap/drivers/inspect.go"], "Previews: inspect.Previews{}") {
			t.Fatal("missing disabled/private bootstrap defaults")
		}
	}
	files, err := Render(testOptions())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(files["Makefile"], "\nworker:\n\thypercube worker --queue default\n") {
		t.Fatal("generated worker target must select a queue")
	}
	for path, content := range files {
		if strings.HasSuffix(path, ".go") && strings.Contains(content, "go-hypercube/inspect") {
			t.Fatalf("Inspect leaked into opt-out project %s", path)
		}
	}
}

// TestGeneratedInspect executes generated memory and SQLite configurations and ownership.
func TestGeneratedInspect(t *testing.T) {
	framework := os.Getenv("HYPERCUBE_FRAMEWORK_DIR")
	published := os.Getenv("HYPERCUBE_TEST_PUBLISHED") == "1"
	if framework == "" && !published {
		t.Skip("set HYPERCUBE_FRAMEWORK_DIR for generated Inspect runtime integration")
	}
	for _, fixture := range []struct {
		store, db, setting string
	}{{"memory", "none", ""}, {"sql", "sqlite", ""}, {"sql", "postgres", "INSPECT_POSTGRES_DSN"}, {"sql", "mysql", "INSPECT_MYSQL_DSN"}} {
		t.Run(fixture.store+"-"+fixture.db, func(t *testing.T) {
			dsn := "file:inspect.db?_foreign_keys=on&_busy_timeout=5000&_journal_mode=WAL"
			if fixture.setting != "" {
				dsn = os.Getenv(fixture.setting)
				if dsn == "" {
					t.Skip("set " + fixture.setting + " for live generated Inspect integration")
				}
			}
			o := testOptions()
			if published {
				o.FrameworkVersion = FrameworkVersion
			}
			o.Inspect, o.InspectStore, o.Database = true, fixture.store, fixture.db
			o.Queue = "memory"
			if fixture.store == "sql" {
				o.Queue = "sql"
			} else {
				o.Storage = "local"
			}
			directory := filepath.Join(t.TempDir(), "project")
			if err := Generate(directory, o); err != nil {
				t.Fatal(err)
			}
			driver := map[string]string{"none": "sqlite3", "sqlite": "sqlite3", "postgres": "pgx", "mysql": "mysql"}[fixture.db]
			dialect := map[string]string{"none": "SQLite", "sqlite": "SQLite", "postgres": "Postgres", "mysql": "MySQL"}[fixture.db]
			driverTest := strings.NewReplacer("SQL_STORE", fmt.Sprint(fixture.store == "sql"), "SQL_DRIVER", driver, "SQL_DIALECT", dialect).Replace(generatedInspectDriversTest)
			generatedTests := map[string]string{"bootstrap/inspect_test.go": generatedInspectBootstrapTest, "bootstrap/drivers/inspect_test.go": driverTest, "app/jobs/inspect_fixture.go": generatedInspectFixtureJob, "app/jobs/registry.go": "package jobs\nimport \"github.com/go-hypercube/go-hypercube/job\"\nfunc Registry()[]job.Job{return []job.Job{inspectFixtureJob{}}}\n"}
			if fixture.store == "sql" {
				generatedTests["bootstrap/inspect_process_test.go"] = strings.NewReplacer("SQL_DRIVER", driver, "SQL_DIALECT", dialect).Replace(generatedInspectProcessTest)
			}
			for path, source := range generatedTests {
				if err := os.WriteFile(filepath.Join(directory, path), []byte(source), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			run := func(args ...string) {
				t.Helper()
				ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
				defer cancel()
				command := exec.CommandContext(ctx, "go", args...)
				command.Dir = directory
				command.Env = append(os.Environ(), "GOWORK=off", "DATABASE_DSN="+dsn, "INSPECT_TEST_DSN="+map[bool]string{true: dsn}[fixture.setting != ""], fmt.Sprintf("INSPECT_APPLICATION=starter-%s-%d", fixture.db, time.Now().UnixNano()), fmt.Sprintf("QUEUE_PREFIX=starter-%s-%d", fixture.db, time.Now().UnixNano()), "INSPECT_WORKER_BINARY="+filepath.Join(directory, "worker-app"), "HTTP_ADDR=127.0.0.1:0", "INSPECT_ENABLED=false", "INSPECT_ACCESS_KEY=")
				output, err := command.CombinedOutput()
				if err != nil {
					t.Fatalf("go %v: %v\n%s", args, err, output)
				}
			}
			if !published {
				run("mod", "edit", "-replace=github.com/go-hypercube/go-hypercube="+framework)
				if local := os.Getenv("HYPERCUBE_STORAGE_LOCAL_DIR"); local != "" && o.Storage == "local" {
					run("mod", "edit", "-replace=github.com/go-hypercube/hypercube-storage-local="+local)
				}
			}
			run("mod", "tidy")
			if fixture.store == "sql" {
				run("build", "-buildvcs=false", "-o", filepath.Join(directory, "worker-app"), "./cmd/app")
			}
			// Explicit schema administration is serialized across generated packages.
			run("test", "-race", "-count=1", "-p=1", "-timeout=90s", "./bootstrap/...")
		})
	}
}

// generatedInspectBootstrapTest exercises the public generated factory and HTTP boundary.
const generatedInspectBootstrapTest = `package bootstrap
import("context";"net/http/httptest";"testing";"time";"strings";"github.com/go-hypercube/go-hypercube/console")
// closeTestApplication checks normal shutdown in console ownership order.
func closeTestApplication(t *testing.T,a *console.Application){t.Helper();ctx,cancel:=context.WithTimeout(context.Background(),10*time.Second);defer cancel();if err:=a.Scheduler.Shutdown();err!=nil{t.Error(err)};if err:=a.App.Shutdown(ctx);err!=nil{t.Error(err)};if err:=a.Close(ctx);err!=nil{t.Error(err)}}
// TestInspectBootstrap checks disabled defaults, strict authentication and read-only endpoints.
func TestInspectBootstrap(t *testing.T){
 t.Chdir("..")
 a,err:=New(t.Context());if err!=nil{t.Fatal(err)}
 site,err:=a.Web();if err!=nil{closeTestApplication(t,a);t.Fatal(err)};handler,err:=site.Handler(t.Context());if err!=nil{closeTestApplication(t,a);t.Fatal(err)}
 w:=httptest.NewRecorder();handler.ServeHTTP(w,httptest.NewRequest("GET","/inspect",nil));if w.Code!=404{t.Fatalf("disabled inspect: %d",w.Code)};closeTestApplication(t,a)
 t.Setenv("INSPECT_ENABLED","true");t.Setenv("INSPECT_ACCESS_KEY","short-private");if _,err:=New(t.Context());err==nil||strings.Contains(err.Error(),"short-private"){t.Fatalf("invalid key: %v",err)}
 t.Setenv("INSPECT_ACCESS_KEY","private-test-key-123456")
 a,err=New(t.Context());if err!=nil{t.Fatal(err)};defer closeTestApplication(t,a)
 if err:=a.MigrateInfrastructure(t.Context());err!=nil{t.Fatal(err)}
 site,err=a.Web();if err!=nil{t.Fatal(err)};handler,err=site.Handler(t.Context());if err!=nil{t.Fatal(err)}
 for _,path:=range []string{"/inspect","/inspect/app.js","/inspect/app.css","/inspect/api/entries","/inspect/api/diagnostics","/inspect/unknown"}{
  for _,key:=range []string{"","wrong-private-key"}{r:=httptest.NewRequest("GET",path,nil);if key!=""{r.Header.Set("Authorization","Bearer "+key)};w:=httptest.NewRecorder();handler.ServeHTTP(w,r);if w.Code!=403{t.Fatalf("unauthorized %s: %d",path,w.Code)}}
 }
 for _,basic:=range []bool{true,false}{r:=httptest.NewRequest("GET","/inspect/api/entries",nil);if basic{r.SetBasicAuth("developer","private-test-key-123456")}else{r.Header.Set("Authorization","Bearer private-test-key-123456")};w:=httptest.NewRecorder();handler.ServeHTTP(w,r);if w.Code!=200{t.Fatalf("authorized: %d %s",w.Code,w.Body.String())}}
 r:=httptest.NewRequest("POST","/inspect/api/entries",nil);r.Header.Set("Authorization","Bearer private-test-key-123456");w=httptest.NewRecorder();handler.ServeHTTP(w,r);if w.Code!=405{t.Fatalf("write allowed: %d",w.Code)}
}
`

// generatedInspectDriversTest checks actual captured operations, persistence and resource release.
const generatedInspectDriversTest = `package drivers
import("context";"database/sql";"encoding/base64";"encoding/json";"errors";"net/http";"net/http/httptest";"os";"path/filepath";"strings";"testing";"time";"example.com/demo/config";"github.com/go-hypercube/go-hypercube/app";"github.com/go-hypercube/go-hypercube/database";"github.com/go-hypercube/go-hypercube/inspect")
// testConfig loads generated settings with an isolated SQL file.
func testConfig(t *testing.T)config.Config{t.Helper();t.Setenv("APP_KEY",base64.StdEncoding.EncodeToString(make([]byte,32)));t.Setenv("INSPECT_ENABLED","true");t.Setenv("INSPECT_ACCESS_KEY","private-test-key-123456");t.Setenv("DATABASE_DSN","file:"+filepath.Join(t.TempDir(),"history.db")+"?_foreign_keys=on&_busy_timeout=5000&_journal_mode=WAL");if dsn:=os.Getenv("INSPECT_TEST_DSN");dsn!=""{t.Setenv("DATABASE_DSN",dsn)};c,err:=config.Load("");if err!=nil{t.Fatal(err)};c.Storage.Root=filepath.Join(t.TempDir(),"disk");return c}
// TestInspectResources verifies disabled defaults, no implicit migration, redaction and shared identities.
func TestInspectResources(t *testing.T){
 cfg:=testConfig(t);cfg.Inspect.Enabled=false
 disabled,err:=New(t.Context(),cfg);if err!=nil{t.Fatal(err)};if disabled.Inspector!=nil{t.Fatal("disabled collector started")};if err:=disabled.Close(t.Context());err!=nil{t.Fatal(err)}
 cfg.Inspect.Enabled=true;owned,err:=New(t.Context(),cfg);if err!=nil{t.Fatal(err)}
 var application *app.App
 defer func(){ctx,cancel:=context.WithTimeout(context.Background(),10*time.Second);defer cancel();if application!=nil{if err:=application.Shutdown(ctx);err!=nil{t.Error(err)}};if err:=owned.Close(ctx);err!=nil{t.Error(err)}}()
 if SQL_STORE&&database.SQL_DIALECT==database.SQLite{var count int;if err:=owned.Options.Database.QueryRowContext(t.Context(),"SELECT COUNT(*) FROM sqlite_master WHERE name LIKE 'inspect_%'").Scan(&count);err!=nil||count!=0{t.Fatalf("constructor created schema: %d %v",count,err)}}
 for _,migrate:=range owned.Infrastructure{if err:=migrate(t.Context());err!=nil{t.Fatal(err)}}
 application,err=app.New(owned.Options);if err!=nil{t.Fatal(err)};if err:=owned.Inspector.Attach(application);err!=nil{t.Fatal(err)};if err:=application.Setup(t.Context());err!=nil{t.Fatal(err)}
 if err:=application.Cache().Set(t.Context(),"PRIVATE_CACHE_KEY","PRIVATE_CACHE_VALUE",time.Minute);err!=nil{t.Fatal(err)}
 application.Logger().ErrorContext(t.Context(),"PRIVATE_LOG_MESSAGE","payload","PRIVATE_LOG_DATA")
 outbound:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,_ *http.Request){w.WriteHeader(204)}));defer outbound.Close();transport:=&http.Transport{};defer transport.CloseIdleConnections();client,err:=owned.HTTPClient(transport,time.Second);if err!=nil{t.Fatal(err)};request,err:=http.NewRequestWithContext(t.Context(),"GET",outbound.URL+"/PRIVATE_HTTP_PATH",nil);if err!=nil{t.Fatal(err)};response,err:=client.Do(request);if err!=nil{t.Fatal(err)};if err:=response.Body.Close();err!=nil{t.Fatal(err)};if _,err:=owned.HTTPClient(nil,time.Second);err==nil{t.Fatal("implicit transport accepted")};if _,err:=owned.HTTPClient(transport,0);err==nil{t.Fatal("unbounded HTTP accepted")}
 if application.DB()!=nil{var n int;if err:=application.DB().QueryRowContext(t.Context(),"SELECT 17 /* PRIVATE_SQL */").Scan(&n);err!=nil||n!=17{t.Fatal(n,err)}}
 owned.Inspector.Record(t.Context(),inspect.Observation{ID:"shared-record",Category:"logs",Status:"failed",Instant:true,Title:"PRIVATE_TITLE",Error:"PRIVATE_ERROR",Data:map[string]string{"private":"PRIVATE_METADATA"}})
 if err:=owned.Inspector.Flush(t.Context());err!=nil{t.Fatal(err)}
 page,err:=owned.Inspector.Store().List(t.Context(),inspect.Query{Limit:200});if err!=nil{t.Fatal(err)};data,err:=json.Marshal(page);if err!=nil{t.Fatal(err)};if strings.Contains(string(data),"PRIVATE_")||!strings.Contains(string(data),"application text omitted"){t.Fatalf("history leaked: %s",data)}
 categories:=map[string]bool{};for _,entry:=range page.Entries{categories[entry.Category]=true};if !categories["cache"]||!categories["logs"]||!categories["http"]||(SQL_STORE&&!categories["queries"]){t.Fatalf("missing instrumented category: %v",categories)}
 if SQL_STORE{
  reader,err:=sql.Open("SQL_DRIVER",cfg.Database.DSN);if err!=nil{t.Fatal(err)};defer func(){if err:=reader.Close();err!=nil{t.Error(err)}}()
  shared,err:=inspect.NewSQLStore(reader,database.SQL_DIALECT,cfg.Inspect.Application,inspect.StoreOptions{});if err!=nil{t.Fatal(err)};if _,err:=shared.Get(t.Context(),"shared-record");err!=nil{t.Fatal("shared history missing",err)}
  isolated,err:=inspect.NewSQLStore(reader,database.SQL_DIALECT,cfg.Inspect.Application+"-other",inspect.StoreOptions{});if err!=nil{t.Fatal(err)};if _,err:=isolated.Get(t.Context(),"shared-record");!errors.Is(err,inspect.ErrNotFound){t.Fatal("history identity not isolated",err)}
 }
}
// TestInspectPartialFailure verifies cancellation and adapter failure release their owned collector and SQL pool.
func TestInspectPartialFailure(t *testing.T){cfg:=testConfig(t);ctx,cancel:=context.WithCancel(t.Context());cancel();if SQL_STORE{if _,err:=New(ctx,cfg);!errors.Is(err,context.Canceled){t.Fatalf("canceled bootstrap: %v",err)};validDSN:=cfg.Database.DSN;cfg.Database.DSN="file:"+filepath.Join(t.TempDir(),"missing","unopenable.db");if _,err:=New(t.Context(),cfg);err==nil{t.Fatal("failed SQL connection accepted")};cfg.Database.DSN=validDSN;owned,err:=New(t.Context(),cfg);if err!=nil{t.Fatal(err)};if err:=owned.Close(t.Context());err!=nil{t.Fatal(err)}}else{root:=cfg.Storage.Root;cfg.Storage.Root="";if _,err:=New(t.Context(),cfg);err==nil{t.Fatal("failed storage accepted")};cfg.Storage.Root=root;owned,err:=New(t.Context(),cfg);if err!=nil{t.Fatal(err)};if err:=owned.Close(t.Context());err!=nil{t.Fatal(err)}}}
`

// generatedInspectFixtureJob acknowledges handler entry over a test-owned connection.
const generatedInspectFixtureJob = `package jobs
import("context";"net";"time";"github.com/go-hypercube/go-hypercube/job")
// inspectFixtureJob supplies the real worker subprocess registration.
type inspectFixtureJob struct{}
// Name identifies the integration fixture.
func(inspectFixtureJob)Name()string{return "inspect-fixture"}
// Handle signals confirmed handler execution without sleeps or shared memory.
func(inspectFixtureJob)Handle(ctx context.Context,_ *job.App,payload []byte)error{dialer:=net.Dialer{Timeout:5*time.Second};connection,err:=dialer.DialContext(ctx,"tcp",string(payload));if err!=nil{return err};return connection.Close()}
`

// generatedInspectProcessTest joins a real served request and separate SQL worker.
const generatedInspectProcessTest = `package bootstrap
import("bytes";"context";"database/sql";"errors";"net";"net/http";"net/http/httptest";"os";"os/exec";"syscall";"testing";"time";"example.com/demo/config";"github.com/go-hypercube/go-hypercube/database";"github.com/go-hypercube/go-hypercube/inspect";"github.com/go-hypercube/go-hypercube/job";"github.com/go-hypercube/go-hypercube/web")
// TestInspectProcessWorkflow verifies a real HTTP dispatch and separate worker share correlation history.
func TestInspectProcessWorkflow(t *testing.T){
 t.Chdir("..");t.Setenv("INSPECT_ENABLED","true");t.Setenv("INSPECT_ACCESS_KEY","private-test-key-123456")
 cfg,err:=config.Load(".env");if err!=nil{t.Fatal(err)}
 a,err:=New(t.Context());if err!=nil{t.Fatal(err)};defer func(){if a!=nil{closeTestApplication(t,a)}}()
 if err:=a.MigrateInfrastructure(t.Context());err!=nil{t.Fatal(err)}
 ctx,cancel:=context.WithTimeout(t.Context(),30*time.Second);defer cancel()
 listener,err:=net.Listen("tcp","127.0.0.1:0");if err!=nil{t.Fatal(err)};defer listener.Close();deadline,_:=ctx.Deadline();if err:=listener.(*net.TCPListener).SetDeadline(deadline);err!=nil{t.Fatal(err)}
 accepted:=make(chan error,1);acceptDone:=make(chan struct{});go func(){defer close(acceptDone);connection,err:=listener.Accept();if err==nil{err=connection.Close()};accepted<-err}();defer func(){_ = listener.Close();<-acceptDone}()
 command:=exec.CommandContext(ctx,os.Getenv("INSPECT_WORKER_BINARY"),"worker","--queue","default");command.Cancel=func()error{return command.Process.Signal(syscall.SIGTERM)};command.WaitDelay=10*time.Second;var output bytes.Buffer;command.Stdout=&output;command.Stderr=&output
 if err:=command.Start();err!=nil{t.Fatal(err)};finished:=make(chan error,1);go func(){finished<-command.Wait()}();defer func(){cancel();if finished!=nil{<-finished};select{case <-accepted:default:}}()
 site,err:=a.Web();if err!=nil{t.Fatal(err)};site.API("/fixture",func(r *web.Router){r.Get("/dispatch",func(c *web.Context)error{if err:=a.App.Dispatch(c.Request.Context(),"inspect-fixture",[]byte(listener.Addr().String()),job.DispatchConfig{});err!=nil{return err};return c.Text(202,"accepted")})})
 handler,err:=site.Handler(ctx);if err!=nil{t.Fatal(err)};server:=httptest.NewServer(handler);defer server.Close();request,err:=http.NewRequestWithContext(ctx,"GET",server.URL+"/fixture/dispatch",nil);if err!=nil{t.Fatal(err)};response,err:=server.Client().Do(request);if err!=nil{t.Fatal(err)};if err:=response.Body.Close();err!=nil{t.Fatal(err)};if response.StatusCode!=202{t.Fatal(response.StatusCode)}
 select{case err:=<-accepted:if err!=nil{t.Fatal(err)};case err:=<-finished:finished=nil;t.Fatalf("worker stopped before delivery: %v %s",err,output.String());case <-ctx.Done():t.Fatal(ctx.Err())}
 cancel();if err:=<-finished;err!=nil&&!errors.Is(err,context.Canceled){t.Fatalf("worker shutdown: %v %s",err,output.String())};finished=nil
 server.Close();closeTestApplication(t,a);a=nil
 reader,err:=sql.Open("SQL_DRIVER",cfg.Database.DSN);if err!=nil{t.Fatal(err)};defer reader.Close();history,err:=inspect.NewSQLStore(reader,database.SQL_DIALECT,cfg.Inspect.Application,inspect.StoreOptions{});if err!=nil{t.Fatal(err)}
 page,err:=history.List(t.Context(),inspect.Query{Category:"jobs",Limit:200});if err!=nil{t.Fatal(err)};messages:=map[string][]inspect.Entry{};for _,entry:=range page.Entries{if entry.MessageID!=""{messages[entry.MessageID]=append(messages[entry.MessageID],entry)}}
 joined:=false;for _,entries:=range messages{if len(entries)>=2{joined=true;break}};if !joined{t.Fatalf("dispatch and separate worker were not correlated: %+v",page.Entries)}
}
`
