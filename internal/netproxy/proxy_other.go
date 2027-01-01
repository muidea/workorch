//go:build !windows

package netproxy

import (
	"context"
	"net/url"
)

func detectWindowsProxyForRequest(_ context.Context, _ *url.URL, _ string) (*url.URL, string, error) {
	return nil, "direct", nil
}
