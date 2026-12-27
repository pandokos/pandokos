// Package adminapi is the administration API as Go: the types, the server interface, the router
// and the client. adminapi.gen.go is generated from api/openapi/admin.v1.yaml by
// internal/apigen; this file is the hand-written part the generated code relies on. The package
// imports only the standard library.
package adminapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"
)

// Operation describes one operation of the document.
type Operation struct {
	ID         string // operationId
	Method     string
	Path       string // as in the document, with {name} segments
	Permission string // x-pandokos-permission; empty for a public operation
	// Owner is the x-pandokos-owner of the operation's tag: "kernel" or the name of a module.
	Owner string
	// Public marks an operation that needs no credential (x-pandokos-public): sign-in.
	Public bool
	// Idempotent marks an operation that takes the Idempotency-Key header (it answers 201).
	Idempotent bool
	// ReasonRequired marks an operation whose body carries a reason that must not be empty
	// (x-pandokos-reason: required).
	ReasonRequired bool
	Status         int // status of the successful response
	HasBody        bool
	PathParams     []PathParam
	// CarriesValues marks an operation whose body carries personal values (x-pandokos-values).
	CarriesValues bool
}

// PathParam is one {name} segment and the pattern its value must match.
type PathParam struct {
	Name    string
	Pattern *regexp.Regexp
}

// Nullable is a member that can be absent, null or a value (ServiceAccountUpdate.valid_until).
type Nullable[T any] struct {
	Set   bool // the member was present
	Null  bool // it was null
	Value T
}

// Null returns a member that is present and null.
func Null[T any]() Nullable[T] { return Nullable[T]{Set: true, Null: true} }

// Value returns a member that is present with a value.
func Value[T any](v T) Nullable[T] { return Nullable[T]{Set: true, Value: v} }

// IsZero makes the omitzero tag leave an absent member out.
func (n Nullable[T]) IsZero() bool { return !n.Set }

// MarshalJSON writes null or the value.
func (n Nullable[T]) MarshalJSON() ([]byte, error) {
	if n.Null || !n.Set {
		return []byte("null"), nil
	}
	return json.Marshal(n.Value)
}

// UnmarshalJSON records that the member was present, and whether it was null.
func (n *Nullable[T]) UnmarshalJSON(b []byte) error {
	n.Set, n.Null = true, false
	if string(bytes.TrimSpace(b)) == "null" {
		n.Null = true
		return nil
	}
	return json.Unmarshal(b, &n.Value)
}

// Optional is a member of an update body that is absent or present with a value. Presence is
// what matters: a present empty string, zero or false is a change, an absent member is not. A
// null is refused (UnmarshalJSON fails); the members that can be cleared with null are Nullable.
type Optional[T any] struct {
	Set   bool // the member was present
	Value T
}

// Some returns a member that is present with a value.
func Some[T any](v T) Optional[T] { return Optional[T]{Set: true, Value: v} }

// IsZero makes the omitzero tag leave an absent member out.
func (o Optional[T]) IsZero() bool { return !o.Set }

// MarshalJSON writes the value.
func (o Optional[T]) MarshalJSON() ([]byte, error) { return json.Marshal(o.Value) }

// valueType is the type of the value, for the walk of a body.
func (Optional[T]) valueType() reflect.Type { return reflect.TypeFor[T]() }

// errNullMember is reported by Optional.UnmarshalJSON for a null.
var errNullMember = errors.New("must not be null")

// UnmarshalJSON records that the member was present; null is an error.
func (o *Optional[T]) UnmarshalJSON(b []byte) error {
	if string(bytes.TrimSpace(b)) == "null" {
		return errNullMember
	}
	o.Set = true
	// The decoder of the body does not reach inside a member with its own UnmarshalJSON: an object is closed here.
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	return d.Decode(&o.Value)
}

// RequestError is a request that the router refuses before the Server sees it.
type RequestError struct {
	Status int          // 400, 404, 413 or 415
	Code   ProblemCode  // invalid_request, not_found, request_too_large, unsupported_media_type
	Fields []FieldError // for invalid_request, when single members are at fault
	// Successor is the name of the scope to use instead; written only with scope_retired.
	Successor string
}

func (e *RequestError) Error() string { return "adminapi: " + string(e.Code) }

// ErrNoRoute is passed to Hooks.Error when no operation matches the method and the path.
var ErrNoRoute = &RequestError{Status: http.StatusNotFound, Code: ProblemCodeNotFound}

