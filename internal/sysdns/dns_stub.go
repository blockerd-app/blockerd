//go:build !darwin && !linux && !windows

package sysdns

func GetSystemUpstreamDNS() []string {
	return nil
}

func GetDomainResolvers() map[string][]string {
	return nil
}
