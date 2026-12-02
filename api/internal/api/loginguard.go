package api

import (
	"context"
	"errors"
	"math"
	"net"
	"net/http"
	"strings"
	"time"

	"familyapp/internal/store"
)

// Login protection (issue #15). The in-memory limiters in server.go slow down
// one client; the counters here are stored in MongoDB (they survive a restart)
// and stop slow guessing spread over many IPs:
//   - an account is locked after several failed logins in a row, longer each time;
//   - a public IP with too many failures is banned from login and signup.
//
// Already logged-in devices are never affected: only new logins are refused.
const (
	// accountFreeFailures is how many failures in a row an account gets before a lock.
	accountFreeFailures = 4
	// accountForgetAfter starts the count again after this long without a failure.
	accountForgetAfter = 24 * time.Hour
	// ipBanFailures failures from one IP, each less than ipWindow after the
	// previous one, ban that IP for ipBanDuration.
	ipBanFailures = 20
	ipWindow      = time.Hour
	ipBanDuration = 24 * time.Hour
	// keepFailures is how long a counter stays listed on the admin page.
	keepFailures = 24 * time.Hour
)

// accountLocks are the lock lengths for failure 5, 6, 7, and 8 or more.
var accountLocks = []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute, time.Hour}

// accountLock returns how long an account is locked after its n-th failure in a row.
func accountLock(failures int) time.Duration {
	step := failures - accountFreeFailures - 1
	if step < 0 {
		return 0
	}
	return accountLocks[min(step, len(accountLocks)-1)]
}

const (
	accountKeyPrefix = "account:"
	ipKeyPrefix      = "ip:"
)

func accountKey(username string) string { return accountKeyPrefix + username }

// ipKey returns the counter key of a client IP, or "" when that IP must never
// be banned: private, loopback and link-local addresses (the home network, or
// the reverse proxy itself when CLIENT_IP_HEADER is not set), and anything that
// is not an IP address.
func ipKey(address string) string {
	ip := net.ParseIP(address)
	if ip == nil || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() {
		return ""
	}
	return ipKeyPrefix + ip.String()
}

// errLocked is the answer while a key is locked. retryAfter is rounded up to a
// whole second, and is at least one.
func errLocked(retryAfter time.Duration) *apiError {
	return &apiError{
		Status:     http.StatusTooManyRequests,
		Code:       "rate_limited",
		Message:    "too many failed attempts",
		RetryAfter: max(1, int(math.Ceil(retryAfter.Seconds()))),
	}
}

// loginGuard is the account and IP of one login, signup or password change.
// Either key may be "" (no account for a signup, a private IP...).
type loginGuard struct {
	server  *Server
	account string
	ip      string
}

func (s *Server) loginGuard(r *http.Request, username string) loginGuard {
	guard := loginGuard{server: s, ip: ipKey(s.clientIP(r))}
	if username != "" {
		guard.account = accountKey(username)
	}
	return guard
}

// keys returns the keys that are set.
func (g loginGuard) keys() []string {
	keys := make([]string, 0, 2)
	for _, key := range []string{g.account, g.ip} {
		if key != "" {
			keys = append(keys, key)
		}
	}
	return keys
}

// check refuses the attempt when the account or the IP is locked. It runs
// before the password check, so a blocked attacker costs no Argon2 work. A
// refused attempt still counts against the IP (not the account, or each try
// during a lock would make the next lock longer).
func (g loginGuard) check(ctx context.Context) error {
	keys := g.keys()
	if len(keys) == 0 {
		return nil
	}
	now := g.server.now()
	counters, err := g.server.store.LoginFailuresFor(ctx, now, keys...)
	if err != nil {
		return err
	}
	var until time.Time
	for _, counter := range counters {
		if counter.LockedUntil != nil && counter.LockedUntil.After(until) {
			until = *counter.LockedUntil
		}
	}
	if !until.After(now) {
		return nil
	}
	if g.ip != "" {
		if _, err := g.server.store.RecordLoginFailure(ctx, g.ip, now, ipWindow, keepFailures); err != nil {
			return err
		}
	}
	return errLocked(until.Sub(now))
}

// failed records a failed attempt on both keys and locks them when needed. It
// returns the lock error when this failure started a lock, so the user learns
// at once how long to wait; otherwise nil and the caller answers as usual.
func (g loginGuard) failed(ctx context.Context) error {
	now := g.server.now()
	var lock time.Duration
	if g.account != "" {
		counter, err := g.server.store.RecordLoginFailure(ctx, g.account, now, accountForgetAfter, keepFailures)
		if err != nil {
			return err
		}
		if duration := accountLock(counter.Failures); duration > 0 {
			if err := g.lock(ctx, g.account, counter.Failures, now.Add(duration)); err != nil {
				return err
			}
			lock = duration
		}
	}
	if g.ip != "" {
		counter, err := g.server.store.RecordLoginFailure(ctx, g.ip, now, ipWindow, keepFailures)
		if err != nil {
			return err
		}
		if counter.Failures >= ipBanFailures {
			if err := g.lock(ctx, g.ip, counter.Failures, now.Add(ipBanDuration)); err != nil {
				return err
			}
			lock = max(lock, ipBanDuration)
		}
	}
	if lock > 0 {
		return errLocked(lock)
	}
	return nil
}

func (g loginGuard) lock(ctx context.Context, key string, failures int, until time.Time) error {
	if err := g.server.store.LockLogin(ctx, key, until); err != nil {
		return err
	}
	kind, value, _ := strings.Cut(key, ":")
	g.server.log.Warn("login locked", "kind", kind, "key", value, "failures", failures, "until", until.UTC().Format(time.RFC3339))
	return nil
}

// succeeded forgets the account's failures after a good password. The IP
// counter stays: one good login does not excuse many failures on other accounts.
func (g loginGuard) succeeded(ctx context.Context) error {
	if g.account == "" {
		return nil
	}
	if err := g.server.store.ClearLoginFailures(ctx, g.account); err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}
	return nil
}

// firstError returns guardErr when it is set (a store error, or the lock this
// failure started), otherwise the usual answer.
func firstError(guardErr, answer error) error {
	if guardErr != nil {
		return guardErr
	}
	return answer
}
