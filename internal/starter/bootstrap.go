package starter

import (
	"fmt"
	"sort"
	"strings"
)

// bootstrap constructs source from selected adapter fragments, retaining explicit ownership.
func bootstrap(o Options) (string, string, string, error) {
	imports := map[string]string{"context": "", "errors": "", "log/slog": "", "os": "", "time": "", "github.com/go-hypercube/go-hypercube/app": "", o.Module + "/config": "", o.Module + "/resources": "", o.Module + "/routes": "", o.Module + "/app/commands": "", o.Module + "/app/jobs": "", o.Module + "/database/seeders": "", "github.com/go-hypercube/go-hypercube/console": "", "github.com/go-hypercube/go-hypercube/scheduler": "", "github.com/go-hypercube/go-hypercube/web": ""}
	deps := map[string]string{}
	code := ` cfg,err:=config.Load(".env");if err!=nil{return nil,err}
 closers:=[]func(context.Context)error{}
 closeResources:=func(ctx context.Context)error{var result error;for i:=len(closers)-1;i>=0;i--{result=errors.Join(result,closers[i](ctx))};return result}
 defer func(){if err!=nil{cleanup,cancel:=context.WithTimeout(context.WithoutCancel(ctx),30*time.Second);defer cancel();err=errors.Join(err,closeResources(cleanup))}}()
 op:=&app.Options{Logger:slog.Default()}
 infrastructure:=[]func(context.Context)error{}
 `
	env := ""
	if o.Inspect {
		imports["github.com/go-hypercube/go-hypercube/inspect"] = ""
		code = strings.Replace(code, " closers:=", " var inspector *inspect.Inspector\n closers:=", 1)
		code = strings.Replace(code, "var result error;for", "var result error;if inspector!=nil{if err:=inspector.Close(ctx);err!=nil{return err}};for", 1)
		if o.InspectStore == "memory" {
			code += ` if cfg.Inspect.Enabled{inspector,err=newInspector(cfg,nil,"");if err!=nil{return nil,err}}
 `
		}
		env += "INSPECT_ENABLED=false\nINSPECT_ACCESS_KEY=\nINSPECT_APPLICATION=" + o.Module + "\n"
	}
	add := func(category, driver, alias string) {
		name := category + "-" + driver
		path := "github.com/go-hypercube/hypercube-" + name
		imports[path] = alias
		deps[path] = driverVersions[name]
	}
	if o.Database != "none" {
		imports["database/sql"] = ""
		imports["github.com/go-hypercube/go-hypercube/database"] = ""
		driver := o.Database
		dialect := map[string]string{"sqlite": "SQLite", "postgres": "Postgres", "mysql": "MySQL"}[driver]
		switch driver {
		case "sqlite":
			imports["github.com/mattn/go-sqlite3"] = "_"
			driver = "sqlite3"
			env += "DATABASE_DSN=file:app.db?_busy_timeout=5000&_journal_mode=WAL\n"
			if o.Inspect {
				env = strings.Replace(env, "file:app.db?", "file:app.db?_foreign_keys=on&", 1)
			}
		case "postgres":
			imports["github.com/jackc/pgx/v5/stdlib"] = "_"
			driver = "pgx"
			env += "DATABASE_DSN=postgres://localhost/app?sslmode=disable\n"
		case "mysql":
			imports["github.com/go-sql-driver/mysql"] = "_"
			env += "DATABASE_DSN=root@tcp(127.0.0.1:3306)/app?parseTime=true&loc=UTC\n"
		}
		if o.Inspect {
			if o.InspectStore == "sql" {
				code += fmt.Sprintf(` if cfg.Inspect.Enabled{historyDB,err:=sql.Open(%q,cfg.Database.DSN);if err!=nil{return nil,err};closers=append(closers,func(context.Context)error{return historyDB.Close()});inspector,err=newInspector(cfg,historyDB,database.%s);if err!=nil{return nil,err};infrastructure=append(infrastructure,func(ctx context.Context)error{return inspect.Migrate(ctx,historyDB,database.%s)})}
 `, driver, dialect, dialect)
			}
			code += fmt.Sprintf(` db,err:=openDatabase(%q,cfg.Database.DSN,inspector);if err!=nil{return nil,err};closers=append(closers,func(context.Context)error{return db.Close()});ping,cancel:=context.WithTimeout(ctx,5*time.Second);err=db.PingContext(ping);cancel();if err!=nil{return nil,err};op.Database=db;op.DatabaseDialect=database.%s
 `, driver, dialect)
		} else {
			code += fmt.Sprintf(` db,err:=sql.Open(%q,cfg.Database.DSN);if err!=nil{return nil,err};closers=append(closers,func(context.Context)error{return db.Close()});ping,cancel:=context.WithTimeout(ctx,5*time.Second);err=db.PingContext(ping);cancel();if err!=nil{return nil,err};op.Database=db;op.DatabaseDialect=database.%s
 `, driver, dialect)
		}
	}
	if o.Outbox {
		imports["github.com/go-hypercube/go-hypercube/outbox"] = ""
		imports["github.com/go-hypercube/go-hypercube/job/payload"] = ""
		code += ` jobKeys,err:=cfg.App.Keys.Derive("job-payload");if err!=nil{return nil,err};protector,err:=payload.FromKeys(jobKeys,false);if err!=nil{return nil,err};op.JobPayloadEncryption=protector
 intentKeys,err:=cfg.App.Keys.Derive("outbox-intent");if err!=nil{return nil,err};intentProtector,err:=payload.FromKeys(intentKeys,false);if err!=nil{return nil,err}
 outboxStore,err:=outbox.New(db,op.DatabaseDialect,cfg.Outbox.Scope,intentProtector);if err!=nil{return nil,err};op.Outbox=outboxStore;infrastructure=append(infrastructure,outboxStore.Migrate)
 `
		env += "OUTBOX_SCOPE=" + o.Module + "\n"
	}
	if o.Cache == "redis" || o.Queue == "redis" {
		imports["github.com/redis/go-redis/v9"] = "redis"
		code += ` redisOptions,err:=redis.ParseURL(cfg.Cache.RedisURL);if err!=nil{return nil,errors.New("REDIS_URL: invalid connection options")};redisClient:=redis.NewClient(redisOptions);closers=append(closers,func(context.Context)error{return redisClient.Close()})
 `
		env += "REDIS_URL=redis://127.0.0.1:6379/0\n"
	}
	if o.Cache == "valkey" || o.Queue == "valkey" {
		imports["github.com/valkey-io/valkey-go"] = "valkey"
		imports["net"] = ""
		code += ` valkeyClient,err:=valkey.NewClient(valkey.ClientOption{InitAddress:[]string{cfg.Cache.ValkeyAddress},Dialer:net.Dialer{Timeout:5*time.Second}});if err!=nil{return nil,err};closers=append(closers,func(context.Context)error{valkeyClient.Close();return nil})
 `
		env += "VALKEY_ADDR=127.0.0.1:6379\n"
	}
	add("cache", o.Cache, "cacheDriver")
	switch o.Cache {
	case "memory":
		code += ` cacheStore:=cacheDriver.New();op.Cache=cacheStore;closers=append(closers,cacheStore.Shutdown)
 `
	case "redis":
		code += " op.Cache=cacheDriver.New(redisClient)\n"
	case "valkey":
		code += " op.Cache=cacheDriver.New(valkeyClient)\n"
	case "sql":
		code += ` cacheOptions:=[]cacheDriver.Option{};if cfg.Cache.Namespace!=nil{cacheOptions=append(cacheOptions,cacheDriver.WithStorageNamespace(*cfg.Cache.Namespace))};cacheStore,err:=cacheDriver.New(db,op.DatabaseDialect,cacheOptions...);if err!=nil{return nil,err};op.Cache=cacheStore;infrastructure=append(infrastructure,cacheStore.Migrate)
 `
	}
	if o.Queue != "none" {
		add("queue", o.Queue, "queueDriver")
	}
	if o.Queue != "none" {
		code += " queueOptions:=[]queueDriver.Option{};if cfg.Queue.PollingTimeout!=nil{queueOptions=append(queueOptions,queueDriver.WithPollingTimeout(*cfg.Queue.PollingTimeout))}\n"
		if o.Queue != "memory" {
			code += "if cfg.Queue.PollingInterval!=nil{queueOptions=append(queueOptions,queueDriver.WithPollingInterval(*cfg.Queue.PollingInterval))}\n"
		}
		if o.Queue != "rabbitmq" {
			code += "if cfg.Queue.VisibilityTimeout!=nil{queueOptions=append(queueOptions,queueDriver.WithDefaultVisibilityTimeout(*cfg.Queue.VisibilityTimeout))}\n"
		}
		prefix := map[string]string{"sql": "WithStorageNamespace", "redis": "WithKeyPrefix", "valkey": "WithKeyPrefix", "rabbitmq": "WithNamePrefix"}[o.Queue]
		if prefix != "" {
			code += "if cfg.Queue.Prefix!=nil{queueOptions=append(queueOptions,queueDriver." + prefix + "(*cfg.Queue.Prefix))}\n"
		}
	}

	switch o.Queue {
	case "memory":
		code += " op.Queue=queueDriver.New(queueOptions...)\n"
	case "redis":
		code += " op.Queue=queueDriver.New(redisClient,queueOptions...)\n"
	case "valkey":
		code += " op.Queue=queueDriver.New(valkeyClient,queueOptions...)\n"
	case "sql":
		code += ` queueStore,err:=queueDriver.New(db,op.DatabaseDialect,queueOptions...);if err!=nil{return nil,err};op.Queue=queueStore;infrastructure=append(infrastructure,queueStore.Migrate)
 `
	case "rabbitmq":
		imports["github.com/rabbitmq/amqp091-go"] = "amqp"
		code += ` connection,err:=amqp.DialConfig(cfg.Queue.RabbitURL,amqp.Config{Dial:amqp.DefaultDial(5*time.Second)});if err!=nil{return nil,err};closers=append(closers,func(context.Context)error{return connection.Close()});queueStore:=queueDriver.New(connection,queueOptions...);op.Queue=queueStore;closers=append(closers,func(context.Context)error{return queueStore.Close()})
 `
		env += "RABBITMQ_URL=amqp://guest:guest@127.0.0.1:5672/\n"
	}
	if o.Queue == "sqs" || o.Storage == "s3" {
		imports["github.com/aws/aws-sdk-go-v2/config"] = "awsconfig"
		imports["github.com/aws/aws-sdk-go-v2/credentials"] = "credentials"
		deps["github.com/aws/aws-sdk-go-v2/credentials"] = "v1.19.24"
		deps["github.com/aws/aws-sdk-go-v2/config"] = "v1.33.28"
		code += ` awsLoad:=[]func(*awsconfig.LoadOptions)error{awsconfig.WithRegion(cfg.Storage.Region)};if cfg.Storage.AccessKey!=""{awsLoad=append(awsLoad,awsconfig.WithCredentialsProvider(credentials.NewStaticCredentialsProvider(cfg.Storage.AccessKey,cfg.Storage.SecretKey,cfg.Storage.SessionToken)))};awsOptions,err:=awsconfig.LoadDefaultConfig(ctx,awsLoad...);if err!=nil{return nil,err}
 `
		env += "AWS_REGION=us-east-1\n"
	}
	if o.Queue == "sqs" {
		imports["github.com/aws/aws-sdk-go-v2/service/sqs"] = "sqs"
		code += ` sqsClient:=sqs.NewFromConfig(awsOptions,func(o *sqs.Options){if endpoint:=cfg.Queue.Endpoint;endpoint!=""{o.BaseEndpoint=&endpoint}});op.Queue=queueDriver.New(sqsClient,queueOptions...)
 `
		env += "SQS_ENDPOINT=\n"
	}
	if o.Storage != "none" {
		add("storage", o.Storage, "storageDriver")
		imports["github.com/go-hypercube/go-hypercube/storage"] = ""
	}
	switch o.Storage {
	case "local":
		imports["github.com/gofrs/flock"] = ""
		imports["path/filepath"] = ""
		deps["github.com/gofrs/flock"] = "v0.12.1"
		code += ` root:=cfg.Storage.Root;if root==""{return nil,errors.New("STORAGE_ROOT required")};if err=os.MkdirAll(filepath.Dir(root),0755);err!=nil{return nil,err};lock:=flock.New(root+".lock");locked,err:=lock.TryLock();if err!=nil{return nil,err};if !locked{return nil,errors.New("local storage already owned by another process; use S3 for shared storage")};closers=append(closers,func(context.Context)error{return lock.Close()});diskOptions:=storageDriver.Options{Root:root};if cfg.Storage.SigningURL!=""{signingKeys,err:=cfg.App.Keys.Derive("storage-grants");if err!=nil{return nil,err};diskOptions.Signing=&storageDriver.SigningOptions{BaseURL:cfg.Storage.SigningURL,Keys:signingKeys}};disk,err:=storageDriver.New(diskOptions);if err!=nil{return nil,err};closers=append(closers,func(context.Context)error{return disk.Close()})
 `
		env += "STORAGE_ROOT=storage/app\n"
	case "s3":
		imports["github.com/aws/aws-sdk-go-v2/service/s3"] = "s3"
		code += ` s3Client:=s3.NewFromConfig(awsOptions,func(o *s3.Options){if endpoint:=cfg.Storage.Endpoint;endpoint!=""{o.BaseEndpoint=&endpoint;o.UsePathStyle=true};if cfg.Storage.PathStyle!=nil{o.UsePathStyle=*cfg.Storage.PathStyle}});disk,err:=storageDriver.New(storageDriver.Options{Client:s3Client,Bucket:cfg.Storage.Bucket});if err!=nil{return nil,err}
 `
		env += "S3_ENDPOINT=\nS3_BUCKET=\n"
	}
	if o.Storage != "none" {
		code += ` op.Storage,err=storage.NewManager(map[storage.DiskKey]storage.Store{storage.NewDiskKey("uploads"):disk});if err!=nil{return nil,err}
 `
	}
	if o.Inspect {
		code += ` if inspector!=nil{op.Logger=slog.New(inspector.Handler(op.Logger.Handler()));op.Cache=inspector.Cache(op.Cache)}
 `
	}
	code += ` resourceCount:=len(closers)
 schedules,err:=scheduler.New();if err!=nil{return nil,err};closers=append(closers,func(context.Context)error{return schedules.Shutdown()});op.Scheduler=schedules
 application,err:=app.New(op);if err!=nil{return nil,err};closers=append(closers,application.Shutdown)
 if err=RegisterProviders(ctx,application);err!=nil{return nil,err}
 if err=application.RegisterCommand(commands.Registry()...);err!=nil{return nil,err}
 if err=application.RegisterJob(jobs.Registry()...);err!=nil{return nil,err}
 if err=application.RegisterSeeder(seeders.Registry()...);err!=nil{return nil,err}
 `
	extra := ""
	if o.Inspect {
		code += ` if inspector!=nil{if err=inspector.Attach(application);err!=nil{return nil,err}}
 `
	}
	if o.Database != "none" {
		imports[o.Module+"/database"] = "appDatabase"
		code += ` migrations,err:=appDatabase.Migrations();if err!=nil{return nil,err};if err=application.RegisterMigrationFromFs(migrations);err!=nil{return nil,err}
 `
	}

	code += ` result:=&console.Application{App:application,Scheduler:schedules,Close:func(ctx context.Context)error{return closeResources(ctx)},MigrateInfrastructure:func(ctx context.Context)error{for _,migrate:=range infrastructure{if err:=migrate(ctx);err!=nil{return err}};return nil}}
 result.Web=func(overrides ...web.Option)(*web.Server,error){csrfKeys,err:=cfg.App.Keys.Derive("csrf");if err!=nil{return nil,err};templates,err:=resources.Views();if err!=nil{return nil,err};options:=[]web.Option{web.WithAddress(cfg.App.Address),web.WithDevelopment(cfg.App.Development),web.WithCSRFKeys(csrfKeys),web.WithTemplates(templates)};options=append(options,overrides...);site:=web.New(application,options...);site.Web(routes.Web);site.API("/api",routes.API);return site,nil}
 closers=closers[:resourceCount]
 return result,nil
 `
	if o.Inspect {
		code = strings.Replace(code, "site.API(\"/api\",routes.API);return site,nil", "site.API(\"/api\",routes.API);if inspector!=nil{if err:=mountInspect(inspector,site,cfg.Inspect.AccessKey);err!=nil{return nil,err}};return site,nil", 1)
	}
	// Normal console cleanup owns scheduler/app shutdown; avoid duplicate ownership.
	// Error cleanup above still needs every partial resource.

	keys := make([]string, 0, len(imports))
	for path := range imports {
		keys = append(keys, path)
	}
	sort.Strings(keys)
	source := "// Package bootstrap constructs this project's explicitly selected dependencies.\npackage bootstrap\nimport(\n"
	for _, path := range keys {
		source += imports[path] + fmt.Sprintf(" %q\n", path)
	}
	source += ")\n// New constructs registrations and resources without starting work or migrating.\nfunc New(ctx context.Context)(result *console.Application,err error){\n" + strings.Replace(code, "result:=&console.Application", "result=&console.Application", 1) + "}\n" + extra

	keys = keys[:0]
	for path := range deps {
		keys = append(keys, path)
	}
	sort.Strings(keys)
	requirements := ""
	for _, path := range keys {
		requirements += fmt.Sprintf(" %s %s\n", path, deps[path])
	}
	return source, requirements, env, nil
}
