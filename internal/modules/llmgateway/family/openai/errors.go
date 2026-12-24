package openai

import (
	"encoding/json"
	"net/http"

	"github.com/pandokos/pandokos/internal/modules/llmgateway/family"
)

type errorBody struct {
	Error struct {
		Message string  `json:"message"`
		Type    string  `json:"type"`
		Param   *string `json:"param"`
		Code    string  `json:"code"`
	} `json:"error"`
}

// WriteError writes a Pandokos error in the OpenAI error shape. It sets Content-Type,
// X-Pandokos-Error and the status of the code. The request ID header is set by the gateway.
func WriteError(w http.ResponseWriter, code family.ErrorCode) { writeError(w, code, code.Message()) }

func writeError(w http.ResponseWriter, code family.ErrorCode, message string) {
	var b errorBody
	b.Error.Message = message
	b.Error.Type = "pandokos_error"
	b.Error.Code = string(code)
	body, err := json.Marshal(b)
	if err != nil { // cannot happen: the body holds constants
		body = []byte(`{"error":{"message":"Pandokos: internal error.","type":"pandokos_error","param":null,"code":"internal"}}`)
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set(family.HeaderError, string(code))
	if after := code.RetryAfter(); after != "" {
		w.Header().Set("Retry-After", after)
	}
	w.WriteHeader(code.Status())
	_, _ = w.Write(body)
}
