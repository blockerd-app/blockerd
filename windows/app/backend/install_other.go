//go:build !darwin && !windows && !linux

package backend

var errUnsupportedOnOS = &APIError{Status: 0, Message: "not supported on this operating system"}

func InstallLocalService(blockerExecutable string, dnsPort, webPort int) error {
	return errUnsupportedOnOS
}
func UninstallLocalService() error           { return errUnsupportedOnOS }
func RestoreSystemDefaults() error           { return errUnsupportedOnOS }
func UninstallBlocker(purgeData bool) error  { return errUnsupportedOnOS }
func EmergencyRestoreDNS() error             { return errUnsupportedOnOS }