// requireReason refuses an empty reason, or one that is only white space.
func requireReason(reason string) error {
	if strings.TrimSpace(reason) == "" {
		return invalidField("reason", "must not be empty")
	}
	return nil
}

func invalid(fields []FieldError) *RequestError {
	return &RequestError{Status: http.StatusBadRequest, Code: ProblemCodeInvalidRequest, Fields: fields}
}

func invalidField(field, message string) *RequestError {
	return invalid([]FieldError{{Field: field, Message: message}})
}

// Hooks connect the generated router to the code that authenticates, authorizes and reports.
type Hooks struct {
	// Before runs when an operation matched, before the query and the body are read. It
	// authenticates and authorizes; the context it returns is the one the Server receives.
	Before func(ctx context.Context, r *http.Request, op *Operation, params map[string]string) (context.Context, error)
	// Error writes the response for err: ErrNoRoute (op is nil), an error of Before, a
	// *RequestError, or an error of the Server.
	Error func(w http.ResponseWriter, r *http.Request, op *Operation, err error)
	// MaxBodyBytes limits request bodies.
	MaxBodyBytes int64
}

type handler struct {
	routes map[string]routeFunc
	hooks  Hooks
}

// routeFunc reads the request of one operation and calls the server that owns it.
type routeFunc func(h *handler, op *Operation, w http.ResponseWriter, r *http.Request, params map[string]string)

// Routes are the operations one owner serves: one function per operation, made by the generated
// KernelRoutes and LlmGatewayRoutes over the owner's server.
type Routes struct {
	owner string
	fns   map[string]routeFunc
}

// MapErrors returns the routes with every error of their servers passed through f before the error hook sees
// it: an owner uses it to give its own errors the problems they have in the API. f returns err when it has
// nothing to say about it.
func (r Routes) MapErrors(f func(error) error) Routes {
	out := Routes{owner: r.owner, fns: make(map[string]routeFunc, len(r.fns))}
	for id, fn := range r.fns {
		out.fns[id] = func(h *handler, op *Operation, w http.ResponseWriter, req *http.Request, params map[string]string) {
			mapped := *h
			mapped.hooks.Error = func(w http.ResponseWriter, r *http.Request, op *Operation, err error) {
				h.hooks.Error(w, r, op, f(err))
			}
			fn(&mapped, op, w, req, params)
		}
	}
	return out
}

// NewRouter returns the router of the administration API over the routes given. The API is one
// document: it panics when an operation has no route or two, and says which. All three hooks are required.
func NewRouter(h Hooks, routes ...Routes) http.Handler {
	if h.Before == nil || h.Error == nil || h.MaxBodyBytes <= 0 {
		panic("adminapi: NewRouter needs all Hooks")
	}
	merged := make(map[string]routeFunc, len(Operations))
	owners := map[string]string{}
	for _, r := range routes {
		for i := range Operations {
			op := &Operations[i]
			fn, ok := r.fns[op.ID]
			if !ok {
				continue
			}
			if _, dup := merged[op.ID]; dup {
				panic(fmt.Sprintf("adminapi: operation %s has two routes (%s and %s)", op.ID, owners[op.ID], r.owner))
			}
			merged[op.ID] = fn
			owners[op.ID] = r.owner
		}
	}
	for i := range Operations {
		if _, ok := merged[Operations[i].ID]; !ok {
			panic(fmt.Sprintf("adminapi: operation %s has no route (owner %s)", Operations[i].ID, Operations[i].Owner))
		}
	}
	return &handler{routes: merged, hooks: h}
}

// NewHandler is NewRouter with the routes of every owner over one Server: for the tests and the fakes.
func NewHandler(s Server, h Hooks) http.Handler {
	if s == nil {
		panic("adminapi: NewHandler needs a Server and all Hooks")
	}
	return NewRouter(h, allRoutes(s)...)
}

func (h *handler) fail(w http.ResponseWriter, r *http.Request, op *Operation, err error) {
	h.hooks.Error(w, r, op, err)
}

