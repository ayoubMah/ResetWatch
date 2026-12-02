// Package browser opens a provider page in the user's default browser.
package browser

import (
	"context"
	"errors"
	"fmt"
	"net/url"
)

func Open(ctx context.Context, target string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	u, err := url.Parse(target)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
		return errors.New("the browser destination must be an HTTPS URL")
	}
	if err := open(ctx, target); err != nil {
		return fmt.Errorf("could not open the default browser: %w", err)
	}
	return nil
}
