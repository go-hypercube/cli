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

// TestOutboxSelection validates explicit dependencies and persistent-key bootstrap.
func TestOutboxSelection(t *testing.T) {
	o := testOptions()
	o.Outbox = true
	if o.Validate() == nil {
		t.Fatal("SQL-free outbox accepted")
	}
	o.Database = "sqlite"
	o.Queue = "sql"
	files, err := Render(o)
	if err != nil {
		t.Fatal(err)
	}
	for path, needle := range map[string]string{"bootstrap/app.go": "", "config/config.go": "OUTBOX_KEYS"} {
		if needle != "" && !strings.Contains(files[path], needle) {
			t.Fatalf("%s missing %s", path, needle)
		}
	}
	found := false
	for _, content := range files {
		if strings.Contains(content, "outbox.New(") {
			found = true
		}
	}
	if !found {
		t.Fatal("missing store wiring")
	}
}

// TestGeneratedOutbox exercises actual generated SQL, console and relay behavior.
func TestGeneratedOutbox(t *testing.T) {
	framework := os.Getenv("HYPERCUBE_FRAMEWORK_DIR")
	published := os.Getenv("HYPERCUBE_TEST_PUBLISHED") == "1"
	if framework == "" && !published {
		t.Skip("set HYPERCUBE_FRAMEWORK_DIR")
	}
	o := testOptions()
	if published {
		o.FrameworkVersion = FrameworkVersion
	}
	o.Database = "sqlite"
	o.Queue = "sql"
	o.Outbox = true
	directory := filepath.Join(t.TempDir(), "project")
	if err := Generate(directory, o); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, "go", args...)
		cmd.Dir = directory
		cmd.Env = append(os.Environ(), "GOWORK=off", "OUTBOX_KEYS={\"primary\":\"AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=\"}")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("go %v: %v\n%s", args, err, out)
		}
	}
	if !published {
		run("mod", "edit", "-replace=github.com/go-hypercube/go-hypercube="+framework)
	}
	run("mod", "tidy")
	if err := os.WriteFile(filepath.Join(directory, "bootstrap/outbox_test.go"), []byte(generatedOutboxTest), 0o644); err != nil {
		t.Fatal(err)
	}
	run("test", "-race", "-count=1", "./bootstrap")
	run("run", "./cmd/app", "outbox", "status", "--json")
	run("run", "./cmd/app", "outbox", "prune", "--force")
}

// generatedOutboxTest validates the generated runtime against actual committed SQL.
const generatedOutboxTest = `package bootstrap
import("context";"testing";"time";"github.com/go-hypercube/go-hypercube/job";"github.com/go-hypercube/go-hypercube/database";"github.com/go-hypercube/go-hypercube/outbox")
// testJob is a registered target.
type testJob struct{}
// Name identifies this test registration.
func(testJob)Name()string{return "outbox-test"}
// Handle is intentionally unused: this test verifies queue handoff.
func(testJob)Handle(context.Context,*job.App,[]byte)error{return nil}
// TestOutboxRuntime verifies explicit migration, transactional recording, relay and repair.
func TestOutboxRuntime(t *testing.T){
 t.Chdir("..")
 a,err:=New(t.Context());if err!=nil{t.Fatal(err)}
 defer func(){ctx,cancel:=context.WithTimeout(context.Background(),5*time.Second);defer cancel();if err:=a.App.Shutdown(ctx);err!=nil{t.Error(err)};if err:=a.Close(ctx);err!=nil{t.Error(err)}}()
 if err:=a.App.RegisterJob(testJob{});err!=nil{t.Fatal(err)}
 if err:=a.MigrateInfrastructure(t.Context());err!=nil{t.Fatal(err)}
 var id string
 if err:=database.WithTx(t.Context(),a.App.DB(),nil,func(ctx context.Context,tx database.DBTX)error{var err error;id,err=a.App.DispatchTx(ctx,tx,"outbox-test",[]byte("PRIVATE"),job.DispatchConfig{});return err});err!=nil{t.Fatal(err)}
 ctx,cancel:=context.WithTimeout(t.Context(),5*time.Second);defer cancel()
 if err:=a.App.RelayOutbox(ctx,outbox.RelayOptions{Observer:func(_ context.Context,n outbox.Notification){if n.Phase=="sent"{cancel()}}});err!=nil{t.Fatal(err)}
 r,err:=a.App.Outbox().Lookup(t.Context(),id);if err!=nil||r.State!="sent"{t.Fatalf("record: %+v %v",r,err)}
 if _,err:=a.App.DB().ExecContext(t.Context(),"UPDATE hypercube_outbox SET state='blocked' WHERE message_id=?",id);err!=nil{t.Fatal(err)}
 if err:=a.App.Outbox().Retry(t.Context(),id);err!=nil{t.Fatal(err)}
 r,err=a.App.Outbox().Lookup(t.Context(),id);if err!=nil||r.State!="pending"{t.Fatalf("retry: %+v %v",r,err)}
}
`
