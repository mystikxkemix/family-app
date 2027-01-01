package api

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"testing"

	"familyapp/internal/auth"
)

func TestPublicAddresses(t *testing.T) {
	for _, address := range []string{"93.184.216.34", "8.8.8.8", "2606:4700:4700::1111"} {
		if !publicAddress(netip.MustParseAddr(address)) {
			t.Errorf("%s must be allowed", address)
		}
	}
	for _, address := range []string{
		"127.0.0.1", "127.1.2.3", "10.0.0.1", "172.16.0.1", "192.168.1.1", "169.254.169.254", "100.64.0.1", "100.127.255.255",
		"0.0.0.0", "0.1.2.3", "224.0.0.1", "255.255.255.255", "198.18.0.1",
		"::", "::1", "fe80::1", "fe80::1%en0", "fc00::1", "fd12::1", "ff02::1",
		"::ffff:127.0.0.1", "::ffff:93.184.216.34", "64:ff9b::a00:1", "2002:a00:1::",
	} {
		if publicAddress(netip.MustParseAddr(address)) {
			t.Errorf("%s must be refused", address)
		}
	}
	if err := publicWebAddress("93.184.216.34:443"); err != nil {
		t.Error(err)
	}
	for _, address := range []string{"93.184.216.34:8080", "93.184.216.34:22", "[::1]:80", "example.com:80"} {
		if !errors.Is(publicWebAddress(address), errForbiddenAddress) {
			t.Errorf("%s must be refused", address)
		}
	}
}

func TestReadPreview(t *testing.T) {
	base, _ := url.Parse("https://www.example.com/hotel/1")
	read := func(page string) linkPreview {
		var result linkPreview
		readPreview(strings.NewReader(page), base, &result)
		return result
	}
	result := read(`<html><head><title>Fallback</title>
		<meta property="og:title" content="Hotel &amp; Spa"><meta property="og:image" content="/img.jpg">
		<meta name="description" content="Near the
		  station"></head><body>
		<script type="application/ld+json">{"@graph":[{"@type":"WebSite","name":"Site"},
		{"@type":"Hotel","name":"Other","offers":[{"price":"129,50","priceCurrency":"eur"}]}]}</script></body></html>`)
	if result.Title != "Hotel & Spa" || result.SiteName != "example.com" || result.Description != "Near the station" ||
		result.ImageURL != "https://www.example.com/img.jpg" || result.PriceCents == nil || *result.PriceCents != 12950 || result.Currency != "EUR" {
		t.Fatalf("%+v", result)
	}
	result = read(`<title>Just a title</title><meta property="og:image" content="http://example.com/a.jpg">
		<script type="application/ld+json">not json</script>
		<meta property="product:price:amount" content="12"><meta property="product:price:currency" content="GBP">`)
	if result.Title != "Just a title" || result.ImageURL != "" || *result.PriceCents != 1200 || result.Currency != "GBP" {
		t.Fatalf("%+v", result)
	}
}

func TestTripLinkPreview(t *testing.T) {
	tt := newTripTest(t)
	unlimited := auth.NewLimiter(100000, 100000)
	tt.server.previewLimiter = unlimited

	var pages *httptest.Server
	private := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("the private server was reached")
	}))
	defer private.Close()
	pages = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Cookie") != "" {
			t.Error("cookie sent")
		}
		http.SetCookie(w, &http.Cookie{Name: "a", Value: "b"})
		html := func() { w.Header().Set("Content-Type", "text/html; charset=utf-8") }
		switch r.URL.Path {
		case "/ok":
			html()
			fmt.Fprint(w, `<title>A page</title>`)
		case "/latin":
			w.Header().Set("Content-Type", "text/html; charset=iso-8859-1")
			_, _ = w.Write([]byte("<title>Caf\xe9</title>"))
		case "/redirect":
			http.Redirect(w, r, "/ok", http.StatusFound)
		case "/private":
			http.Redirect(w, r, private.URL, http.StatusFound)
		case "/scheme":
			http.Redirect(w, r, "ftp://example.com/x", http.StatusFound)
		case "/loop":
			http.Redirect(w, r, "/loop", http.StatusFound)
		case "/json":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `<title>Not read</title>`)
		case "/huge":
			html()
			_, _ = io.WriteString(w, strings.Repeat(" ", previewMaxBytes))
			_, _ = io.WriteString(w, `<title>Too far</title>`)
		default:
			html()
			w.WriteHeader(http.StatusForbidden)
			fmt.Fprint(w, `<title>Blocked</title>`)
		}
	}))
	defer pages.Close()

	preview := func(address string) linkPreview {
		t.Helper()
		var result linkPreview
		tt.alex.call("POST", "/api/v1/trips/link-preview", object{"url": address}, 200, &result)
		if result.URL != address {
			t.Fatalf("url: %+v", result)
		}
		return result
	}

	// With the real rule, loopback is refused, by IP, by name and on any port.
	for _, address := range []string{
		pages.URL + "/ok", "http://localhost/x", "http://127.0.0.1/", "http://[::1]/", "http://[::ffff:127.0.0.1]/",
		"http://[::ffff:93.184.216.34]/", "http://192.168.1.1/", "http://10.0.0.1/", "http://169.254.169.254/latest",
		"http://example.com:8080/", "http://user:pass@example.com/",
	} {
		tt.refused("POST", "/link-preview", object{"url": address}, 400, "forbidden_address")
	}
	for _, address := range []string{"", "example.com", "file:///etc/passwd", "ftp://example.com"} {
		tt.refused("POST", "/link-preview", object{"url": address}, 400, "bad_request")
	}

	// The test pages are on loopback: let only their address through.
	allowed := strings.TrimPrefix(pages.URL, "http://")
	tt.server.previewDialCheck = func(address string) error {
		if address == allowed {
			return nil
		}
		return publicWebAddress(address)
	}
	if got := preview(pages.URL + "/ok"); got.Title != "A page" || got.SiteName != "127.0.0.1" || got.PriceCents != nil {
		t.Fatalf("%+v", got)
	}
	if got := preview(pages.URL + "/redirect"); got.Title != "A page" {
		t.Fatalf("%+v", got)
	}
	if got := preview(pages.URL + "/latin"); got.Title != "Café" {
		t.Fatalf("charset: %+v", got)
	}
	for _, path := range []string{"/json", "/blocked", "/loop"} {
		if got := preview(pages.URL + path); got.Title != "" || got.SiteName != "" {
			t.Fatalf("%s: %+v", path, got)
		}
	}
	// Only the start of a huge page is read.
	if got := preview(pages.URL + "/huge"); got.Title != "" {
		t.Fatalf("size limit: %+v", got)
	}
	// A redirect goes through the same checks: another loopback port, then a scheme.
	tt.refused("POST", "/link-preview", object{"url": pages.URL + "/private"}, 400, "forbidden_address")
	tt.refused("POST", "/link-preview", object{"url": pages.URL + "/scheme"}, 400, "forbidden_address")

	// One request per 2 seconds for each person.
	tt.server.previewLimiter = auth.NewLimiter(30, 1)
	preview(pages.URL + "/ok")
	tt.refused("POST", "/link-preview", object{"url": pages.URL + "/ok"}, 429, "rate_limited")
}
