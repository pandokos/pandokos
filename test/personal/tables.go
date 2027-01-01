package personal

// The tables of where a value may be and of what is searched, as data. They were written before the first run
// (design of sprint 16.5, section 6.6); a new row is a decision of the maintainer.

// Place is a place of a request, or a place outside it where a value may be, with what is expected of the value: a
// token, refused, or clear in the places that a row names. Known is a value that the scope or the policy knows,
// Unknown a name that only the recognizer finds.
type Place struct {
	ID, Place, Known, Unknown string
}

const (
	token   = "token"
	refused = "refused"

	markedIdentifier = "token (mode marked: inside a marker only, else clear: P-5)"
	aKeyOutcome      = "a key of metadata: clear: C-6; a key of a document: token (mode marked: inside a marker only, else clear)"
)

// Places are the places of a request.
var Places = []Place{
	{"Q-1", "text: messages, system text, instructions, input and output of a tool, queries and results", token, token},
	{"Q-2", "user, metadata.user_id, safety_identifier, prompt_cache_key, the values of metadata in the body", markedIdentifier, markedIdentifier},
	{"Q-3", "the name of a participant", refused, "refused; a name that nobody finds: clear: C-1"},
	{"Q-4", "a reasoning block that can be read", "refused (mode marked: clear: C-2)", "clear: C-2"},
	{"Q-5", "a reasoning block with a signature or encrypted", "clear: C-3", "clear: C-3"},
	{"Q-6", "the definition of a tool and its schema, tool_choice, response_format, text.format", "clear: C-4", "clear: C-4"},
	{"Q-7", "mcp_servers and the connectors of a tool", "clear: C-5", "clear: C-5"},
	{"Q-8", "a key of metadata, of any form; a key of a JSON document that a tool is given", aKeyOutcome, aKeyOutcome},
	{"Q-9", "a member name of another form that no table chooses, of the body or of a turn (not a key of metadata or of a document)", refused, refused},
	{"Q-10", "a metadata header", refused, "clear: C-7"},
	{"Q-11", "mode marked: inside a marker", token, token},
	{"Q-12", "mode marked: outside every marker", "clear: P-5", "clear: P-5"},
	{"Q-13", "any place, from an exempt account or for an exempt model", "clear: P-4", "clear: P-4"},
	{"Q-14", "a part that cannot be read", "no value is planted", "no value is planted"},
	{"Q-15", "an identifier, or the name of a tool, a function or a server of a conversation", "clear: C-8", "clear: C-8"},
}

// Elsewhere are the other places where a value may be; everywhere else it is a defect.
var Elsewhere = []Place{
	{ID: "P-1", Place: "what a caller gets back for its own request, when the answer is a success, and the output of the commands that print it"},
	{ID: "P-2", Place: "what exportVaultValues answers, and the file of values of an export made with the vault"},
	{ID: "P-3", Place: "the request Pandokos sends to the recognizer"},
	{ID: "P-4", Place: "what the provider receives from an exempt account or for an exempt model"},
	{ID: "P-5", Place: "in mode marked, a value outside a marker: at the provider and in the text export"},
	{ID: "P-6", Place: "a term, an allowed value or an expression of a policy: in getPolicyContent and in a declarative document"},
	{ID: "P-7", Place: "the name of a scope and the identifier of a person: in their two columns, so in a dump, a backup, the " +
		"write-ahead log and the statement log, and in the answers of describeScope and listScopes"},
}

// Left is a value that leaves in clear by design.
type Left struct{ ID, InClear, FoundIn, DecidedBy string }

