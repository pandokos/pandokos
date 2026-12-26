package anthropic

import (
	"slices"

	"github.com/pandokos/pandokos/internal/modules/llmgateway/family"
)

// The names of the members of a request body that this package reads (sprint 12.2, section 5.5);
// "model" is read by family.ParseModel, which takes the literal.
const (
	memberModel     = "model"
	memberMaxTokens = "max_tokens"
	memberStream    = "stream"

	memberTools    = "tools"
	memberMessages = "messages"
	memberSystem   = "system"
)

// ReadMembers is the set of top-level members of a request body that this family reads.
var ReadMembers = []string{memberModel, memberMaxTokens, memberStream}

// OtherModelMembers is the closed list of the members that let another model answer: "fallbacks", which the provider
// reads, and those of the routers and proxies that serve this family. The tools that name one are read by otherModel.
var OtherModelMembers = family.RouterModelMembers

// How a refusal names a model of a tool definition: in "tools", and inside the conversation, where the name stands
// for every place that can define a tool.
const (
	ToolModel       = memberTools + "[]." + memberModel
	InlineToolModel = "messages[].content[].tool.definition." + memberModel
)

// Request is a Messages API request body that was read.
type Request struct {
	table  family.Table
	body   []byte
	model  string
	stream bool
	modelV family.Member // byte range of the value of the model member
	bound  family.OutputBound
}

// ParseOperation reads the request body of an operation of the family. Every error wraps
// family.ErrInvalidRequest and carries a reason (family.InvalidReason): not_object, member_case,
// model_missing, model_duplicate, model_not_string or other_model. The body is not modified and is kept by the
// Request. Token counting never streams.
func ParseOperation(operation string, body []byte) (*Request, error) {
	return parseOperation(operation, body, false)
}

// parseOperation is ParseOperation for a request whose caller may or may not have switched on tools that are
// defined inside the conversation: only then is the conversation looked at.
func parseOperation(operation string, body []byte, inline bool) (*Request, error) {
	members, _, err := family.ScanObject(body)
	if err != nil {
		return nil, family.Invalid("not_object")
	}
	if family.CaseConflict(members, ReadMembers...) {
		return nil, family.Invalid("member_case")
	}
	model, mm, err := family.ParseModel(body, members)
	if err != nil {
		return nil, err
	}
	if err := otherModel(body, members, inline); err != nil {
		return nil, err
	}
	var stream bool
	bound := family.OutputBound{Choices: 1}
	if operation == OperationCountTokens {
		bound.None = true
	} else {
		bound.Tokens, _ = family.PositiveInt(body, members, memberMaxTokens, 12)
	}
	if operation == OperationMessages {
		if sm, ok := family.LastMember(members, memberStream); ok {
			stream = family.IsLiteral(body, sm, "true")
		}
	}
	return &Request{table: requestTables[operation], body: body, model: model, stream: stream, modelV: mm, bound: bound}, nil
}

// Model returns the model as the caller wrote it, JSON-decoded.
func (r *Request) Model() string { return r.model }

// Stream reports whether the caller asked for a stream.
func (r *Request) Stream() bool { return r.stream }

// OutputBound returns what the request says about the output it may produce.
func (r *Request) OutputBound() family.OutputBound { return r.bound }

// Prepare returns the body to forward: the value of the model member replaced by p.UpstreamModel
// when that is not empty and differs from Model(); every other byte as received, and the input
// slice itself when nothing changes. Anthropic streams always report usage, so strip is false.
func (r *Request) Prepare(p family.Preparation) (body []byte, strip bool) {
	if p.UpstreamModel == "" || p.UpstreamModel == r.model {
		return r.body, false
	}
	return family.Splice(r.body, r.modelV.Start, r.modelV.End, family.EncodeString(p.UpstreamModel)), false
}

// Texts returns every string of the body that is not structure.
func (r *Request) Texts() (family.RequestTexts, error) { return r.table.Read(r.body) }

// WithTexts returns the body with its texts replaced.
func (r *Request) WithTexts(protected []string) ([]byte, error) {
	return r.table.Write(r.body, protected)
}

// OtherModelRows returns the paths that the text tables of the family mark as letting other models answer.
func OtherModelRows() []string {
	var out []string
	for _, table := range requestTables {
		out = append(out, table.OtherModelRows()...)
	}
	slices.Sort(out)
	return slices.Compact(out)
}
