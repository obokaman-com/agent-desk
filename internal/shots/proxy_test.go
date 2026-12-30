package shots

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"
)

// What the proxy says to a request written by hand: its status and its body.
func sends(t *testing.T, p *proxy, line string) (int, string) {
	t.Helper()
	c, err := net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(p.port))
	check(t, err)
	defer func() { _ = c.Close() }()
	check(t, c.SetDeadline(time.Now().Add(5*time.Second)))
	_, err = fmt.Fprintf(c, "%s HTTP/1.1\r\nHost: x\r\n\r\n", line)
	check(t, err)
	method, _, _ := strings.Cut(line, " ")
	r, err := http.ReadResponse(bufio.NewReader(c), &http.Request{Method: method})
	check(t, err)
	if method == http.MethodConnect {
		return r.StatusCode, ""
	}
	body, err := io.ReadAll(r.Body)
	check(t, err)
	return r.StatusCode, string(body)
}

func TestProxyLetsThroughOnlyTheAppAndItsImages(t *testing.T) {
	t.Parallel()
	app := serve(t, func(w http.ResponseWriter, r *http.Request) { _, _ = fmt.Fprintf(w, "app %s", r.URL.RequestURI()) })
	board := serve(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "board") })
	p, err := startProxy(app, []string{"img.example.org", "*.cdn.example.org"})
	check(t, err)
	status, body := sends(t, p, fmt.Sprintf("GET http://localhost:%d/a?b=1", app))
	equal(t, "the app", []any{status, body}, []any{200, "app /a?b=1"})
	for _, line := range []string{fmt.Sprintf("GET http://localhost:%d/", board), "GET http://img.example.org/x.png", "GET /x",
		fmt.Sprintf("CONNECT 127.0.0.1:%d", board), "CONNECT example.org:443", "CONNECT img.example.org:22",
		"CONNECT img.example.org.evil.example:443", "CONNECT cdn.example.org:443"} {
		status, body := sends(t, p, line)
		equal(t, line, []any{status, body}, []any{403, ""})
	}
	status, _ = sends(t, p, fmt.Sprintf("CONNECT localhost:%d", app))
	equal(t, "a tunnel to the app", status, 200)
	// One that stays open does not hold the proxy when it is closed.
	open, err := net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(p.port))
	check(t, err)
	defer func() { _ = open.Close() }()
	_, err = fmt.Fprintf(open, "CONNECT localhost:%d HTTP/1.1\r\nHost: x\r\n\r\n", app)
	check(t, err)
	_, err = open.Read(make([]byte, 64))
	check(t, err)
	closed := make(chan struct{})
	defer func() {
		go func() { p.close(); close(closed) }()
		select {
		case <-closed:
		case <-time.After(5 * time.Second):
			t.Error("the proxy does not close")
		}
	}()
	equal(t, "written down", p.refusals()[:5], []string{fmt.Sprintf("http://localhost:%d", board), "http://img.example.org",
		"an address that is not one", fmt.Sprintf("http://127.0.0.1:%d", board), "https://example.org"})
}

func TestANameThatLeadsToThisMacGoesNowhere(t *testing.T) {
	t.Parallel()
	for at, goes := range map[string]bool{"127.0.0.1:443": false, "[::1]:443": false, "[::ffff:127.0.0.1]:443": false, "0.0.0.0:443": false, "169.254.1.1:443": false,
		"93.184.216.34:443": true, "10.0.0.7:443": true} {
		equal(t, at, notThisMac("tcp", at, nil) == nil, goes)
	}
}

func TestAnAnswerThatIsNotHTTPIsAnErrorOfThePage(t *testing.T) {
	t.Parallel()
	l, err := net.Listen("tcp", "localhost:0")
	check(t, err)
	defer func() { _ = l.Close() }()
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			_, _ = c.Read(make([]byte, 4096))
			_, _ = io.WriteString(c, "HTTP/1.1 099 No\r\ncontent-length: 0\r\n\r\n")
			_ = c.Close()
		}
	}()
	port := l.Addr().(*net.TCPAddr).Port
	p, err := startProxy(port, nil)
	check(t, err)
	defer p.close()
	for range 2 {
		status, _ := sends(t, p, fmt.Sprintf("GET http://localhost:%d/", port))
		equal(t, "and it goes on", status, 502)
	}
}
