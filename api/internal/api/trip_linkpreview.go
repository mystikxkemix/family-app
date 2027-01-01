package api

// POST /trips/link-preview reads the title, picture and price of a web page
// pasted by a user. The server fetches an address chosen by the client, so it
// only ever connects to public addresses on the web ports (SSRF guard).

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
	"golang.org/x/net/html/charset"
)

const (
	previewTimeout      = 8 * time.Second
	previewMaxBytes     = 2 << 20
	previewMaxRedirects = 5
)

var errForbiddenAddress = &apiError{Status: http.StatusBadRequest, Code: "forbidden_address", Message: "this address cannot be read"}

// specialNetworks are not public, beyond what netip already tells (private,
// loopback, link-local, multicast).
var specialNetworks = func() []netip.Prefix {
	var result []netip.Prefix
	for _, network := range []string{
		"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "192.0.2.0/24", "192.88.99.0/24",
		"198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "240.0.0.0/4",
		// IPv6 forms that carry an IPv4 address (a translator could reach a
		// private one), and other special blocks.
		"::/96", "64:ff9b::/96", "64:ff9b:1::/48", "100::/64", "2001::/32", "2001:db8::/32", "2002::/16", "fec0::/10",
	} {
		result = append(result, netip.MustParsePrefix(network))
	}
	return result
}()

// publicAddress reports whether an IP is a normal public one.
func publicAddress(ip netip.Addr) bool {
	if !ip.IsValid() || ip.Zone() != "" || ip.Is4In6() {
		return false
	}
	if !ip.IsGlobalUnicast() || ip.IsPrivate() {
		return false
	}
	for _, network := range specialNetworks {
		if network.Contains(ip) {
			return false
		}
	}
	return true
}

// publicWebAddress is the dial rule: a public IP, on port 80 or 443.
func publicWebAddress(address string) error {
	target, err := netip.ParseAddrPort(address)
	if err != nil || (target.Port() != 80 && target.Port() != 443) || !publicAddress(target.Addr()) {
		return errForbiddenAddress
	}
	return nil
}

// linkPreview is what a page says about itself.
type linkPreview struct {
	URL         string `json:"url"`
	Title       string `json:"title"`
	SiteName    string `json:"siteName"`
	Description string `json:"description"`
	ImageURL    string `json:"imageUrl"`
	PriceCents  *int64 `json:"priceCents"`
	Currency    string `json:"currency"`
}

// previewURL checks an address before any connection. The IP is checked when
// dialling (a name can point anywhere).
func previewURL(target *url.URL) error {
	if target.Scheme != "http" && target.Scheme != "https" {
		return errForbiddenAddress
	}
	if target.Hostname() == "" || target.User != nil {
		return errForbiddenAddress
	}
	if ip, err := netip.ParseAddr(target.Hostname()); err == nil && ip.Is4In6() {
		return errForbiddenAddress
	}
	return nil
}

// previewClient fetches one page: every connection, redirects included, goes
// through allow with the resolved IP and port. No proxy, no cookies.
func previewClient(allow func(address string) error) *http.Client {
	dialer := &net.Dialer{
		Control: func(_, address string, _ syscall.RawConn) error { return allow(address) },
	}
	return &http.Client{
		Transport: &http.Transport{
			Proxy:             nil,
			DialContext:       dialer.DialContext,
			DisableKeepAlives: true,
			ForceAttemptHTTP2: true,
		},
		CheckRedirect: func(request *http.Request, via []*http.Request) error {
			if len(via) > previewMaxRedirects {
				return errors.New("too many redirects")
			}
			return previewURL(request.URL)
		},
	}
}

// fetchPreview reads a page. Only a forbidden address is an error: a page that
// cannot be read gives the address alone.
func (s *Server) fetchPreview(ctx context.Context, target *url.URL) (linkPreview, error) {
	result := linkPreview{URL: target.String()}
	ctx, cancel := context.WithTimeout(ctx, previewTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return result, badRequest("url must be a web address")
	}
	request.Header.Set("User-Agent", userAgent)
	request.Header.Set("Accept", "text/html")
	response, err := previewClient(s.previewDialCheck).Do(request)
	if errors.Is(err, errForbiddenAddress) {
		return result, errForbiddenAddress
	}
	if err != nil {
		return result, nil
	}
	defer response.Body.Close()
	contentType := response.Header.Get("Content-Type")
	mediaType, _, _ := mime.ParseMediaType(contentType)
	if response.StatusCode != http.StatusOK || mediaType != "text/html" {
		return result, nil
	}
	body, err := charset.NewReader(io.LimitReader(response.Body, previewMaxBytes), contentType)
	if err != nil {
		return result, nil
	}
	readPreview(body, response.Request.URL, &result)
	return result, nil
}

// pageFacts is what the parser collects: meta tags by name, the <title> and
// the JSON-LD blocks.
type pageFacts struct {
	meta  map[string]string
	title string
	ld    []any
}