// Match finds the operation for a method and a path. A path parameter that does not match its
// pattern is not a match: a malformed identifier is the same as an unknown resource.
func Match(method, path string) (*Operation, map[string]string) {
	if !strings.HasPrefix(path, "/") {
		return nil, nil
	}
	segs := strings.Split(path[1:], "/")
next:
	for i := range Operations {
		op := &Operations[i]
		want := strings.Split(op.Path[1:], "/")
		if op.Method != method || len(want) != len(segs) {
			continue
		}
		params := map[string]string{}
		for j, w := range want {
			if strings.HasPrefix(w, "{") {
				name := w[1 : len(w)-1]
				for _, p := range op.PathParams {
					if p.Name == name && !p.Pattern.MatchString(segs[j]) {
						continue next
					}
				}
				params[name] = segs[j]
			} else if w != segs[j] {
				continue next
			}
		}
		return op, params
	}
	return nil, nil
}

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	op, params := Match(r.Method, r.URL.Path)
	if op == nil {
		h.fail(w, r, nil, ErrNoRoute)
		return
	}
	ctx, err := h.hooks.Before(r.Context(), r, op, params)
	if err != nil {
		h.fail(w, r, op, err)
		return
	}
	h.routes[op.ID](h, op, w, r.WithContext(ctx), params)
}

// parseQuery returns the query parameters. A parameter that the operation does not declare, or
// that is given twice, is an error: nothing a caller adds is silently ignored.
func parseQuery(r *http.Request, allowed ...string) (map[string]string, error) {
	values, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return nil, invalidField("query", "is not a valid query string")
	}
	out := map[string]string{}
	var errs []FieldError
	for name, vs := range values {
		known := false
		for _, a := range allowed {
			known = known || a == name
		}
		switch {
		case !known:
			errs = append(errs, FieldError{Field: "query", Message: "has a parameter this operation does not take"})
		case len(vs) != 1:
			errs = append(errs, FieldError{Field: name, Message: "must be given once"})
		default:
			out[name] = vs[0]
		}
	}
	if len(errs) > 0 {
		return nil, invalid(errs[:1])
	}
	return out, nil
}

// parseQueryLists is parseQuery for an operation with parameters that may be repeated (lists): their
// values are returned in the second map, in the order given; every other declared parameter is
// given once, as with parseQuery.
func parseQueryLists(r *http.Request, lists []string, allowed ...string) (map[string]string, map[string][]string, error) {
	values, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return nil, nil, invalidField("query", "is not a valid query string")
	}
	out := map[string]string{}
	many := map[string][]string{}
	for name, vs := range values {
		switch {
		case slices.Contains(lists, name):
			many[name] = vs
		case !slices.Contains(allowed, name):
			return nil, nil, invalid([]FieldError{{Field: "query", Message: "has a parameter this operation does not take"}})
		case len(vs) != 1:
			return nil, nil, invalid([]FieldError{{Field: name, Message: "must be given once"}})
		default:
			out[name] = vs[0]
		}
	}
	return out, many, nil
}

// parseQueryLenient is parseQuery for an operation marked x-pandokos-lenient-query: a parameter
// that the operation does not declare is ignored (an identity provider adds some to its
// callback); a declared one that is given twice is still an error.
func parseQueryLenient(r *http.Request, allowed ...string) (map[string]string, error) {
	values, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return nil, invalidField("query", "is not a valid query string")
	}
	out := map[string]string{}
	for _, name := range allowed {
		switch vs := values[name]; len(vs) {
		case 0:
		case 1:
			out[name] = vs[0]
		default:
			return nil, invalidField(name, "must be given once")
		}
	}
	return out, nil
}

// nestedSpec describes a member of a schema that is an object (or an array of objects): the
// members that object requires, and its own nested members.
type nestedSpec struct {
	Name     string
	Many     bool // an array of objects
	Required []string
	Nested   []nestedSpec
}

// missingNested lists the required members that are absent (or null) in the nested objects of
// members, with the name of the member and the index of the item in front of their names.
func missingNested(members map[string]json.RawMessage, nested []nestedSpec, prefix string) []FieldError {
	var errs []FieldError
	for _, n := range nested {
		raw, ok := members[n.Name]
		if !ok {
			continue
		}
		var items []json.RawMessage
		if n.Many {
			if json.Unmarshal(raw, &items) != nil {
				continue // the wrong type is reported by the decoder
			}
		} else {
			items = []json.RawMessage{raw}
		}
		for i, item := range items {
			var obj map[string]json.RawMessage
			if json.Unmarshal(item, &obj) != nil || obj == nil {
				continue
			}
			path := prefix + n.Name
			if n.Many {
				path += "[" + strconv.Itoa(i) + "]"
			}
			for _, name := range n.Required {
				if v, ok := obj[name]; !ok || string(v) == "null" {
					errs = append(errs, FieldError{Field: path + "." + name, Message: "is required"})
				}
			}
			errs = append(errs, missingNested(obj, n.Nested, path+".")...)
		}
	}
	return errs
}

