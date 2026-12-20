package configcore

import (
	"context"
	"strings"

	"github.com/muidea/workorch/internal/pkg/workorchconfig"
)

// source: configuration_service.go

// Package configcore exposes app-facing service configuration DTOs and
// update helpers over the process configuration store.

// source: context_loader.go

type loaderContextKey struct{}

func ContextWithLoader(ctx context.Context, loader func() (workorchconfig.Config, error)) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	if loader == nil {
		return ctx
	}
	return context.WithValue(ctx, loaderContextKey{}, loader)
}

func LoaderFromContext(ctx context.Context) func() (workorchconfig.Config, error) {
	if ctx == nil {
		return nil
	}
	loader, _ := ctx.Value(loaderContextKey{}).(func() (workorchconfig.Config, error))
	return loader
}

func LoadFromContext(ctx context.Context) (workorchconfig.Config, error) {
	loader := LoaderFromContext(ctx)
	if loader == nil {
		return workorchconfig.Config{}, nil
	}
	return loader()
}

// source: pointer_helpers.go

func boolPtr(value bool) *bool {
	return &value
}

func isEnabled(value *bool) bool {
	return value != nil && *value
}

func cloneBoolPtr(source *bool) *bool {
	if source == nil {
		return nil
	}
	value := *source
	return &value
}

// source: string_helpers.go

func normalizedProviderOperations(values []string) []string {
	ret := make([]string, 0, len(values))
	seen := map[string]bool{}
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		ret = append(ret, value)
	}
	return ret
}

// source: types.go

// Package configcore contains app-facing WorkOrch configuration DTOs and pure
// configuration projection/update helpers.
