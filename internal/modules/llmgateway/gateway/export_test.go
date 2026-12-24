package gateway

// SeeState gives a test the state of each request as it ends, before what protection restored is recorded.
func SeeState(h *Handler, see func(state any)) { h.ended = func(st *reqState) { see(st) } }