// decodeBody reads a JSON object into dst. Unknown members, missing required members (of the body
// and of the objects nested in it), a second JSON value and a body over the limit are errors. A
// body that is not required may be empty.
func decodeBody(r *http.Request, limit int64, bodyRequired bool, required []string, nested []nestedSpec, dst any) error {
	raw, err := io.ReadAll(http.MaxBytesReader(nil, r.Body, limit))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return &RequestError{Status: http.StatusRequestEntityTooLarge, Code: ProblemCodeRequestTooLarge}
		}
		return invalidField("body", "could not be read")
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		if bodyRequired {
			return invalidField("body", "is required")
		}
		return nil
	}
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/json" {
		return &RequestError{Status: http.StatusUnsupportedMediaType, Code: ProblemCodeUnsupportedMediaType}
	}
	var members map[string]json.RawMessage
	if err := json.Unmarshal(raw, &members); err != nil || members == nil {
		return invalidField("body", "must be a JSON object")
	}
	var errs []FieldError
	for _, name := range required {
		if v, ok := members[name]; !ok || string(v) == "null" {
			errs = append(errs, FieldError{Field: name, Message: "is required"})
		}
	}
	errs = append(errs, missingNested(members, nested, "")...)
	if se, ok := dst.(interface{ sentEmpty() []string }); ok {
		for _, name := range se.sentEmpty() {
			if string(members[name]) == `""` {
				errs = append(errs, FieldError{Field: name, Message: "must not be empty"})
			}
		}
	}
	if len(errs) > 0 {
		return invalid(errs)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		var te *json.UnmarshalTypeError
		if errors.As(err, &te) && te.Field != "" {
			// From Go 1.27 the field path of an error inside a member's own UnmarshalJSON
			// (Optional, Nullable) is relative to that member ("0", "tier"), not to the body.
			// Name the body's member then.
			field := te.Field
			if top, _, _ := strings.Cut(field, "."); members[top] == nil {
				if name := wrongMember(members, dst); name != "" {
					field = name
				}
			}
			return invalidField(field, "has the wrong type")
		}
		if name, ok := strings.CutPrefix(err.Error(), "json: unknown field "); ok {
			if _, ok := dst.(interface{ carriesValues() }); ok {
				// A member name may be the name of a person: only the object that holds it is said.
				return invalidField(holderOfUnknownMember(raw, reflect.TypeOf(dst)), "has a member that is not part of this body")
			}
			if carriesSecret(dst) {
				// A secret put in the place of a member name must not come back in the answer.
				return invalidField("body", "has a member that is not part of this body")
			}
			return invalidField(strings.Trim(name, `"`), "is not a member of this body")
		}
		if name := wrongMember(members, dst); name != "" {
			if errors.Is(err, errNullMember) {
				return invalidField(name, errNullMember.Error())
			}
			return invalidField(name, "is not a valid value")
		}
		return invalidField("body", "does not match the schema")
	}
	return nil
}

// holderOfUnknownMember returns the path of the object of raw that holds the first member t does not have:
// "body", "people[0]", "people[0].names[1]". The path is made of the names of t and of positions, never of
// anything raw holds. raw is valid JSON.
func holderOfUnknownMember(raw []byte, t reflect.Type) string {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber() // a number too large for a float must not stop the walk
	if path, found := walkMembers(dec, t, ""); found && path != "" {
		return path
	}
	return "body"
}

// walkMembers reads the next value of dec beside the type it decodes into, and stops at the first member of an
// object that its struct does not have. A nil type reads the value without looking into it.
func walkMembers(dec *json.Decoder, t reflect.Type, path string) (string, bool) {
	for t != nil {
		if o, ok := reflect.Zero(t).Interface().(interface{ valueType() reflect.Type }); ok && t.Kind() == reflect.Struct {
			t = o.valueType()
		} else if t.Kind() == reflect.Pointer {
			t = t.Elem()
		} else {
			break
		}
	}
	if t != nil && reflect.PointerTo(t).Implements(reflect.TypeFor[json.Unmarshaler]()) {
		t = nil // the type reads itself: it has no members of the schema
	}
	tok, err := dec.Token()
	if err != nil {
		return "", false
	}
	switch tok {
	case json.Delim('{'):
		for dec.More() {
			key, err := dec.Token()
			if err != nil {
				return "", false
			}
			var member reflect.Type
			at := path // the keys of a map are the caller's: they are not in the path
			switch {
			case t != nil && t.Kind() == reflect.Struct:
				name, _ := key.(string)
				field, ok := jsonMember(t, name)
				if !ok {
					return path, true
				}
				member = field.Type
				at, _, _ = strings.Cut(field.Tag.Get("json"), ",")
				if path != "" {
					at = path + "." + at
				}
			case t != nil && t.Kind() == reflect.Map:
				member = t.Elem()
			}
			if p, found := walkMembers(dec, member, at); found {
				return p, true
			}
		}
	case json.Delim('['):
		var item reflect.Type
		if t != nil && t.Kind() == reflect.Slice {
			item = t.Elem()
		}
		for i := 0; dec.More(); i++ {
			if p, found := walkMembers(dec, item, path+"["+strconv.Itoa(i)+"]"); found {
				return p, true
			}
		}
	default:
		return "", false
	}
	_, _ = dec.Token() // the closing delimiter
	return "", false
}

