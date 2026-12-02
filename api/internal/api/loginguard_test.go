package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"testing"
	"time"

	"familyapp/internal/auth"
	"familyapp/internal/store"
)

func TestAccountLockSchedule(t *testing.T) {
	want := map[int]time.Duration{1: 0, 4: 0, 5: time.Minute, 6: 5 * time.Minute, 7: 15 * time.Minute, 8: time.Hour, 30: time.Hour}
	for failures, lock := range want {
		if got := accountLock(failures); got != lock {
			t.Errorf("accountLock(%d) = %v, want %v", failures, got, lock)
		}
	}
}

func TestIPKeyNeverBansPrivateAddresses(t *testing.T) {
	for _, address := range []string{"192.168.1.5", "10.0.0.1", "172.16.4.2", "127.0.0.1", "::1", "fd00::1", "fe80::1", "0.0.0.0", "not-an-ip", ""} {
		if key := ipKey(address); key != "" {
			t.Errorf("ipKey(%q) = %q, want no key", address, key)
		}
	}
	if key := ipKey("203.0.113.9"); key != "ip:203.0.113.9" {
		t.Errorf("public IPv4: %q", key)
	}
	if key := ipKey("2001:db8::1"); key != "ip:2001:db8::1" {
		t.Errorf("public IPv6: %q", key)
	}
}

// guardTestServer returns a server whose in-memory limits do not interfere
// and whose lock clock the test moves by hand.
func guardTestServer(t *testing.T) (*Server, string, *time.Time) {
	t.Helper()
	server, httpServer := newTestServerWith(t, Options{SessionTTL: time.Hour, Admin: testAdmin, ClientIPHeader: "X-Test-IP"})
	server.loginLimiter = auth.NewLimiter(10000, 10000)
	server.accountLimiter = auth.NewLimiter(10000, 10000)
	clock := store.Now()
	server.now = func() time.Time { return clock }
	return server, httpServer.URL, &clock
}

