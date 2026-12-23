//go:build darwin

package sysdns

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

const (
	watchDebounce           = 50 * time.Millisecond
	routeFollowUpDelay      = 1 * time.Second
	maxWatchedResolverFiles = 256
	vnodeFlags              = unix.NOTE_WRITE | unix.NOTE_DELETE | unix.NOTE_RENAME |
		unix.NOTE_EXTEND | unix.NOTE_ATTRIB | unix.NOTE_REVOKE
)

type watchedVnode struct {
	fd  int
	dev int32
	ino uint64
}

// watchDomainResolvers uses macOS kqueue (EVFILT_VNODE on /etc/resolver and its
// files) plus an AF_ROUTE socket (for WireGuard/VPN tunnel connect/disconnect)
// to invoke onEvent immediately whenever per-domain resolvers may have changed.
func watchDomainResolvers(ctx context.Context, onEvent func()) {
	watchResolverDir(ctx, resolverDir, watchDebounce, routeFollowUpDelay, true, onEvent)
}

func watchResolverDir(ctx context.Context, dir string, debounce, routeFollowUp time.Duration, watchRoutes bool, onEvent func()) {
	kq, err := unix.Kqueue()
	if err != nil {
		<-ctx.Done()
		return
	}
	defer unix.Close(kq)
	unix.CloseOnExec(kq)

	// Self-pipe to wake Kevent cleanly when ctx is cancelled.
	var wake [2]int
	if err := unix.Pipe(wake[:]); err != nil {
		<-ctx.Done()
		return
	}
	unix.CloseOnExec(wake[0])
	unix.CloseOnExec(wake[1])
	defer unix.Close(wake[0])
	go func() {
		<-ctx.Done()
		_, _ = unix.Write(wake[1], []byte{1})
		_ = unix.Close(wake[1])
	}()
	_, _ = unix.Kevent(kq, []unix.Kevent_t{{
		Ident:  uint64(wake[0]),
		Filter: unix.EVFILT_READ,
		Flags:  unix.EV_ADD | unix.EV_CLEAR,
	}}, nil, nil)

	// Optional AF_ROUTE socket to detect VPN / WireGuard interface & route changes.
	routeFd := -1
	if watchRoutes {
		if fd, err := unix.Socket(unix.AF_ROUTE, unix.SOCK_RAW, unix.AF_UNSPEC); err == nil {
			unix.CloseOnExec(fd)
			_ = unix.SetNonblock(fd, true)
			_, err = unix.Kevent(kq, []unix.Kevent_t{{
				Ident:  uint64(fd),
				Filter: unix.EVFILT_READ,
				Flags:  unix.EV_ADD | unix.EV_CLEAR,
			}}, nil, nil)
			if err == nil {
				routeFd = fd
				defer unix.Close(routeFd)
			} else {
				_ = unix.Close(fd)
			}
		}
	}

	dirWatch := watchedVnode{fd: -1}
	watchingParent := false
	fileWatches := map[string]watchedVnode{}

	closeFileWatches := func() {
		for k, w := range fileWatches {
			_ = unix.Close(w.fd)
			delete(fileWatches, k)
		}
	}
	defer func() {
		if dirWatch.fd >= 0 {
			_ = unix.Close(dirWatch.fd)
		}
		closeFileWatches()
	}()

	addVnode := func(path string) (watchedVnode, bool) {
		info, err := os.Stat(path)
		if err != nil {
			return watchedVnode{fd: -1}, false
		}
		st, ok := info.Sys().(*syscall.Stat_t)
		if !ok {
			return watchedVnode{fd: -1}, false
		}
		fd, err := unix.Open(path, unix.O_EVTONLY|unix.O_CLOEXEC, 0)
		if err != nil {
			return watchedVnode{fd: -1}, false
		}
		_, err = unix.Kevent(kq, []unix.Kevent_t{{
			Ident:  uint64(fd),
			Filter: unix.EVFILT_VNODE,
			Flags:  unix.EV_ADD | unix.EV_CLEAR,
			Fflags: vnodeFlags,
		}}, nil, nil)
		if err != nil {
			_ = unix.Close(fd)
			return watchedVnode{fd: -1}, false
		}
		return watchedVnode{fd: fd, dev: st.Dev, ino: st.Ino}, true
	}

	sameVnode := func(w watchedVnode, path string) bool {
		if w.fd < 0 {
			return false
		}
		info, err := os.Stat(path)
		if err != nil {
			return false
		}
		st, ok := info.Sys().(*syscall.Stat_t)
		return ok && st.Dev == w.dev && st.Ino == w.ino
	}

	syncWatches := func() {
		// Watch dir itself if it exists; otherwise watch its parent until dir is created.
		target := dir
		parent := false
		if _, err := os.Stat(dir); err != nil {
			target = filepath.Dir(dir)
			parent = true
		}
		if parent != watchingParent || !sameVnode(dirWatch, target) {
			if dirWatch.fd >= 0 {
				_ = unix.Close(dirWatch.fd)
				dirWatch = watchedVnode{fd: -1}
			}
			if w, ok := addVnode(target); ok {
				dirWatch = w
				watchingParent = parent
			}
		}
		if watchingParent {
			closeFileWatches()
			return
		}

		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		alive := make(map[string]bool, len(entries))
		for _, e := range entries {
			name := e.Name()
			if name == "" || strings.HasPrefix(name, ".") {
				continue
			}
			full := filepath.Join(dir, name)
			info, err := os.Stat(full)
			if err != nil || info.IsDir() {
				continue
			}
			alive[name] = true
			if cur, ok := fileWatches[name]; ok {
				if sameVnode(cur, full) {
					continue
				}
				_ = unix.Close(cur.fd)
				delete(fileWatches, name)
			}
			if len(fileWatches) >= maxWatchedResolverFiles {
				continue
			}
			if w, ok := addVnode(full); ok {
				fileWatches[name] = w
			}
		}
		for name, w := range fileWatches {
			if !alive[name] {
				_ = unix.Close(w.fd)
				delete(fileWatches, name)
			}
		}
	}

	syncWatches()

	events := make([]unix.Kevent_t, 16)
	routeBuf := make([]byte, 4096)
	var pendingAt, followUpAt time.Time

	fire := func() {
		if ctx.Err() != nil {
			return
		}
		syncWatches()
		onEvent()
	}

	for {
		now := time.Now()
		if !pendingAt.IsZero() && !now.Before(pendingAt) {
			pendingAt = time.Time{}
			fire()
			now = time.Now()
		}
		if !followUpAt.IsZero() && !now.Before(followUpAt) {
			followUpAt = time.Time{}
			fire()
			now = time.Now()
		}
		if ctx.Err() != nil {
			return
		}

		var ts *unix.Timespec
		var nextDeadline time.Time
		if !pendingAt.IsZero() {
			nextDeadline = pendingAt
		}
		if !followUpAt.IsZero() && (nextDeadline.IsZero() || followUpAt.Before(nextDeadline)) {
			nextDeadline = followUpAt
		}
		if !nextDeadline.IsZero() {
			d := nextDeadline.Sub(now)
			if d < time.Millisecond {
				d = time.Millisecond
			}
			t := unix.NsecToTimespec(d.Nanoseconds())
			ts = &t
		}

		n, err := unix.Kevent(kq, nil, events, ts)
		if err != nil {
			if err == unix.EINTR {
				continue
			}
			return
		}

		needSync := false
		sawRoute := false
		sawFile := false
		for i := 0; i < n; i++ {
			ev := events[i]
			switch {
			case ev.Ident == uint64(wake[0]):
				return
			case routeFd >= 0 && ev.Ident == uint64(routeFd):
				for j := 0; j < 64; j++ {
					if _, rerr := unix.Read(routeFd, routeBuf); rerr != nil {
						break
					}
				}
				sawRoute = true
			case dirWatch.fd >= 0 && ev.Ident == uint64(dirWatch.fd):
				needSync = true
				sawFile = true
			default:
				if ev.Fflags&(unix.NOTE_DELETE|unix.NOTE_RENAME|unix.NOTE_REVOKE) != 0 {
					needSync = true
				}
				sawFile = true
			}
		}

		if needSync {
			syncWatches()
		}
		if sawFile || sawRoute {
			t := time.Now().Add(debounce)
			if pendingAt.IsZero() || t.Before(pendingAt) {
				pendingAt = t
			}
		}
		if sawRoute && routeFollowUp > 0 {
			followUpAt = time.Now().Add(routeFollowUp)
		}
	}
}