// jsonMember is the field of the struct t that encoding/json fills from the member name: names are compared
// without regard to case.
func jsonMember(t reflect.Type, name string) (reflect.StructField, bool) {
	for i := range t.NumField() {
		f := t.Field(i)
		if tag, _, _ := strings.Cut(f.Tag.Get("json"), ","); tag != "" && tag != "-" && strings.EqualFold(tag, name) {
			return f, true
		}
	}
	return reflect.StructField{}, false
}

// carriesSecret reports whether the body type has a member named secret or ending in _secret: the unknown
// members of such a body are not quoted, because a caller may have put the secret where a name
// belongs. The bodies of sign-in and of a password change (members password, current_password and
// new_password) are not among them: their unknown members are named, never their values (T-790).
func carriesSecret(dst any) bool {
	t := reflect.TypeOf(dst)
	if t == nil || t.Kind() != reflect.Pointer || t.Elem().Kind() != reflect.Struct {
		return false
	}
	st := t.Elem()
	for i := range st.NumField() {
		if name, _, _ := strings.Cut(st.Field(i).Tag.Get("json"), ","); name == "secret" || strings.HasSuffix(name, "_secret") {
			return true
		}
	}
	return false
}

// wrongMember names the member of the body that does not decode into its field, for the errors
// that encoding/json reports without a field name (a malformed date-time, for one). It returns
// "" when no single member is at fault.
func wrongMember(members map[string]json.RawMessage, dst any) string {
	t := reflect.TypeOf(dst)
	if t == nil || t.Kind() != reflect.Pointer || t.Elem().Kind() != reflect.Struct {
		return ""
	}
	st := t.Elem()
	for i := range st.NumField() {
		f := st.Field(i)
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		raw, ok := members[name]
		if !ok || name == "" || name == "-" {
			continue
		}
		if json.Unmarshal(raw, reflect.New(f.Type).Interface()) != nil {
			return name
		}
	}
	return ""
}

// writeRedirect answers 303 See Other with the Location of out and no body.
func writeRedirect(w http.ResponseWriter, out *Redirect) {
	if out == nil || out.Location == "" {
		panic("adminapi: a redirect without a Location")
	}
	w.Header().Set("Location", out.Location)
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusSeeOther)
}

// writeNoContent answers 204 with no body.
func writeNoContent(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		panic(fmt.Sprintf("adminapi: response of type %T cannot be encoded", v))
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write(append(b, '\n'))
}

func runeCount(s string) int { return utf8.RuneCountInString(s) }

func unique[T comparable](items []T) bool {
	seen := map[T]bool{}
	for _, s := range items {
		if seen[s] {
			return false
		}
		seen[s] = true
	}
	return true
}

//nolint:unparam // the bound is the minimum of the document, the same for every use so far
func anyBelow(items []int, min int) bool {
	for _, n := range items {
		if n < min {
			return true
		}
	}
	return false
}

//nolint:unparam // the bound is the maximum of the document, the same for every use so far
func anyAbove(items []int, max int) bool {
	for _, n := range items {
		if n > max {
			return true
		}
	}
	return false
}

// ProblemError is an error response of the API, as the client returns it.
type ProblemError struct {
	Problem Problem
}

func (e *ProblemError) Error() string {
	return string(e.Problem.Code) + ": " + e.Problem.Detail + " (request " + e.Problem.RequestID + ")"
}

