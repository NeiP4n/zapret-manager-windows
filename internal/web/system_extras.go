package web

import (
	"context"
	"github.com/zapretmanager/zmwin/internal/app"
	"github.com/zapretmanager/zmwin/internal/osx"
)

func registerSystemExtras() {
	registerCustomFont()
	reg("data_folder", func(ctx context.Context, a Args) (any, error) { return M{"path": app.Base}, nil })
	reg("open_data_folder", func(ctx context.Context, a Args) (any, error) { return M{"path": app.Base}, osx.OpenDataFolder() })
	reg("security_status", func(ctx context.Context, a Args) (any, error) { return osx.ReadSecurityInfo(), nil })
}
