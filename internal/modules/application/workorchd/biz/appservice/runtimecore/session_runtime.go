package runtimecore

import (
	"context"
	"errors"
	"fmt"
	"strings"

	magicevent "github.com/muidea/magicCommon/event"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/bootstrap"
	eventstreamevents "github.com/muidea/workorch/internal/modules/blocks/eventstream/pkg/events"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchconfig"
	"github.com/muidea/workorch/internal/pkg/workorchrepo"
)

// source: session_factories.go

func NewSessionWithBackend(
	backend string,
	dataRoot string,
	runtimeFactory ManagedRuntimeFactory,
	bootstrapFactory func() *bootstrap.Runtime,
) (*Session, error) {
	bootstrapRuntime, err := BuildBootstrapRuntime(bootstrapFactory)
	if err != nil {
		return nil, err
	}
	session := NewSession(bootstrapRuntime, runtimeFactory)
	session.SetRepositoryConfig(backend, dataRoot)
	return session, nil
}

// source: session_eventhub_factory.go

func NewSessionWithBackendAndCommandHub(
	backend string,
	dataRoot string,
	commandHub magicevent.Hub,
	runtimeFactory ManagedRuntimeFactory,
	bootstrapFactory func(magicevent.Hub) *bootstrap.Runtime,
) (*Session, error) {
	bootstrapRuntime, err := BuildBootstrapRuntime(func() *bootstrap.Runtime {
		return bootstrapFactory(commandHub)
	})
	if err != nil {
		return nil, err
	}
	session := NewSession(bootstrapRuntime, runtimeFactory)
	session.SetRepositoryConfig(backend, dataRoot)
	return session, nil
}

// source: session_env_factory.go

func NewSessionFromEnv(
	loadConfig func() (workorchconfig.Config, error),
	runtimeFactory ManagedRuntimeFactory,
	bootstrapFactory func(workorchconfig.Config) *bootstrap.Runtime,
) (*Session, error) {
	if loadConfig == nil {
		return nil, common.ErrInvalidArgument
	}
	cfg, err := loadConfig()
	if err != nil {
		return nil, err
	}
	bootstrapRuntime, err := BuildBootstrapRuntime(func() *bootstrap.Runtime {
		return bootstrapFactory(cfg)
	})
	if err != nil {
		return nil, err
	}
	session := NewSession(bootstrapRuntime, runtimeFactory)
	session.SetRepositoryConfig(cfg.Repository.Backend, cfg.Repository.DataDir)
	return session, nil
}

// source: session_bootstrap.go

func BuildBootstrapRuntime(factory func() *bootstrap.Runtime) (runtime *bootstrap.Runtime, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			message := fmt.Sprint(recovered)
			if strings.HasPrefix(message, "unsupported repository backend: ") {
				err = fmt.Errorf("%w: %s", common.ErrInvalidArgument, message)
				runtime = nil
				return
			}
			panic(recovered)
		}
	}()
	return factory(), nil
}

func newManagedRuntimeFromBootstrap(runtime *bootstrap.Runtime, factory ManagedRuntimeFactory) *ManagedRuntime {
	if runtime == nil {
		return nil
	}
	return newManagedRuntimeFromExports(runtime.Exports(), factory)
}

func newManagedRuntimeFromExports(exports bootstrap.Exports, factory ManagedRuntimeFactory) *ManagedRuntime {
	if factory == nil || !HasRuntimeExports(exports) {
		return nil
	}
	return factory(exports.Infrastructure.CommandHub)
}

// source: session.go

type ManagedRuntimeFactory func(magicevent.Hub) *ManagedRuntime

type Session struct {
	Bootstrap         *bootstrap.Runtime
	Runtime           *ManagedRuntime
	exports           bootstrap.Exports
	borrowed          bool
	repositoryBackend string
	repositoryDataDir string
	runtimeFactory    ManagedRuntimeFactory
}

func NewSession(bootstrapRuntime *bootstrap.Runtime, runtimeFactory ManagedRuntimeFactory) *Session {
	if bootstrapRuntime == nil {
		return &Session{runtimeFactory: runtimeFactory}
	}
	return &Session{
		Bootstrap:      bootstrapRuntime,
		Runtime:        newManagedRuntimeFromBootstrap(bootstrapRuntime, runtimeFactory),
		runtimeFactory: runtimeFactory,
	}
}

func NewSessionFromExports(exports bootstrap.Exports, runtimeFactory ManagedRuntimeFactory) (*Session, error) {
	if err := ValidateRuntimeExports(exports); err != nil {
		return nil, err
	}
	return &Session{
		Runtime:        newManagedRuntimeFromExports(exports, runtimeFactory),
		exports:        exports,
		borrowed:       true,
		runtimeFactory: runtimeFactory,
	}, nil
}

// source: session_helpers.go

func ResolveRepositoryConfig(backend string, dataRoot string) workorchconfig.RepositoryConfig {
	ret := workorchconfig.RepositoryConfig{
		Backend: strings.TrimSpace(backend),
	}
	if ret.Backend == "" {
		ret.Backend = "memory"
	}
	ret.DataDir = workorchrepo.ResolveRepositoryDataRoot(ret.Backend, strings.TrimSpace(dataRoot))
	return ret
}

type commandHubContextKey struct{}

