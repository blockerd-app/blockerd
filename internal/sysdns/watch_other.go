//go:build !darwin

package sysdns

import "context"

// watchDomainResolvers on non-Darwin platforms waits for ctx cancellation;
// DomainCache.Lookup still refreshes per-domain resolvers on its TTL.
func watchDomainResolvers(ctx context.Context, _ func()) {
	<-ctx.Done()
}
