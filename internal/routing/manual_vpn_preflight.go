package routing

import (
	"context"
	"fmt"
)

var manualVPNResolve = func(ctx context.Context, c Config) error {
	_, err := resolvedOwnEndpoints(c, ctx)
	return err
}

func prepareManualVPNEnable(ctx context.Context, previous Config) (Config, error) {
	if err := ctx.Err(); err != nil {
		return previous, err
	}
	next := previous
	next.VPN.Enabled = true
	next.Mixomo.Enabled = false
	if err := manualVPNResolve(ctx, next); err != nil {
		if ctx.Err() != nil {
			return previous, ctx.Err()
		}
		return previous, fmt.Errorf("VPN не включён: DNS не подтвердил адреса серверов. Настройки маршрутов и работающие компоненты не изменены.")
	}
	return next, ctx.Err()
}
