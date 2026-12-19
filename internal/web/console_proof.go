package web

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/zapretmanager/zmwin/internal/consoleclient"
)

// This endpoint deliberately does not accept a browser cookie. Prove the
// client knows the protected local key without transmitting that key, and
// authenticate the exact response bytes to the client before it trusts them.
func serveConsoleAccess(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || r.Header.Get("X-ZM") != "1" {
		writeJSON(w, http.StatusMethodNotAllowed, M{"error": "POST + X-ZM"})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1024)
	data, err := io.ReadAll(r.Body)
	args := Args{}
	if err != nil || json.Unmarshal(data, &args) != nil || len(args) != 1 {
		writeJSON(w, http.StatusBadRequest, M{"error": "неверная команда консоли"})
		return
	}
	command, ok := args["command"].(string)
	nonce, proof := r.Header.Get("X-ZM-Console-Nonce"), r.Header.Get("X-ZM-Console-Proof")
	token, tokenOK := StoredToken()
	if !ok || !tokenOK || !consoleclient.VerifyRequestProof(token, nonce, command, proof) {
		writeJSON(w, http.StatusUnauthorized, M{"error": "нет доступа"})
		return
	}
	result, err := safeCall(r.Context(), routes["console_access_query"], args)
	if err != nil {
		result = M{"error": err.Error()}
	}
	response, err := json.Marshal(result)
	if err != nil {
		response = []byte("{\"error\":\"не удалось подготовить ответ\"}")
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-ZM-Console-Proof", consoleclient.ResponseProof(token, nonce, response))
	_, _ = w.Write(response)
}
