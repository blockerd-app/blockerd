//go:build windows

package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/eventlog"
	"golang.org/x/sys/windows/svc/mgr"
)

const windowsServiceName = "blockerd"

// platformMain handles `blockerd service install|uninstall|start|stop` and, when
// launched by the Service Control Manager (no subcommand, non-interactive session),
// runs blockerd as a Windows Service. It returns true once it has fully handled the
// process's lifecycle, so main() should not fall through to the normal foreground run.
func platformMain() bool {
	if len(os.Args) >= 3 && os.Args[1] == "service" {
		if err := runServiceCommand(os.Args[2]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return true
	}

	interactive, err := svc.IsAnInteractiveSession()
	if err != nil || interactive {
		return false
	}
	runWindowsService()
	return true
}

func runServiceCommand(cmd string) error {
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("resolve executable path: %w", err)
	}
	switch cmd {
	case "install":
		return installService(exe)
	case "uninstall":
		return uninstallService()
	case "start":
		return startService()
	case "stop":
		return controlService(svc.Stop)
	default:
		return fmt.Errorf("unknown service subcommand %q (want install, uninstall, start or stop)", cmd)
	}
}

func installService(exe string) error {
	m, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("connect to service manager: %w", err)
	}
	defer m.Disconnect()

	if s, err := m.OpenService(windowsServiceName); err == nil {
		s.Close()
		return fmt.Errorf("service %q already installed", windowsServiceName)
	}

	configPath := filepath.Join(os.Getenv("ProgramData"), "BlockerD", "config.json")
	args := []string{"-config", configPath}

	s, err := m.CreateService(windowsServiceName, exe, mgr.Config{
		DisplayName: "BlockerD DNS Filter",
		Description: "BlockerD DNS filtering and ad-blocking service",
		StartType:   mgr.StartAutomatic,
	}, args...)
	if err != nil {
		return fmt.Errorf("create service: %w", err)
	}
	defer s.Close()

	if err := eventlog.InstallAsEventCreate(windowsServiceName, eventlog.Error|eventlog.Warning|eventlog.Info); err != nil {
		// Non-fatal: the service still works without a registered event source,
		// it just logs under a generic source name instead.
		fmt.Fprintf(os.Stderr, "warning: register event log source: %v\n", err)
	}
	return nil
}

func uninstallService() error {
	m, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("connect to service manager: %w", err)
	}
	defer m.Disconnect()

	s, err := m.OpenService(windowsServiceName)
	if err != nil {
		return fmt.Errorf("open service: %w", err)
	}
	defer s.Close()

	if err := s.Delete(); err != nil {
		return fmt.Errorf("delete service: %w", err)
	}
	_ = eventlog.Remove(windowsServiceName)
	return nil
}

func startService() error {
	m, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("connect to service manager: %w", err)
	}
	defer m.Disconnect()

	s, err := m.OpenService(windowsServiceName)
	if err != nil {
		return fmt.Errorf("open service: %w", err)
	}
	defer s.Close()
	return s.Start()
}

func controlService(c svc.Cmd) error {
	m, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("connect to service manager: %w", err)
	}
	defer m.Disconnect()

	s, err := m.OpenService(windowsServiceName)
	if err != nil {
		return fmt.Errorf("open service: %w", err)
	}
	defer s.Close()
	_, err = s.Control(c)
	return err
}

type windowsService struct{}

func (windowsService) Execute(args []string, r <-chan svc.ChangeRequest, s chan<- svc.Status) (bool, uint32) {
	ctx, stop := context.WithCancel(context.Background())
	defer stop()

	go runServer(ctx, stop)

	s <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}
	for {
		select {
		case req := <-r:
			switch req.Cmd {
			case svc.Interrogate:
				s <- req.CurrentStatus
			case svc.Stop, svc.Shutdown:
				s <- svc.Status{State: svc.StopPending}
				stop()
				s <- svc.Status{State: svc.Stopped}
				return false, 0
			}
		case <-ctx.Done():
			s <- svc.Status{State: svc.Stopped}
			return false, 0
		}
	}
}

func runWindowsService() {
	logDir := filepath.Join(os.Getenv("ProgramData"), "BlockerD")
	_ = os.MkdirAll(logDir, 0o755)
	if f, err := os.OpenFile(filepath.Join(logDir, "blockerd.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644); err == nil {
		defer f.Close()
		log.SetOutput(f)
		os.Stderr = f
		os.Stdout = f
	}
	lg, err := eventlog.Open(windowsServiceName)
	if err == nil {
		defer lg.Close()
	}
	if err := svc.Run(windowsServiceName, windowsService{}); err != nil {
		log.Printf("windows service failed: %v", err)
		if lg != nil {
			_ = lg.Error(1, fmt.Sprintf("service failed: %v", err))
		}
	}
}