// lockedAnswer sends a request that must be refused with 429, and returns the
// wait from the body after checking it matches the Retry-After header.
func lockedAnswer(t *testing.T, c *client, method, path string, body any) int {
	t.Helper()
	data, _ := json.Marshal(body)
	request, _ := http.NewRequest(method, c.base+path, bytes.NewReader(data))
	if c.token != "" {
		request.Header.Set("Authorization", "Bearer "+c.token)
	}
	for name, value := range c.headers {
		request.Header.Set(name, value)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	raw, _ := io.ReadAll(response.Body)
	var answer struct {
		Code       string `json:"code"`
		RetryAfter int    `json:"retryAfter"`
	}
	_ = json.Unmarshal(raw, &answer)
	if response.StatusCode != http.StatusTooManyRequests || answer.Code != "rate_limited" {
		t.Fatalf("%s %s: want 429 rate_limited, got %d: %s", method, path, response.StatusCode, raw)
	}
	if header := response.Header.Get("Retry-After"); header != strconv.Itoa(answer.RetryAfter) {
		t.Fatalf("Retry-After header %q does not match the body %d", header, answer.RetryAfter)
	}
	return answer.RetryAfter
}

func TestAccountLock(t *testing.T) {
	server, base, clock := guardTestServer(t)
	alex := signUp(t, server, base)
	anonymous := &client{t: t, base: base}
	wrong := map[string]string{"username": "alex", "password": "wrong-password"}
	good := map[string]string{"username": "alex", "password": "password-1"}
	login := "/api/v1/auth/login"

	for range accountFreeFailures {
		anonymous.call("POST", login, wrong, 401, nil)
	}
	// The 5th failure starts the first lock and says so at once.
	if wait := lockedAnswer(t, anonymous, "POST", login, wrong); wait != 60 {
		t.Fatalf("first lock: %d s", wait)
	}
	// During a lock even the good password is refused, but devices already
	// logged in keep working.
	lockedAnswer(t, anonymous, "POST", login, good)
	alex.call("GET", "/api/v1/me", nil, 200, nil)

	// Each new failure after a lock makes the next lock longer, up to 1 hour.
	for _, step := range []struct{ wait, next int }{{60, 300}, {300, 900}, {900, 3600}, {3600, 3600}} {
		*clock = clock.Add(time.Duration(step.wait+1) * time.Second)
		if wait := lockedAnswer(t, anonymous, "POST", login, wrong); wait != step.next {
			t.Fatalf("after waiting %d s: lock of %d s, want %d", step.wait, wait, step.next)
		}
	}
	// A good password after the lock logs in and forgets the failures.
	*clock = clock.Add(time.Hour + time.Second)
	anonymous.call("POST", login, good, 200, nil)
	anonymous.call("POST", login, wrong, 401, nil)

	// Failures are forgotten 24 hours after the last one.
	for range accountFreeFailures - 1 {
		anonymous.call("POST", login, wrong, 401, nil)
	}
	*clock = clock.Add(25 * time.Hour)
	anonymous.call("POST", login, wrong, 401, nil)

	// A wrong current password counts for the account too.
	anonymous.call("POST", login, good, 200, nil)
	change := map[string]string{"currentPassword": "wrong-password", "newPassword": "password-2"}
	for range accountFreeFailures {
		alex.call("POST", "/api/v1/me/password", change, 403, nil)
	}
	lockedAnswer(t, alex, "POST", "/api/v1/me/password", change)
	lockedAnswer(t, anonymous, "POST", login, good)
}

func TestUnknownUsernameIsLockedTheSameWay(t *testing.T) {
	_, base, _ := guardTestServer(t)
	anonymous := &client{t: t, base: base}
	wrong := map[string]string{"username": "ghost", "password": "wrong-password"}
	for range accountFreeFailures {
		anonymous.call("POST", "/api/v1/auth/login", wrong, 401, nil)
	}
	if wait := lockedAnswer(t, anonymous, "POST", "/api/v1/auth/login", wrong); wait != 60 {
		t.Fatalf("unknown username lock: %d s", wait)
	}
}

func TestIPBan(t *testing.T) {
	server, base, clock := guardTestServer(t)
	signUp(t, server, base)
	attacker := &client{t: t, base: base, headers: map[string]string{"X-Test-IP": "203.0.113.9"}}
	home := &client{t: t, base: base, headers: map[string]string{"X-Test-IP": "192.168.1.5"}}
	other := &client{t: t, base: base, headers: map[string]string{"X-Test-IP": "198.51.100.4"}}
	// A new username each time, so only the IP counter can lock.
	wrong := func(i int) map[string]string {
		return map[string]string{"username": fmt.Sprintf("user%d", i), "password": "wrong-password"}
	}
	good := map[string]string{"username": "alex", "password": "password-1"}

	for i := range ipBanFailures - 1 {
		attacker.call("POST", "/api/v1/auth/login", wrong(i), 401, nil)
		*clock = clock.Add(time.Minute)
	}
	if wait := lockedAnswer(t, attacker, "POST", "/api/v1/auth/login", wrong(99)); wait != int(ipBanDuration.Seconds()) {
		t.Fatalf("IP ban: %d s", wait)
	}
	// The ban covers login and signup from that IP only.
	lockedAnswer(t, attacker, "POST", "/api/v1/auth/login", good)
	signup := map[string]string{"username": "eve", "password": "password-9", "displayName": "Eve", "inviteCode": "WRONG-CODE-0000"}
	lockedAnswer(t, attacker, "POST", "/api/v1/auth/register", signup)
	other.call("POST", "/api/v1/auth/login", good, 200, nil)

	// The home network is never banned.
	for i := range ipBanFailures + 5 {
		home.call("POST", "/api/v1/auth/login", wrong(100+i), 401, nil)
	}
	home.call("POST", "/api/v1/auth/login", good, 200, nil)

	// The ban ends after 24 hours.
	*clock = clock.Add(ipBanDuration + time.Second)
	attacker.call("POST", "/api/v1/auth/login", good, 200, nil)
}

func TestWrongInviteCodesBanTheIP(t *testing.T) {
	_, base, _ := guardTestServer(t)
	attacker := &client{t: t, base: base, headers: map[string]string{"X-Test-IP": "203.0.113.20"}}
	signup := map[string]string{"username": "eve", "password": "password-9", "displayName": "Eve", "inviteCode": "WRONG-CODE-0000"}
	for range ipBanFailures - 1 {
		attacker.call("POST", "/api/v1/auth/register", signup, 403, nil)
	}
	lockedAnswer(t, attacker, "POST", "/api/v1/auth/register", signup)
}

func TestAdminSecurity(t *testing.T) {
	server, base, _ := guardTestServer(t)
	alex := signUp(t, server, base)
	alex.headers = map[string]string{"X-Test-IP": "203.0.113.7"}
	attacker := &client{t: t, base: base, headers: map[string]string{"X-Test-IP": "198.51.100.4"}}
	wrong := map[string]string{"username": "ghost", "password": "wrong-password"}
	for range accountFreeFailures {
		attacker.call("POST", "/api/v1/auth/login", wrong, 401, nil)
	}
	lockedAnswer(t, attacker, "POST", "/api/v1/auth/login", wrong)

	var security adminSecurityResponse
	alex.call("GET", "/api/v1/admin/security", nil, 200, &security)
	if security.YourIP != "203.0.113.7" || security.ClientIPHeader != "X-Test-IP" {
		t.Fatalf("caller IP: %+v", security)
	}
	if len(security.Accounts) != 1 || security.Accounts[0].Key != "ghost" || security.Accounts[0].Failures != 5 || security.Accounts[0].LockedUntil == nil {
		t.Fatalf("accounts: %+v", security.Accounts)
	}
	if len(security.IPs) != 1 || security.IPs[0].Key != "198.51.100.4" || security.IPs[0].LockedUntil != nil {
		t.Fatalf("ips: %+v", security.IPs)
	}

	// Unlock: the account can try again at once, with a fresh counter.
	alex.call("DELETE", "/api/v1/admin/security/account/ghost", nil, 204, nil)
	attacker.call("POST", "/api/v1/auth/login", wrong, 401, nil)
	alex.call("DELETE", "/api/v1/admin/security/ip/"+url.PathEscape("198.51.100.4"), nil, 204, nil)
	alex.call("DELETE", "/api/v1/admin/security/ip/198.51.100.4", nil, 404, nil)
	alex.call("DELETE", "/api/v1/admin/security/user/ghost", nil, 404, nil)

	stranger := strangerClient(t, server, base)
	stranger.call("GET", "/api/v1/admin/security", nil, 403, nil)
	stranger.call("DELETE", "/api/v1/admin/security/account/ghost", nil, 403, nil)
}
