package gateway

import (
	"compress/gzip"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/BrokenDreamStar/StarM-Edge/internal/model"
)

type hostEntry struct {
	rule    model.GatewayHost
	handler http.Handler
}

func buildRoute(rule model.GatewayHost, log *slog.Logger) (*hostEntry, error) {
	var handler http.Handler
	switch rule.RouteType {
	case "reverse_proxy":
		proxy, err := newReverseProxy(rule, log)
		if err != nil {
			return nil, err
		}
		handler = proxy
	case "static_site":
		static, err := newStaticHandler(rule, log)
		if err != nil {
			return nil, err
		}
		handler = static
	default:
		return nil, fmt.Errorf("unsupported route type %q", rule.RouteType)
	}
	return &hostEntry{rule: rule, handler: handler}, nil
}

func newReverseProxy(rule model.GatewayHost, log *slog.Logger) (*httputil.ReverseProxy, error) {
	target, err := url.Parse(rule.Target)
	if err != nil {
		return nil, fmt.Errorf("parse target %q: %w", rule.Target, err)
	}
	if target.Scheme == "" || target.Host == "" {
		return nil, fmt.Errorf("target %q must include scheme and host", rule.Target)
	}

	headers := map[string]string{}
	if strings.TrimSpace(rule.CustomHeaders) != "" {
		if err := json.Unmarshal([]byte(rule.CustomHeaders), &headers); err != nil {
			log.Warn("ignore invalid custom headers", "domain", rule.Domain, "error", err)
			headers = map[string]string{}
		}
	}

	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = http.ProxyFromEnvironment
	transport.TLSClientConfig = &tls.Config{
		// The rule explicitly opts into insecure upstream verification.
		InsecureSkipVerify: rule.SkipTLSVerify, //nolint:gosec
	}

	proxy := httputil.NewSingleHostReverseProxy(target)
	proxy.Transport = transport
	proxy.FlushInterval = -1
	originalDirector := proxy.Director
	proxy.Director = func(req *http.Request) {
		originalHost := req.Host
		originalDirector(req)
		req.Host = target.Host
		clientIP, _, err := net.SplitHostPort(req.RemoteAddr)
		if err != nil {
			clientIP = req.RemoteAddr
		}
		req.Header.Set("X-Real-IP", clientIP)
		req.Header.Set("X-Forwarded-Host", originalHost)
		if req.TLS != nil {
			req.Header.Set("X-Forwarded-Proto", "https")
		} else {
			req.Header.Set("X-Forwarded-Proto", "http")
		}
		if prior := req.Header.Get("X-Forwarded-For"); prior != "" {
			req.Header.Set("X-Forwarded-For", prior+", "+clientIP)
		} else {
			req.Header.Set("X-Forwarded-For", clientIP)
		}
		for key, value := range headers {
			req.Header.Set(key, value)
		}
	}
	proxy.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
		log.Error("upstream request failed", "domain", rule.Domain, "target", target.String(), "error", err)
		http.Error(w, "bad gateway", http.StatusBadGateway)
	}
	return proxy, nil
}

func newStaticHandler(rule model.GatewayHost, log *slog.Logger) (http.Handler, error) {
	root, err := filepath.Abs(rule.Target)
	if err != nil {
		return nil, fmt.Errorf("resolve static root %q: %w", rule.Target, err)
	}
	info, err := os.Stat(root)
	if err != nil {
		return nil, fmt.Errorf("stat static root %q: %w", root, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("static root %q is not a directory", root)
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		clean := path.Clean("/" + r.URL.Path)
		rel := strings.TrimPrefix(clean, "/")
		full := filepath.Join(root, filepath.FromSlash(rel))
		prefix := root
		if !strings.HasSuffix(prefix, string(os.PathSeparator)) {
			prefix += string(os.PathSeparator)
		}
		if full != root && !strings.HasPrefix(full, prefix) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}

		fileInfo, err := os.Stat(full)
		if err == nil && fileInfo.IsDir() {
			full = filepath.Join(full, "index.html")
			fileInfo, err = os.Stat(full)
		}
		if err != nil || fileInfo.IsDir() {
			if !rule.StaticSPA {
				http.NotFound(w, r)
				return
			}
			full = filepath.Join(root, "index.html")
			fileInfo, err = os.Stat(full)
			if err != nil {
				http.NotFound(w, r)
				return
			}
		}

		file, err := os.Open(full)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer file.Close()

		contentType := mime.TypeByExtension(filepath.Ext(full))
		if contentType == "" {
			contentType = "application/octet-stream"
		}
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("Last-Modified", fileInfo.ModTime().UTC().Format(http.TimeFormat))

		useGzip := rule.CompressGzip &&
			strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") &&
			compressible(contentType)
		if useGzip {
			w.Header().Set("Content-Encoding", "gzip")
			w.Header().Set("Vary", "Accept-Encoding")
			w.Header().Del("Content-Length")
		} else {
			w.Header().Set("Content-Length", strconv.FormatInt(fileInfo.Size(), 10))
		}
		if r.Method == http.MethodHead {
			return
		}

		writer := io.Writer(w)
		var gz *gzip.Writer
		if useGzip {
			gz = gzip.NewWriter(w)
			defer gz.Close()
			writer = gz
		}
		if _, err := io.Copy(writer, file); err != nil {
			log.Debug("stream static file", "path", full, "error", err)
		}
	}), nil
}

func compressible(contentType string) bool {
	base := strings.ToLower(strings.TrimSpace(strings.Split(contentType, ";")[0]))
	switch base {
	case "text/html", "text/css", "text/plain", "text/xml", "text/javascript",
		"application/javascript", "application/json", "application/xml",
		"application/manifest+json", "image/svg+xml":
		return true
	default:
		return false
	}
}

// normalizeHost strips a port and lowercases the host.
func normalizeHost(raw string) string {
	host := strings.TrimSpace(raw)
	if host == "" {
		return ""
	}
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	} else if strings.Count(host, ":") == 1 {
		host = strings.SplitN(host, ":", 2)[0]
	}
	return strings.TrimSuffix(strings.ToLower(host), ".")
}