// Client calls the administration API. The zero value is not usable: set BaseURL and Key.
type Client struct {
	BaseURL    string               // for example https://127.0.0.1:8081, without a trailing slash
	HTTP       *http.Client         // http.DefaultClient when nil
	Key        func() string        // returns the key for the Authorization header
	OnResponse func(*http.Response) // optional: sees every response before its body is read
	UserAgent  string
	// Timeout bounds the whole of a call that is not streamed, the read of the answer included. Zero is no
	// bound.
	Timeout time.Duration
	// StreamIdle bounds the longest wait for bytes of a streamed call, the status line included, and not its
	// length. Zero is no bound.
	StreamIdle time.Duration
}

// ErrStreamStalled is what a streamed call fails with when the server sent nothing for Client.StreamIdle.
var ErrStreamStalled = errors.New("the stream stalled")

// ErrStreamCut is what the read of a stream fails with when the transfer ends without its end.
var ErrStreamCut = errors.New("the server closed the stream before its end")

// BrokenStreamError is the failure of a read of a stream that the server had accepted: what was read is a part.
type BrokenStreamError struct{ Err error }

func (e *BrokenStreamError) Error() string { return e.Err.Error() }

func (e *BrokenStreamError) Unwrap() error { return e.Err }

const maxResponseBytes = 8 << 20

// bounded is ctx with the bound of a call that is not streamed.
func (c *Client) bounded(ctx context.Context) (context.Context, context.CancelFunc) {
	if c.Timeout <= 0 {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, c.Timeout)
}

func (c *Client) do(ctx context.Context, method, path string, q url.Values, body any, want int, out any, extra map[string]string) error {
	ctx, cancel := c.bounded(ctx)
	defer cancel()
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("adminapi: encode the request: %w", err)
		}
		rd = bytes.NewReader(b)
	}
	u := strings.TrimSuffix(c.BaseURL, "/") + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return fmt.Errorf("adminapi: %w", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	if c.UserAgent != "" {
		req.Header.Set("User-Agent", c.UserAgent)
	}
	if c.Key != nil {
		req.Header.Set("Authorization", "Bearer "+c.Key())
	}
	for k, v := range extra {
		req.Header.Set(k, v)
	}
	hc := c.HTTP
	if hc == nil {
		hc = http.DefaultClient
	}
	resp, err := hc.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err // the URL is not repeated in the message
		}
		return fmt.Errorf("adminapi: the server could not be reached: %w", err)
	}
	defer resp.Body.Close()
	if c.OnResponse != nil {
		c.OnResponse(resp)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return fmt.Errorf("adminapi: read the response: %w", err)
	}
	if resp.StatusCode != want {
		var p Problem
		if json.Unmarshal(raw, &p) != nil || p.Code == "" {
			return unexpectedStatus(resp)
		}
		return &ProblemError{Problem: p}
	}
	if want == http.StatusNoContent {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("adminapi: decode the response: %w", err)
	}
	return nil
}

// unexpectedStatus is the error of an answer that is neither the success of the operation nor a problem. For a redirect
// that the client does not follow it names the address without its query, which may hold a value that is not for a log.
func unexpectedStatus(resp *http.Response) error {
	if resp.StatusCode/100 == 3 {
		if to, err := resp.Location(); err == nil {
			to = &url.URL{Scheme: to.Scheme, Host: to.Host, Path: to.Path}
			return fmt.Errorf("adminapi: the server answered with status %d, a redirect to %s: redirects are not followed, give the final address", resp.StatusCode, to)
		}
	}
	return fmt.Errorf("adminapi: unexpected response with status %d", resp.StatusCode)
}

// GetRaw calls a GET that answers 200 with a JSON object and returns the body as received, without
// decoding it into a type: a copy of what the API says, member for member (the tenant data export
// writes it unchanged). The path is the one of the document with its parameters filled in.
func (c *Client) GetRaw(ctx context.Context, path string, q url.Values) (json.RawMessage, error) {
	var out json.RawMessage
	if err := c.do(ctx, http.MethodGet, path, q, nil, http.StatusOK, &out, nil); err != nil {
		return nil, err
	}
	return out, nil
}

