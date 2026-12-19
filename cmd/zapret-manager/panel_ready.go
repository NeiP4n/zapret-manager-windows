package main

import (
	"context"
	"fmt"
	"net/http"
	"time"
)

// waitPanelReady checks an actual OK response, with both requests and
// polling bounded by the caller's context.
func waitPanelReady(ctx context.Context, client *http.Client, url string, interval time.Duration) error {
	var lastErr error
	for ctx.Err() == nil {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return err
		}
		resp, err := client.Do(req)
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK && ctx.Err() == nil {
				return nil
			}
			err = fmt.Errorf("HTTP %d", resp.StatusCode)
		}
		lastErr = err
		select {
		case <-ctx.Done():
		case <-time.After(interval):
		}
	}
	return fmt.Errorf("ожидание готовности: %w (последний результат: %v)", ctx.Err(), lastErr)
}