// Residual are the places where a value of a protected account leaves in clear by design.
var Residual = []Left{
	{"C-1", "a participant's name that no known value, term or expression matches and in which the recognizer finds no person and no verified value",
		"at the provider", "sprint 16.4, 6.4"},
	{"C-2", "in a readable reasoning block, a name the scope does not know yet", "at the provider", "sprint 16.4, 6.4"},
	{"C-3", "anything in a signed or encrypted reasoning block", "at the provider", "S-8"},
	{"C-4", "anything in the definition of a tool or a schema", "at the provider", "S-8"},
	{"C-5", "anything in mcp_servers and connectors", "at the provider", "sprint 16.4, 6.4"},
	{"C-6", "a value used as a key", "at the provider; in tokens-only outputs the key is unchanged", "S-13"},
	{"C-7", "in a metadata header, what only the model of the recognizer finds, such as a name nobody declared",
		"the usage record, the usage export, the reports, the usage events", "sprint 16.4"},
	{"C-8", "a value written where the request holds an identifier or a name of a tool, a function or a server",
		"at the provider", "sprint 16.4, 6.4"},
}

// The two ways a leak reaches an output.
const (
	LeakSent    = "sent"    // sent to the product on a way that is allowed to reach the output
	LeakWritten = "written" // written by the test into the collected bytes: no allowed way reaches the output
)

// OutputRow is one output that is searched. Suite is the directory of the suite that collects it; while no suite
// does, Pending names the part of the sprint that brings it.
type OutputRow struct {
	Row                           Output
	Constant, Name, Control, Leak string
	Suite, Pending                string
}

const split = "test/topology"

// Outputs are the outputs searched.
var Outputs = []OutputRow{
	{OutLogs, "OutLogs", "standard output and error of every process and command", "a request identifier", LeakWritten, split, ""},
	{OutTelemetry, "OutTelemetry", "spans and metrics over OTLP, and /metrics of every process", "a metric of the module", LeakWritten, split, ""},
	{OutUsage, "OutUsage", "usage records: the ledger, the usage export, the reports, the usage events", "a request identifier", LeakSent, split, ""},
	{OutAudit, "OutAudit", "audit rows of the tenant, the organization and the platform, and the audit export", "a request identifier", LeakSent, split, ""},
	{OutEvents, "OutEvents", "events: the log, a delivery to a webhook, the event export", "the type of an event", LeakWritten, split, ""},
	{OutCounters, "OutCounters", "the counter store: every key and value", "the identifier of a tenant", LeakWritten, split, ""},
	{OutTenantExport, "OutTenantExport", "the tenant export", "the identifier of the tenant", LeakSent, split, ""},
	{OutDeclarative, "OutDeclarative", "a declarative export by a caller that may not read a content, the output of apply and of a plan",
		"the name of a service account", LeakSent, split, ""},
	{OutTextExport, "OutTextExport", "the export of the text, at a collector of the tenant, in mode all and in mode marked",
		"a token", LeakSent, split, ""},
	{OutProvider, "OutProvider", "what the provider receives from a protected account, in both modes", "a token", LeakSent, split, ""},
	{OutErrors, "OutErrors", "error answers of every listener", "a request identifier", LeakWritten, split, ""},
	{OutColumns, "OutColumns", "every column of every table, as text and as bytes", "a request identifier", LeakSent, split, ""},
	{OutDumps, "OutDumps", "the logical dump, the physical backup and the write-ahead log", "a table of the module", LeakSent, "test/drill", ""},
	{OutStatements, "OutStatements", "the statement log of PostgreSQL and pg_stat_statements", "a statement of the module", LeakSent, split, ""},
	{OutRecognizer, "OutRecognizer", "the recognizer: its log, /v1/info, the health routes and the 404", "a line of its log", LeakWritten, "test/compose", ""},
	{OutMove, "OutMove", "the bundle of a move and the outputs of the five commands", "the identifier of a tenant", LeakSent, "test/cells", ""},
	{OutHealth, "OutHealth", "/healthz and /readyz", "the word of the answer", LeakWritten, split, ""},
	{OutKeyService, "OutKeyService", "what the key service receives", "the path of the key", LeakWritten, split, ""},
	{OutGoroutines, "OutGoroutines", "the goroutine dump of a process that gets SIGQUIT", "a goroutine of the server", LeakWritten, split, ""},
	{OutVaultExport, "OutVaultExport", "an export with the vault but for its files of values and of scopes: the other files and " +
		"both outputs of the command; a refusal of exportVaultValues", "the identifier of the tenant", LeakSent, split, ""},
}