// doRedirect calls a public GET that answers 303 and returns its Location; it does not follow it.
func (c *Client) doRedirect(ctx context.Context, method, path string, q url.Values) (string, error) {
	ctx, cancel := c.bounded(ctx)
	defer cancel()
	u := strings.TrimSuffix(c.BaseURL, "/") + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, u, nil)
	if err != nil {
		return "", fmt.Errorf("adminapi: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	if c.UserAgent != "" {
		req.Header.Set("User-Agent", c.UserAgent)
	}
	hc := http.DefaultClient
	if c.HTTP != nil {
		hc = c.HTTP
	}
	nofollow := *hc
	nofollow.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := nofollow.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err // the URL is not repeated in the message
		}
		return "", fmt.Errorf("adminapi: the server could not be reached: %w", err)
	}
	defer resp.Body.Close()
	if c.OnResponse != nil {
		c.OnResponse(resp)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return "", fmt.Errorf("adminapi: read the response: %w", err)
	}
	if resp.StatusCode != http.StatusSeeOther {
		var p Problem
		if json.Unmarshal(raw, &p) != nil || p.Code == "" {
			return "", unexpectedStatus(resp)
		}
		return "", &ProblemError{Problem: p}
	}
	loc := resp.Header.Get("Location")
	if loc == "" {
		return "", errors.New("adminapi: the redirect has no Location")
	}
	return loc, nil
}

// Stream is the answer of an operation whose success is streamed (application/x-ndjson, and
// text/csv for an operation that has a format parameter; ADR 0064). Write produces the body: it
// is called after the headers are set but before the status is sent, so that an error returned
// before the first byte leaves the connection is answered as a problem; after the first byte the
// transfer is aborted without its terminator (a client that does not see the end of the chunked
// body knows the export is incomplete).
type Stream struct {
	ContentType string // the media type of the body
	Filename    string // the name offered to a download; only [A-Za-z0-9._-] are kept
	Write       func(ctx context.Context, w io.Writer) error
}

const (
	streamBufferBytes = 32 << 10
	streamWriteExtend = 60 * time.Second
	streamMaxDuration = 15 * time.Minute
	streamDefaultName = "export"
)

// streamName keeps the characters of a download name that cannot break the header.
func streamName(name string) string {
	var b strings.Builder
	for _, r := range name {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '_' || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	if b.Len() == 0 {
		return streamDefaultName
	}
	return b.String()
}

// streamWriter buffers the body until streamBufferBytes or a Flush, then sends it, extending the
// write deadline of the connection before each send. The status line goes with the first send.
type streamWriter struct {
	w    http.ResponseWriter
	rc   *http.ResponseController
	buf  bytes.Buffer
	sent bool
	err  error
}

func (s *streamWriter) Write(p []byte) (int, error) {
	if s.err != nil {
		return 0, s.err
	}
	s.buf.Write(p)
	if s.buf.Len() >= streamBufferBytes {
		if err := s.Flush(); err != nil {
			return 0, err
		}
	}
	return len(p), nil
}

// Flush sends what is buffered.
func (s *streamWriter) Flush() error {
	if s.err != nil {
		return s.err
	}
	_ = s.rc.SetWriteDeadline(time.Now().Add(streamWriteExtend)) // not supported: the server's own deadline stays
	if !s.sent {
		s.w.WriteHeader(http.StatusOK)
		s.sent = true
	}
	if _, err := s.w.Write(s.buf.Bytes()); err != nil {
		s.err = err
		return err
	}
	s.buf.Reset()
	if err := s.rc.Flush(); err != nil && !errors.Is(err, http.ErrNotSupported) {
		s.err = err
		return err
	}
	return nil
}

// writeStream answers a streamed operation.
func (h *handler) writeStream(w http.ResponseWriter, r *http.Request, op *Operation, out *Stream) {
	if out == nil || out.Write == nil || out.ContentType == "" {
		panic("adminapi: a streamed answer without a content type and a Write")
	}
	w.Header().Set("Content-Type", out.ContentType)
	w.Header().Set("Content-Disposition", `attachment; filename="`+streamName(out.Filename)+`"`)
	w.Header().Set("Cache-Control", "no-store")
	ctx, cancel := context.WithTimeout(r.Context(), streamMaxDuration)
	defer cancel()
	sw := &streamWriter{w: w, rc: http.NewResponseController(w)}
	// The first page may take longer than what is left of the server's write timeout.
	_ = sw.rc.SetWriteDeadline(time.Now().Add(streamWriteExtend))
	if err := out.Write(ctx, sw); err != nil {
		if !sw.sent {
			w.Header().Del("Content-Disposition")
			h.fail(w, r, op, err)
			return
		}
		panic(http.ErrAbortHandler)
	}
	if err := sw.Flush(); err != nil {
		panic(http.ErrAbortHandler)
	}
}

// StreamBody is the answer of a streamed operation as the client returns it: the caller reads
// Body to its end (a transfer that stops early is an error of the read) and closes it.
type StreamBody struct {
	ContentType string
	Body        io.ReadCloser
}

// doStream calls a GET whose success is streamed. A non-200 answer is decoded as a problem.
func (c *Client) doStream(ctx context.Context, path string, q url.Values, accept string) (*StreamBody, error) {
	return c.stream(ctx, http.MethodGet, path, q, accept, nil)
}

// doPostStream is doStream for a POST with a JSON body.
func (c *Client) doPostStream(ctx context.Context, path string, q url.Values, accept string, body any) (*StreamBody, error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("adminapi: %w", err)
	}
	return c.stream(ctx, http.MethodPost, path, q, accept, raw)
}

