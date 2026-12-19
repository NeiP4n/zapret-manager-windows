package cli

import (
	"context"
	"github.com/zapretmanager/zmwin/internal/consoleclient"
	"io"
	"net/http"
	"os"
)

func QueryConsole(command string, out io.Writer) error {
	return consoleclient.QueryConsole(command, out)
}
func queryConsole(ctx context.Context, client *http.Client, base, token, command string, out io.Writer) error {
	return consoleclient.Query(ctx, client, base, token, command, out)
}
func BindStdin() { rebindInput(os.Stdin) }
