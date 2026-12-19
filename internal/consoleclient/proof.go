package consoleclient

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
)

const requestDomain = "zm.console.request.v1\x00"
const responseDomain = "zm.console.response.v1\x00"

func proofFor(token, domain, nonce string, data []byte) []byte {
	mac := hmac.New(sha256.New, []byte(token))
	mac.Write([]byte(domain))
	mac.Write([]byte(nonce))
	mac.Write([]byte{0})
	mac.Write(data)
	return mac.Sum(nil)
}
func RequestProof(token, nonce, command string) string {
	return hex.EncodeToString(proofFor(token, requestDomain, nonce, []byte(command)))
}
func ResponseProof(token, nonce string, body []byte) string {
	return hex.EncodeToString(proofFor(token, responseDomain, nonce, body))
}
func decodedLowerHex(s string, size int) ([]byte, bool) {
	if len(s) != size*2 {
		return nil, false
	}
	b, err := hex.DecodeString(s)
	return b, err == nil && hex.EncodeToString(b) == s
}
func VerifyRequestProof(token, nonce, command, proof string) bool {
	_, nonceOK := decodedLowerHex(nonce, 16)
	tag, tagOK := decodedLowerHex(proof, sha256.Size)
	return nonceOK && tagOK && hmac.Equal(tag, proofFor(token, requestDomain, nonce, []byte(command)))
}
func VerifyResponseProof(token, nonce string, body []byte, proof string) bool {
	_, nonceOK := decodedLowerHex(nonce, 16)
	tag, tagOK := decodedLowerHex(proof, sha256.Size)
	return nonceOK && tagOK && hmac.Equal(tag, proofFor(token, responseDomain, nonce, body))
}
