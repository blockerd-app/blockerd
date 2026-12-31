package main

import (
	"context"

	"app/backend"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func init() {
	// Registering the "state" event's data type lets the binding generator
	// emit a typed TS signature for Events.On("state", ...).
	application.RegisterEvent[backend.State]("state")
}

// App is the Wails-bound shell around backend.Model. Every method here is a
// thin pass-through so the frontend can call it directly (via the generated
// bindings); all real logic lives in backend, which has no Wails/UI
// dependency.
type App struct {
	model *backend.Model
}

func NewApp() *App {
	return &App{}
}

// ServiceStartup is called once by the Wails v3 runtime when the service is
// registered, before the window is shown (mirrors the old v2 OnStartup hook).
func (a *App) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	a.model = backend.NewModel(newFileStore(), func(s backend.State) {
		application.Get().Event.Emit("state", s)
	})
	a.model.Start(ctx)
	return nil
}

// GetState returns the current snapshot (for the frontend's initial render;
// subsequent updates arrive via the "state" event).
func (a *App) GetState() backend.State {
	return a.model.Snapshot()
}

func (a *App) Refresh() {
	a.model.Refresh(context.Background())
}

func (a *App) Select(id string) {
	a.model.Select(context.Background(), id)
}

func (a *App) AddServer(url, token string) {
	a.model.AddServer(context.Background(), url, token)
}

func (a *App) AddManualServer(host, port, token string) bool {
	return a.model.AddManualServer(context.Background(), host, port, token)
}

func (a *App) UseDiscoveredServer(f backend.FoundServer) {
	a.model.UseDiscoveredServer(context.Background(), f)
}

func (a *App) Forget(id string) {
	a.model.Forget(context.Background(), id)
}

func (a *App) SetToken(token string) {
	a.model.SetToken(context.Background(), token)
}

func (a *App) ScanNetwork() {
	a.model.ScanNetwork()
}

func (a *App) SetBlocking(on bool, pauseSeconds int) {
	a.model.SetBlocking(context.Background(), on, pauseSeconds)
}

func (a *App) Pause(seconds int) {
	a.model.Pause(context.Background(), seconds)
}

func (a *App) AddRule(domain, kind string) {
	a.model.AddRule(context.Background(), domain, kind)
}

func (a *App) RemoveRule(id int) {
	a.model.RemoveRule(context.Background(), id)
}

func (a *App) FlushCache() string {
	if err := a.model.FlushCache(context.Background()); err != nil {
		return err.Error()
	}
	return ""
}

func (a *App) SetDNS(on, takeover bool) {
	a.model.SetDNS(context.Background(), on, takeover)
}

func (a *App) ConfirmPF() {
	a.model.ConfirmPF(context.Background())
}

func (a *App) SetNetwork(pf, sysdns bool) {
	a.model.SetNetwork(context.Background(), &pf, &sysdns, nil)
}

func (a *App) ConnectLocal(pf, sysdns bool) {
	a.model.ConnectLocal(context.Background(), pf, sysdns)
}

func (a *App) DismissSetup() {
	a.model.DismissSetup()
}

func (a *App) SetDNSMethod(method string) {
	a.model.SetDNSMethod(method)
}

func (a *App) SetProbePorts(ports string) {
	a.model.SetProbePorts(ports)
}

func (a *App) CheckForUpdates() string {
	if err := a.model.CheckForUpdates(context.Background()); err != nil {
		return err.Error()
	}
	return ""
}

func (a *App) SetCheckUpdates(enabled bool) {
	a.model.SetCheckUpdates(context.Background(), enabled)
}

func (a *App) DismissUpdate(version string) {
	a.model.DismissUpdate(version)
}

// PauseOptions returns the quick-pause preset list for the frontend to render.
func (a *App) PauseOptions() []backend.PauseOption {
	return backend.PauseOptions
}

// OpenInBrowser opens the given URL in the system's default browser (mirrors
// AppModel.openAdminPortal()).
func (a *App) OpenInBrowser(url string) {
	_ = application.Get().Browser.OpenURL(url)
}

// InstallLocalService installs and starts the local blockerd service (macOS
// only today; see backend/install_darwin.go). The blockerd binary is expected
// bundled alongside this app's own executable.
func (a *App) InstallLocalService(dnsPort, webPort int) string {
	exe, err := bundledBlockerdPath()
	if err != nil {
		return err.Error()
	}
	if err := backend.InstallLocalService(exe, dnsPort, webPort); err != nil {
		return err.Error()
	}
	a.model.Refresh(context.Background())
	return ""
}

// StopLocalService mirrors AppModelExt.stopLocalService(): revert network
// settings first (best effort), then uninstall the service.
func (a *App) StopLocalService() string {
	empty := ""
	a.model.SetNetwork(context.Background(), boolPtrApp(false), boolPtrApp(false), &empty)
	if err := backend.UninstallLocalService(); err != nil {
		return err.Error()
	}
	return ""
}

// EmergencyRestoreDNS mirrors AppModelExt.emergencyRestoreDNS().
func (a *App) EmergencyRestoreDNS() string {
	if err := backend.EmergencyRestoreDNS(); err != nil {
		return err.Error()
	}
	a.model.Refresh(context.Background())
	return ""
}

// RestoreSystemDefaults reverts every root/admin configuration (services, firewall/pf/nftables,
// and system DNS) while keeping the app installed so the user can re-enable BlockerD anytime.
func (a *App) RestoreSystemDefaults() string {
	empty := ""
	a.model.SetNetwork(context.Background(), boolPtrApp(false), boolPtrApp(false), &empty)
	if err := backend.RestoreSystemDefaults(); err != nil {
		return err.Error()
	}
	a.model.Refresh(context.Background())
	return ""
}

// UninstallBlocker reverts every root/admin configuration, deletes installed files/logs
// (and optionally saved data/config), removes the installed app, and quits.
func (a *App) UninstallBlocker(purgeData bool) string {
	empty := ""
	a.model.SetNetwork(context.Background(), boolPtrApp(false), boolPtrApp(false), &empty)
	if err := backend.UninstallBlocker(purgeData); err != nil {
		return err.Error()
	}
	if app := application.Get(); app != nil {
		app.Quit()
	}
	return ""
}

func boolPtrApp(b bool) *bool { return &b }
