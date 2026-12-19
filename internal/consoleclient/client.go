package consoleclient

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/zapretmanager/zmwin/internal/app"
)

// QueryConsole talks only to the loopback host using the existing locally
// protected credential. Do not initialize a credential, follow redirects, or
// send the request through an environment-configured proxy.
func QueryConsole(command string, out io.Writer) error {
	switch command {
	case "status", "components", "jobs":
	default:
		return errors.New("неизвестная команда консоли")
	}
	token := strings.TrimSpace(app.ReadText(app.P("state", "token")))
	ok := len(token) >= 32
	if !ok {
		return errors.New("нет доступа к запущенной панели: откройте Zapret Manager и используйте терминал от имени администратора")
	}
	client := &http.Client{
		Timeout:       5 * time.Second,
		Transport:     &http.Transport{DisableKeepAlives: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	return Query(context.Background(), client, fmt.Sprintf("http://127.0.0.1:%d", app.S().Port), token, command, out)
}

// Query performs the protocol request with the caller-supplied transport.
func Query(ctx context.Context, client *http.Client, base, token, command string, out io.Writer) error {
	body, err := json.Marshal(map[string]string{"command": command})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/api/console_access_query", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("X-ZM", "1")
	req.Header.Set("Content-Type", "application/json")
	var randomNonce [16]byte
	if _, err := rand.Read(randomNonce[:]); err != nil {
		return errors.New("не удалось создать одноразовый идентификатор запроса")
	}
	nonce := hex.EncodeToString(randomNonce[:])
	req.Header.Set("X-ZM-Console-Nonce", nonce)
	req.Header.Set("X-ZM-Console-Proof", RequestProof(token, nonce, command))
	resp, err := client.Do(req)
	if err != nil {
		return errors.New("локальная панель не отвечает; откройте Zapret Manager")
	}
	defer resp.Body.Close()
	const maxResponse = 64 << 10
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil || len(raw) > maxResponse || !VerifyResponseProof(token, nonce, raw, resp.Header.Get("X-ZM-Console-Proof")) {
		return errors.New("ответ локальной панели не подтверждён; требуется совместимая версия Zapret Manager")
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return errors.New("доступ к локальной панели отклонён")
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("локальная панель не поддерживает команду (HTTP %d)", resp.StatusCode)
	}
	var reply map[string]any
	if err = json.Unmarshal(raw, &reply); err != nil || reply == nil {
		return errors.New("не удалось прочитать ответ локальной панели")
	}
	if msg, ok := reply["error"].(string); ok {
		return errors.New(msg)
	}
	if reply["schema_version"] != float64(1) {
		return errors.New("неизвестная версия ответа локальной панели")
	}
	return json.NewEncoder(out).Encode(reply)
}