func (c *Client) stream(ctx context.Context, method, path string, q url.Values, accept string, body []byte) (*StreamBody, error) {
	u := strings.TrimSuffix(c.BaseURL, "/") + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	var send io.Reader
	if body != nil {
		send = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, send)
	if err != nil {
		return nil, fmt.Errorf("adminapi: %w", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", accept)
	if c.UserAgent != "" {
		req.Header.Set("User-Agent", c.UserAgent)
	}
	if c.Key != nil {
		req.Header.Set("Authorization", "Bearer "+c.Key())
	}
	hc := c.HTTP
	if hc == nil {
		hc = http.DefaultClient
	}
	resp, err := c.doWatched(hc, req)
	if errors.Is(err, ErrStreamStalled) {
		return nil, fmt.Errorf("adminapi: %w", err)
	}
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err // the URL is not repeated in the message
		}
		return nil, fmt.Errorf("adminapi: the server could not be reached: %w", err)
	}
	if c.OnResponse != nil {
		c.OnResponse(resp)
	}
	if resp.StatusCode != http.StatusOK {
		defer resp.Body.Close()
		raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
		if err != nil {
			return nil, fmt.Errorf("adminapi: read the response: %w", err)
		}
		var p Problem
		if json.Unmarshal(raw, &p) != nil || p.Code == "" {
			return nil, unexpectedStatus(resp)
		}
		return nil, &ProblemError{Problem: p}
	}
	return &StreamBody{ContentType: resp.Header.Get("Content-Type"), Body: resp.Body}, nil
}

// doWatched sends the request of a streamed call and watches the body of the answer: a read that fails says so
// with a BrokenStreamError. With a bound on silence, one timer covers the wait for the status line and then each read.
func (c *Client) doWatched(hc *http.Client, req *http.Request) (*http.Response, error) {
	ctx, cancel := context.WithCancel(req.Context())
	b := &watchedBody{idle: c.StreamIdle, cancel: cancel}
	if b.idle > 0 {
		b.timer = time.AfterFunc(b.idle, func() {
			b.stalled.Store(true)
			cancel()
		})
	}
	resp, err := hc.Do(req.WithContext(ctx))
	b.stop()
	if err != nil {
		cancel()
		if b.stalled.Load() {
			return nil, stalledError{b.idle}
		}
		return nil, err
	}
	b.body, resp.Body = resp.Body, b
	return resp, nil
}

// watchedBody runs the timer while a read waits, and only then: a caller that takes long over what it read, a
// slow disk or a full pipe, is not a silent server.
type watchedBody struct {
	body    io.ReadCloser
	idle    time.Duration
	timer   *time.Timer // nil without a bound on silence
	cancel  context.CancelFunc
	stalled atomic.Bool
}

func (b *watchedBody) Read(p []byte) (int, error) {
	if b.timer != nil {
		b.timer.Reset(b.idle)
	}
	n, err := b.body.Read(p)
	b.stop()
	switch {
	case err == nil || err == io.EOF: //nolint:errorlint // the end of a body is io.EOF itself
		return n, err
	case b.stalled.Load():
		return n, &BrokenStreamError{stalledError{b.idle}}
	// HTTP/1.1 says that a transfer lacks its end with the first, HTTP/2 with a reset of the stream, whose
	// error has a type that is not exported.
	case errors.Is(err, io.ErrUnexpectedEOF) || strings.HasPrefix(err.Error(), "stream error: "):
		return n, &BrokenStreamError{ErrStreamCut}
	}
	return n, &BrokenStreamError{err}
}

func (b *watchedBody) stop() {
	if b.timer != nil {
		b.timer.Stop()
	}
}

func (b *watchedBody) Close() error {
	b.stop()
	err := b.body.Close()
	b.cancel()
	return err
}

// stalledError says for how long the server sent nothing.
type stalledError struct{ idle time.Duration }

func (e stalledError) Error() string { return "the server sent nothing for " + e.idle.String() }

func (e stalledError) Is(target error) bool { return target == ErrStreamStalled }
