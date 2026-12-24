package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"golang.org/x/net/html"
)

const maxWebFetchBytes = 2 * 1024 * 1024

type WebFetchTool struct {
	client *http.Client
}

const maxWebFetchRedirects = 5

func NewWebFetchTool() *WebFetchTool {
	dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	transport := &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			ips, err := resolveAndVerifyPublicHost(ctx, host)
			if err != nil {
				return nil, err
			}
			var lastErr error
			for _, ip := range ips {
				conn, derr := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
				if derr == nil {
					return conn, nil
				}
				lastErr = derr
			}
			return nil, lastErr
		},
	}
	return &WebFetchTool{
		client: &http.Client{
			Timeout:   30 * time.Second,
			Transport: transport,
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if len(via) >= maxWebFetchRedirects {
					return fmt.Errorf("too many redirects")
				}
				_, err := validatePublicURL(req.Context(), req.URL.String())
				return err
			},
		},
	}
}

func (t *WebFetchTool) Name() string { return "web_fetch" }
func (t *WebFetchTool) Description() string {
	return "Fetch a public HTTP/HTTPS web page and extract readable text content (blocks loopback, private, and metadata hosts)."
}
func (t *WebFetchTool) JSONSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"url": map[string]any{"type": "string", "description": "Public http:// or https:// URL."},
		},
		"required": []string{"url"},
	}
}
func (t *WebFetchTool) IsReadOnly(json.RawMessage) bool { return true }

type webFetchArgs struct {
	URL string `json:"url"`
}

func (t *WebFetchTool) Preview(_ context.Context, args json.RawMessage) (PreviewInfo, error) {
	var a webFetchArgs
	if err := json.Unmarshal(args, &a); err != nil {
		return PreviewInfo{}, err
	}
	return PreviewInfo{Summary: "web_fetch " + a.URL, RiskLevel: "low"}, nil
}

func (t *WebFetchTool) Execute(ctx context.Context, args json.RawMessage) (ToolResult, error) {
	var a webFetchArgs
	if err := json.Unmarshal(args, &a); err != nil {
		return errorResult("invalid web_fetch args: %v", err), nil
	}
	parsed, err := validatePublicURL(ctx, a.URL)
	if err != nil {
		return errorResult("web_fetch blocked: %v", err), nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
	if err != nil {
		return errorResult("%v", err), nil
	}
	req.Header.Set("User-Agent", "workorch/1.0")
	resp, err := t.client.Do(req)
	if err != nil {
		return errorResult("web_fetch failed: %v", err), nil
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return errorResult("web_fetch HTTP %d", resp.StatusCode), nil
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxWebFetchBytes))
	if err != nil {
		return errorResult("read response: %v", err), nil
	}
	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	text := string(body)
	if strings.Contains(ct, "html") {
		text = extractHTMLText(body)
	}
	return ToolResult{Output: TruncateOutput(text)}, nil
}

func resolveAndVerifyPublicHost(ctx context.Context, host string) ([]netip.Addr, error) {
	host = strings.ToLower(strings.Trim(strings.TrimSpace(host), "."))
	if host == "" || host == "localhost" || strings.HasSuffix(host, ".localhost") ||
		host == "metadata.google.internal" || host == "metadata.goog" {
		return nil, fmt.Errorf("host %q is disallowed", host)
	}
	if addr, err := netip.ParseAddr(host); err == nil {
		u := addr.Unmap()
		if !isPublicAddr(u) {
			return nil, fmt.Errorf("ip %s is not public", addr)
		}
		return []netip.Addr{u}, nil
	}
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, fmt.Errorf("dns lookup failed: %w", err)
	}
	if len(ips) == 0 {
		return nil, fmt.Errorf("host resolved to no addresses")
	}
	out := make([]netip.Addr, 0, len(ips))
	for _, ip := range ips {
		addr, ok := netip.AddrFromSlice(ip.IP)
		if !ok {
			return nil, fmt.Errorf("invalid resolved address %s", ip.IP)
		}
		u := addr.Unmap()
		if !isPublicAddr(u) {
			return nil, fmt.Errorf("resolved address %s is not public", ip.IP)
		}
		out = append(out, u)
	}
	return out, nil
}

func validatePublicURL(ctx context.Context, rawURL string) (*url.URL, error) {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return nil, fmt.Errorf("url is required")
	}
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" || parsed.Opaque != "" {
		return nil, fmt.Errorf("invalid url")
	}
	if parsed.User != nil {
		return nil, fmt.Errorf("userinfo urls are not allowed")
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return nil, fmt.Errorf("unsupported scheme %q", scheme)
	}
	if _, err := resolveAndVerifyPublicHost(ctx, parsed.Hostname()); err != nil {
		return nil, err
	}
	return parsed, nil
}

func isPublicAddr(addr netip.Addr) bool {
	if !addr.IsValid() || addr.IsLoopback() || addr.IsPrivate() ||
		addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() ||
		addr.IsMulticast() || addr.IsUnspecified() {
		return false
	}
	// Block CGNAT 100.64.0.0/10 and cloud metadata 169.254.169.254 explicitly.
	if addr.Is4() {
		cgnat := netip.MustParsePrefix("100.64.0.0/10")
		if cgnat.Contains(addr) {
			return false
		}
	}
	return true
}

func extractHTMLText(raw []byte) string {
	doc, err := html.Parse(strings.NewReader(string(raw)))
	if err != nil {
		return string(raw)
	}
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			switch n.Data {
			case "script", "style", "noscript", "svg":
				return
			case "p", "div", "br", "li", "h1", "h2", "h3", "h4", "h5", "h6", "tr":
				if b.Len() > 0 {
					b.WriteByte('\n')
				}
			}
		}
		if n.Type == html.TextNode {
			t := strings.Join(strings.Fields(n.Data), " ")
			if t != "" {
				if b.Len() > 0 && !strings.HasSuffix(b.String(), "\n") {
					b.WriteByte(' ')
				}
				b.WriteString(t)
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	return strings.TrimSpace(b.String())
}
