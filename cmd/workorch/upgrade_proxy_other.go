//go:build !windows

package main

import (
	"context"
	"net/http"
	"net/url"
)

func detectWindowsProxyFunc(_ context.Context, _ string) func(*http.Request) (*url.URL, error) {
	return nil
}