func parsePage(body io.Reader) pageFacts {
	facts := pageFacts{meta: map[string]string{}}
	tokens := html.NewTokenizer(body)
	var inside atom.Atom
	var text strings.Builder
	for {
		switch tokens.Next() {
		case html.ErrorToken:
			return facts
		case html.StartTagToken, html.SelfClosingTagToken:
			token := tokens.Token()
			attributes := map[string]string{}
			for _, attribute := range token.Attr {
				attributes[attribute.Key] = attribute.Val
			}
			switch {
			case token.DataAtom == atom.Meta:
				name := attributes["property"]
				if name == "" {
					name = attributes["name"]
				}
				if name == "" {
					name = attributes["itemprop"]
				}
				name = strings.ToLower(name)
				if _, seen := facts.meta[name]; !seen && name != "" && strings.TrimSpace(attributes["content"]) != "" {
					facts.meta[name] = attributes["content"]
				}
			case token.DataAtom == atom.Title && facts.title == "",
				token.DataAtom == atom.Script && strings.EqualFold(attributes["type"], "application/ld+json"):
				inside = token.DataAtom
				text.Reset()
			}
		case html.TextToken:
			if inside != 0 {
				text.Write(tokens.Text())
			}
		case html.EndTagToken:
			name, _ := tokens.TagName()
			if inside == 0 || atom.Lookup(name) != inside {
				continue
			}
			if inside == atom.Title {
				facts.title = text.String()
			} else {
				var block any
				if json.Unmarshal([]byte(text.String()), &block) == nil {
					facts.ld = append(facts.ld, block)
				}
			}
			inside = 0
		}
	}
}

// ldFacts are the first useful values of the JSON-LD blocks.
type ldFacts struct {
	name, description, image, price, currency string
}

// walk reads a JSON-LD value: lists, "@graph" and offers can be nested.
func (f *ldFacts) walk(value any, depth int) {
	if depth > 6 {
		return
	}
	switch node := value.(type) {
	case []any:
		for _, child := range node {
			f.walk(child, depth+1)
		}
	case map[string]any:
		kind, _ := node["@type"].(string)
		// A site or a breadcrumb name is not the name of what the page shows.
		if kind != "WebSite" && kind != "Organization" && kind != "BreadcrumbList" {
			setFirst(&f.name, ldText(node["name"]))
			setFirst(&f.description, ldText(node["description"]))
			setFirst(&f.image, ldText(node["image"]))
		}
		if price := ldText(node["price"]); price != "" && f.price == "" {
			f.price, f.currency = price, ldText(node["priceCurrency"])
		}
		if price := ldText(node["lowPrice"]); price != "" && f.price == "" {
			f.price, f.currency = price, ldText(node["priceCurrency"])
		}
		for _, key := range []string{"@graph", "offers", "mainEntity"} {
			f.walk(node[key], depth+1)
		}
	}
}

// ldText reads a value that can be a text, a number, a list or an object with
// a url.
func ldText(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case []any:
		if len(typed) > 0 {
			return ldText(typed[0])
		}
	case map[string]any:
		text, _ := typed["url"].(string)
		return text
	}
	return ""
}

func setFirst(target *string, value string) {
	if *target == "" {
		*target = value
	}
}

func firstOf(values ...string) string {
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" {
			return value
		}
	}
	return ""
}

// shorten cuts a text to a number of characters, on one line.
func shorten(text string, maxLength int) string {
	text = strings.Join(strings.Fields(strings.ToValidUTF8(text, "")), " ")
	if utf8.RuneCountInString(text) <= maxLength {
		return text
	}
	return strings.TrimSpace(string([]rune(text)[:maxLength]))
}

// readPreview fills the preview from the page at base (after the redirects).
func readPreview(body io.Reader, base *url.URL, result *linkPreview) {
	facts := parsePage(body)
	var ld ldFacts
	for _, block := range facts.ld {
		ld.walk(block, 0)
	}
	meta := facts.meta
	result.Title = shorten(firstOf(meta["og:title"], meta["twitter:title"], ld.name, facts.title), 200)
	result.Description = shorten(firstOf(meta["og:description"], meta["description"], ld.description), 1000)
	result.SiteName = shorten(firstOf(meta["og:site_name"], strings.TrimPrefix(base.Hostname(), "www.")), 80)

	// Only https pictures: the website does not show others.
	image := firstOf(meta["og:image:secure_url"], meta["og:image"], meta["twitter:image"], ld.image)
	if parsed, err := base.Parse(image); image != "" && err == nil && parsed.Scheme == "https" && len(parsed.String()) <= maxTripURL {
		result.ImageURL = parsed.String()
	}

	price := firstOf(meta["product:price:amount"], meta["og:price:amount"], meta["price"])
	currency := firstOf(meta["product:price:currency"], meta["og:price:currency"], meta["pricecurrency"])
	if price == "" {
		price, currency = ld.price, ld.currency
	}
	amount, err := strconv.ParseFloat(strings.Replace(strings.TrimSpace(price), ",", ".", 1), 64)
	if err == nil && amount > 0 && amount*100 <= maxTripCents {
		cents := roundCents(amount * 100)
		result.PriceCents = &cents
		if currency = strings.ToUpper(strings.TrimSpace(currency)); currencyCode.MatchString(currency) {
			result.Currency = currency
		}
	}
}

func (s *Server) tripLinkPreview(w http.ResponseWriter, r *http.Request, caller principal) error {
	var request struct {
		URL string `json:"url"`
	}
	if err := decodeJSON(r, &request); err != nil {
		return err
	}
	address, err := cleanTripURL("url", request.URL)
	if err != nil {
		return err
	}
	target, err := url.Parse(address)
	if address == "" || err != nil {
		return badRequest("url must be a web address")
	}
	if err := previewURL(target); err != nil {
		return err
	}
	if !s.previewLimiter.Allow(caller.User.ID.Hex()) {
		return errRateLimited
	}
	preview, err := s.fetchPreview(r.Context(), target)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, preview)
	return nil
}
