package tui

import "strings"

// describeOperation explains the selected action without running discovery or application code.
func describeOperation(op operation) string {
	switch op.Name {
	case "Serve":
		return "Start the application's HTTP server after reviewing its settings."
	case "Routes":
		return "Discover routes. This command may invoke application Boot hooks."
	case "Migrate status":
		return "Read migration status without applying migrations."
	case "Migrate up":
		return "Apply pending application and infrastructure migrations explicitly."
	case "Migrate rollback":
		return "Roll back selected migration steps; persistent data may be changed or deleted."
	case "Migrate down":
		return "Roll back migrations; persistent data may be changed or deleted."
	case "Seed status":
		return "Read which seeders have already run."
	case "Seed run":
		return "Run selected seeders after reviewing their persistent data changes."
	case "Worker":
		return "Start a worker for an explicitly selected queue."
	case "Command list":
		return "List registered application commands. Execution may invoke Boot hooks."
	case "Command run":
		return "Run a registered command with literal arguments, without shell evaluation."
	case "Schedule list":
		return "Discover registered schedules. Execution may invoke Boot hooks."
	case "Schedule run":
		return "Start the scheduler until it is stopped or its deadline expires."
	case "Outbox status":
		return "Read outbox state without starting a relay worker."
	case "Outbox relay":
		return "Run the relay that publishes eligible outbox records."
	case "Outbox retry":
		return "Make a selected outbox record eligible for another delivery attempt."
	case "Outbox prune":
		return "Delete eligible retained outbox records after explicit confirmation."
	case "Scaffold":
		return "Generate a selected application component without running it."
	case "Create project":
		return "Configure and generate a new project without overwriting an existing directory."
	}
	return "Review settings before running this application operation."
}

// describeField explains one typed setting while leaving its value and validation unchanged.
func describeField(f field) string {
	switch f.Label {
	case "directory":
		return "A new directory will be created; existing folders are kept."
	case "module":
		return "The Go module path identifies imports in your project."
	case "database":
		return "Choose the database backend, or None for a SQL-free project."
	case "cache":
		return "Choose where cached values will be stored."
	case "queue":
		return "Choose the queue backend or queue name used by this operation."
	case "storage":
		return "Choose the storage backend, or None to omit file storage."
	case "outbox":
		return "Outbox requires a database and queue; migrations remain explicit."
	case "inspect":
		return "Inspect is opt-in and exposes authorized read-only diagnostic history."
	case "inspect-store":
		return "Choose where captured Inspect history is retained."
	case "namespace":
		return "Select an application namespace; leave empty to use the command's default scope."
	case "framework-version":
		return "Select a compatible published framework version."
	case "arguments (JSON array)":
		return "Supply a JSON array of literal command arguments; no shell evaluates them."
	case "json":
		return "Choose human-readable text or JSON output."
	case "kind":
		return "Choose the kind of application component to generate."
	case "concurrency":
		return "Limit the number of concurrent workers for this operation."
	}
	if strings.Contains(f.Flag, "timeout") {
		return "Set the operation's time budget using a Go duration, such as 30s or 5m."
	}
	return "Review this value before executing the operation."
}

// describeChoices supplies stable explanatory copy for driver and boolean choices.
func describeChoices(f field) map[string]string {
	var result map[string]string
	switch f.Label {
	case "database":
		result = map[string]string{"none": "No database will be configured.", "sqlite": "SQLite stores data in a local file. Requires CGO and a C compiler.", "postgres": "Requires a running PostgreSQL server.", "mysql": "Requires a running MySQL server."}
	case "cache":
		result = map[string]string{"memory": "Use an in-process cache; entries do not survive process exit.", "sql": "Store cached values in SQL; requires a database and explicit migrations.", "redis": "Store cached values in a running Redis service.", "valkey": "Store cached values in a running Valkey service."}
	case "queue":
		result = map[string]string{"none": "Do not configure a queue backend.", "memory": "Memory queues are process-local and cannot communicate across processes.", "sql": "Persist jobs in SQL; requires a database and explicit migrations.", "redis": "Use a running Redis service to communicate between worker processes.", "valkey": "Use a running Valkey service to communicate between worker processes.", "rabbitmq": "Use an externally provisioned RabbitMQ service.", "sqs": "Use a provisioned AWS SQS queue with configured access credentials."}
	case "storage":
		result = map[string]string{"none": "Do not configure file storage.", "local": "Use local disk storage; one process owns the configured storage root.", "s3": "Use an S3 bucket with configured access credentials."}
	case "inspect-store":
		result = map[string]string{"memory": "Keep diagnostic history in this process; it is lost on exit.", "sql": "Persist diagnostic history in SQL; requires a database and explicit migrations."}
	case "json":
		result = map[string]string{"false": "Use human-readable command output.", "true": "Use structured JSON command output."}
	}
	if result == nil {
		result = map[string]string{}
	}
	for _, choice := range f.Choices {
		if result[choice] == "" {
			switch choice {
			case "false":
				result[choice] = "Leave this optional behavior disabled."
			case "true":
				result[choice] = "Explicitly enable this optional behavior."
			default:
				result[choice] = "Generate a " + choice + " application component."
			}
		}
	}
	return result
}

// describe enriches presentation metadata without changing the supported command contract.
func describe(op *operation) {
	op.Description = describeOperation(*op)
	for i := range op.Fields {
		f := &op.Fields[i]
		f.Description = describeField(*f)
		if len(f.Choices) > 0 {
			f.ChoiceDescriptions = describeChoices(*f)
		}
	}
}
