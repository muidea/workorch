package workorch

import (
	"context"
	"fmt"
	"os"
	"time"

	frameworkapplication "github.com/muidea/magicCommon/framework/application"
	frameworkservice "github.com/muidea/magicCommon/framework/service"
	"github.com/muidea/workorch/internal/pkg/workorchport"
	projectioncontract "github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
	backend "github.com/muidea/workorch/internal/services/workorch/biz/backends"
	"github.com/muidea/workorch/internal/services/workorch/biz/session"
	"github.com/muidea/workorch/internal/services/workorch/service/cli"
)

func NewService(programName string, args StartupArgs) (frameworkservice.LifecycleService, error) {
	switch args.Mode {
	case ModeRemote:
		return &remoteService{programName: programName, args: args}, nil
	case ModeServer:
		return &serverService{
			framework: frameworkRuntime{
				configDir: ResolveConfigDir(args.ConfigDir),
			},
		}, nil
	case ModeInteractive:
		return &interactiveService{
			programName: programName,
			args:        args,
			framework: frameworkRuntime{
				configDir: ResolveConfigDir(args.ConfigDir),
			},
		}, nil
	default:
		return nil, fmt.Errorf("unsupported workorch mode: %s", args.Mode)
	}
}

type remoteService struct {
	programName string
	args        StartupArgs
	be          workorchport.Backend
}

func (s *remoteService) Startup(context.Context) error {
	ConfigureDirectory(s.args.ConfigDir)
	if remoteCommandRequiresFullEventStream(s.args.CobraArgs) {
		s.be = backend.NewRemote(s.args.Remote)
	} else {
		s.be = backend.NewRemoteProjectionEvents(s.args.Remote)
	}
	return nil
}

func (s *remoteService) Run(context.Context) error {
	return withArgs(s.programName, s.args.CobraArgs, func() error {
		defaultWS := resolveDefaultWorkspace(context.Background(), s.be, s.args.CobraArgs)
		return cli.ExecuteWithBackend(s.be, defaultWS)
	})
}

func (s *remoteService) Shutdown(context.Context) error {
	return nil
}

func remoteCommandRequiresFullEventStream(args []string) bool {
	for idx := 0; idx < len(args); idx++ {
		arg := args[idx]
		switch arg {
		case "--remote", "--config", "--config-dir", "-config-dir":
			idx++
			continue
		case "":
			continue
		}
		return arg == "agent"
	}
	return false
}

type serverService struct {
	framework frameworkRuntime
}

func (s *serverService) Startup(ctx context.Context) error {
	return s.framework.Startup(ctx)
}

func (s *serverService) Run(ctx context.Context) error {
	if err := s.framework.Run(ctx); err != nil {
		return err
	}
	return s.framework.waitServer(ctx)
}

func (s *serverService) Shutdown(ctx context.Context) error {
	return s.framework.Shutdown(ctx)
}

type interactiveService struct {
	programName    string
	args           StartupArgs
	framework      frameworkRuntime
	be             workorchport.Backend
	closeBackend   func(context.Context) error
	restoreLogging func()
}

func (s *interactiveService) Startup(ctx context.Context) error {
	s.restoreLogging = installInteractiveLogging(s.framework.configDir)
	if err := s.framework.Startup(ctx); err != nil {
		s.closeLogging()
		return err
	}
	return nil
}

func (s *interactiveService) Run(ctx context.Context) error {
	if err := s.framework.Run(ctx); err != nil {
		return err
	}
	commandHub := frameworkapplication.Get().EventHub()
	if commandHub == nil {
		return fmt.Errorf("framework event hub is unavailable")
	}
	be := backend.NewEventHub(commandHub)
	s.be = be
	s.closeBackend = func(context.Context) error { return nil }
	defaultWS := resolveDefaultWorkspace(context.Background(), be, s.args.CobraArgs)
	return withArgs(s.programName, s.args.CobraArgs, func() error {
		return cli.ExecuteWithBackend(be, defaultWS)
	})
}

func (s *interactiveService) Shutdown(ctx context.Context) error {
	if s.closeBackend != nil {
		if err := s.closeBackend(ctx); err != nil {
			return err
		}
		s.closeBackend = nil
		s.be = nil
	}
	notice := time.AfterFunc(time.Second, func() {
		fmt.Fprintln(os.Stderr, "workorch: shutting down background services...")
	})
	defer notice.Stop()
	if err := s.framework.Shutdown(ctx); err != nil {
		notice.Stop()
		fmt.Fprintf(os.Stderr, "workorch: shutdown incomplete (%v); retrying...\n", err)
		return err
	}
	notice.Stop()
	s.closeLogging()
	return nil
}

func (s *interactiveService) closeLogging() {
	if s.restoreLogging == nil {
		return
	}
	s.restoreLogging()
	s.restoreLogging = nil
}

func resolveDefaultWorkspace(ctx context.Context, be workorchport.Backend, args []string) projectioncontract.Workspace {
	workingDir, _ := os.Getwd()
	return session.ResolveDefaultWorkspace(ctx, be, workingDir, session.ExtractCLIConfigPath(args))
}
