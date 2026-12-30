package shots

// The one way out of the browser, and of what installs an app.

import (
	"context"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

type proxy struct {
	port   int
	app    int
	images []string
	server *http.Server
	dial   func(ctx context.Context, network, address string) (net.Conn, error) // to a site; another one in the tests
	ctx    context.Context                                                      // over with the proxy, and with it every connection
	stop   context.CancelFunc

	mu      sync.Mutex
	refused []string
	tunnels sync.WaitGroup // they are no longer of the server
}

// app: 0 when there is none, as in a setup, and then this computer is nobody's.
func isAppHost(app int, host string) bool {
	return app != 0 && (host == "localhost" || host == "127.0.0.1" || host == "::1")
}

func isImage(images []string, host string) bool {
	return slices.ContainsFunc(images, func(i string) bool {
		if rest, any := strings.CutPrefix(i, "*"); any && strings.HasPrefix(rest, ".") {
			return strings.HasSuffix(host, rest)
		}
		return host == i
	})
}

func (p *proxy) refuse(origin string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !slices.Contains(p.refused, origin) {
		p.refused = append(p.refused, origin)
	}
}

func (p *proxy) refusals() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.refused)
}

// A name that is let through and leads to this computer, where the board is, goes nowhere.
func notThisMac(_, address string, _ syscall.RawConn) error {
	at, err := netip.ParseAddrPort(address)
	if ip := at.Addr().Unmap(); err == nil && (ip.IsLoopback() || ip.IsUnspecified() || ip.IsLinkLocalUnicast()) {
		err = errors.New("it is this computer")
	}
	return err
}

// Lets through the app, on its port, and the sites of its images, on theirs. All the rest is refused and written down.
func startProxy(app int, images []string) (*proxy, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	p := &proxy{port: l.Addr().(*net.TCPAddr).Port, app: app, images: images, dial: (&net.Dialer{Control: notThisMac}).DialContext}
	p.ctx, p.stop = context.WithCancel(context.Background())
	quiet := log.New(io.Discard, "", 0)
	at := net.JoinHostPort("localhost", strconv.Itoa(app))
	transport := &http.Transport{DisableCompression: true, DisableKeepAlives: true}
	forward := &httputil.ReverseProxy{
		Rewrite:       func(r *httputil.ProxyRequest) { r.Out.URL.Host, r.Out.Host = at, r.In.Host },
		Transport:     transport,
		FlushInterval: -1,
		ErrorLog:      quiet,
		ErrorHandler:  func(w http.ResponseWriter, _ *http.Request, _ error) { w.WriteHeader(http.StatusBadGateway) },
		// What the app answers may be anything.
		ModifyResponse: func(r *http.Response) error {
			if r.StatusCode < 100 {
				return errors.New("not a status")
			}
			return nil
		},
	}
	p.server = &http.Server{ErrorLog: quiet, ReadHeaderTimeout: time.Minute, BaseContext: func(net.Listener) context.Context { return p.ctx }}
	p.server.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodConnect {
			p.tunnel(w, r)
			return
		}
		u := r.URL
		if u.Scheme != "http" || !isAppHost(app, strings.ToLower(u.Hostname())) || u.Port() != strconv.Itoa(app) && (u.Port() != "" || app != 80) {
			origin := "an address that is not one"
			if u.Scheme != "" && u.Host != "" {
				origin = u.Scheme + "://" + hostOf(u)
			}
			p.refuse(origin)
			w.WriteHeader(http.StatusForbidden)
			return
		}
		forward.ServeHTTP(w, r)
	})
	p.also(l)
	return p, nil
}

// also has it answer there too. It is closed with the proxy.
func (p *proxy) also(l net.Listener) { p.tunnels.Go(func() { _ = p.server.Serve(l) }) }

func (p *proxy) tunnel(w http.ResponseWriter, r *http.Request) {
	p.mu.Lock()
	if p.ctx.Err() != nil {
		p.mu.Unlock()
		return
	}
	p.tunnels.Add(1)
	p.mu.Unlock()
	defer p.tunnels.Done()

	host, number, _ := net.SplitHostPort(r.RequestURI) // an IPv6 one has to be in brackets
	host = strings.ToLower(host)
	port, _ := strconv.Atoi(number)
	own := port == p.app && isAppHost(p.app, host)
	if !own && !(port == 443 && isImage(p.images, host)) {
		origin := "http://" + net.JoinHostPort(host, number)
		if port == 443 {
			origin = "https://" + strings.TrimSuffix(net.JoinHostPort(host, number), ":443")
		} else if port == 80 {
			origin = strings.TrimSuffix(origin, ":80")
		}
		p.refuse(origin)
		w.Header().Set("Connection", "close")
		w.WriteHeader(http.StatusForbidden)
		return
	}
	client, buffered, err := http.NewResponseController(w).Hijack()
	if err != nil {
		return
	}
	defer func() { _ = client.Close() }()
	dial := p.dial
	if own {
		host, dial = "localhost", (&net.Dialer{}).DialContext
	}
	dialing, done := context.WithTimeout(p.ctx, 30*time.Second)
	to, err := dial(dialing, "tcp", net.JoinHostPort(host, strconv.Itoa(port)))
	done()
	if err != nil {
		return
	}
	defer func() { _ = to.Close() }()
	defer context.AfterFunc(p.ctx, func() { _, _ = to.Close(), client.Close() })()
	if _, err := io.WriteString(client, "HTTP/1.1 200 OK\r\n\r\n"); err != nil {
		return
	}
	// When either side is over, so is the other.
	var both sync.WaitGroup
	for _, way := range []struct {
		into net.Conn
		from io.Reader
	}{{to, buffered.Reader}, {client, to}} {
		both.Go(func() {
			_, _ = io.Copy(way.into, way.from)
			_, _ = to.Close(), client.Close()
		})
	}
	both.Wait()
}

func (p *proxy) close() {
	p.mu.Lock()
	p.stop() // with the lock: no tunnel starts after this
	p.mu.Unlock()
	_ = p.server.Close()
	p.tunnels.Wait()
}