func ContextWithCommandHub(ctx context.Context, commandHub magicevent.Hub) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	if commandHub == nil {
		return ctx
	}
	return context.WithValue(ctx, commandHubContextKey{}, commandHub)
}

func CommandHubFromContext(ctx context.Context) magicevent.Hub {
	if ctx == nil {
		return nil
	}
	commandHub, _ := ctx.Value(commandHubContextKey{}).(magicevent.Hub)
	return commandHub
}

// source: managed.go

type ManagedRuntime struct {
	collector *eventCollector
}

func NewManagedRuntime(commandHub magicevent.Hub) *ManagedRuntime {
	if commandHub == nil {
		return nil
	}
	return &ManagedRuntime{
		collector: newEventCollector(commandHub),
	}
}

func (r *ManagedRuntime) PublishedEventRecords() []eventstreamevents.EventRecordData {
	if r == nil {
		return nil
	}
	return publishedEventRecordsFromCollector(r.collector)
}

func (r *ManagedRuntime) Close() {
	if r == nil {
		return
	}
	if r.collector != nil {
		r.collector.Close()
		r.collector = nil
	}
}

func publishedEventRecordsFromCollector(collector *eventCollector) []eventstreamevents.EventRecordData {
	if collector == nil {
		return nil
	}
	return collector.PublishedEventRecords()
}

// source: session_lifecycle.go

func (s *Session) Borrow() *Session {
	if s == nil {
		return &Session{borrowed: true}
	}
	if s.Bootstrap == nil {
		return &Session{
			Runtime:           newManagedRuntimeFromExports(s.exports, s.runtimeFactory),
			exports:           s.exports,
			borrowed:          true,
			repositoryBackend: s.repositoryBackend,
			repositoryDataDir: s.repositoryDataDir,
			runtimeFactory:    s.runtimeFactory,
		}
	}
	return &Session{
		Bootstrap:         s.Bootstrap,
		Runtime:           newManagedRuntimeFromBootstrap(s.Bootstrap, s.runtimeFactory),
		borrowed:          true,
		repositoryBackend: s.repositoryBackend,
		repositoryDataDir: s.repositoryDataDir,
		runtimeFactory:    s.runtimeFactory,
	}
}

func (s *Session) Close(ctx context.Context) error {
	if s == nil {
		return nil
	}
	// Collector unsubscribes while hub is still live, before module Stop/hub Terminate.
	if s.Runtime != nil {
		s.Runtime.Close()
		s.Runtime = nil
	}
	if s.Bootstrap == nil {
		if s.borrowed {
			s.exports = bootstrap.Exports{}
		}
		return nil
	}
	if s.borrowed {
		s.Bootstrap = nil
		return nil
	}
	// Bootstrap.Shutdown: hub Terminate (testkit stops modules first → cancel workers)
	// then DrainBackground. Do not drain background before module Stop.
	err := s.Bootstrap.Shutdown(ctx)
	s.Bootstrap = nil
	return err
}

func (s *Session) CloseOnReturn(ctx context.Context, errp *error) {
	if errp == nil {
		return
	}
	*errp = errors.Join(*errp, s.Close(ctx))
}

// source: session_exports.go

func (s *Session) Exports() (bootstrap.Exports, error) {
	if s == nil {
		return bootstrap.Exports{}, common.ErrInvalidArgument
	}
	if s.Bootstrap == nil {
		if !HasRuntimeExports(s.exports) {
			return bootstrap.Exports{}, common.ErrInvalidArgument
		}
		return s.exports, nil
	}
	return s.Bootstrap.Exports(), nil
}

func (s *Session) RequiredCommandHub() (magicevent.Hub, error) {
	exports, err := s.Exports()
	if err != nil {
		return nil, err
	}
	if exports.Infrastructure.CommandHub == nil {
		return nil, common.ErrInvalidArgument
	}
	return exports.Infrastructure.CommandHub, nil
}

func (s *Session) ConfigLoader() func() (workorchconfig.Config, error) {
	exports, err := s.Exports()
	if err != nil {
		return nil
	}
	if exports.Infrastructure.LoadConfig != nil {
		return exports.Infrastructure.LoadConfig
	}
	return func() (workorchconfig.Config, error) {
		return workorchconfig.Config{}, nil
	}
}

func (s *Session) SetRepositoryConfig(backend string, dataRoot string) {
	if s == nil {
		return
	}
	cfg := ResolveRepositoryConfig(backend, dataRoot)
	s.repositoryBackend = cfg.Backend
	s.repositoryDataDir = cfg.DataDir
}

func (s *Session) RepositoryBackend() string {
	if s == nil {
		return ""
	}
	return s.repositoryBackend
}

func (s *Session) RepositoryDataDir() string {
	if s == nil {
		return ""
	}
	return s.repositoryDataDir
}

func HasRuntimeExports(exports bootstrap.Exports) bool {
	return ValidateRuntimeExports(exports) == nil
}

func ValidateRuntimeExports(exports bootstrap.Exports) error {
	required := []struct {
		name  string
		value any
	}{
		{"Infrastructure.CommandHub", exports.Infrastructure.CommandHub},
	}
	for _, item := range required {
		if item.value == nil {
			return fmt.Errorf("%w: missing runtime export %s", common.ErrInvalidArgument, item.name)
		}
	}
	return nil
}
