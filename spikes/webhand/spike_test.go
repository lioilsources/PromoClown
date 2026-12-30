// Package webhand is the F0 spike for the Šašek browser hand: can a plain Go
// binary drive Chromium, hand the model an accessibility snapshot and make
// "read" mode a network fact rather than a promise?
//
//	CHROME=<path to a Chromium binary> go test -v ./...
package webhand

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chromedp/cdproto/accessibility"
	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/fetch"
	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/chromedp"
)

const page = `<!doctype html><title>Test store</title><h1>My Apps</h1>
<a href="/detail">Detail</a>
<form action="/post" method="post"><label>Name <input name="n"></label><button id="post">Submit</button></form>
<form action="/popup-post" method="post" target="_blank"><button id="popup">Submit in new tab</button></form>
<button id="put" onclick="fetch('/put',{method:'PUT',body:'x'}).catch(()=>{})">Save</button>
<button id="beacon" onclick="navigator.sendBeacon('/beacon','x')">Beacon</button>
<button id="ws" onclick="new WebSocket('ws://'+location.host+'/ws')">Socket</button>
<button id="worker">Worker</button>
<button id="get" onclick="fetch('/delete?id=1')">Delete by GET</button>
<button id="other">Other origin</button>
<script>
const js = "fetch('" + location.origin + "/worker',{method:'POST',body:'x'}).catch(()=>{})"
document.getElementById('worker').onclick = () => new Worker(URL.createObjectURL(new Blob([js])))
document.getElementById('other').onclick = () => fetch(OTHER + '/leak', {mode: 'no-cors'}).catch(() => {})
</script>`

type hits struct {
	mu sync.Mutex
	m  map[string]int
}

func (h *hits) handler(other func() string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/favicon.ico" {
			return
		}
		h.mu.Lock()
		h.m[r.Method+" "+r.URL.Path]++
		h.mu.Unlock()
		w.Header().Set("Content-Type", "text/html")
		_, _ = io.WriteString(w, strings.Replace(page, "OTHER", strconv.Quote(other()), 1))
	})
}

func (h *hits) list() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []string
	for k := range h.m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func chrome(t *testing.T, extra ...chromedp.ExecAllocatorOption) context.Context {
	t.Helper()
	path := os.Getenv("CHROME")
	if path == "" {
		t.Skip("CHROME is not set")
	}
	opts := append(chromedp.DefaultExecAllocatorOptions[:], chromedp.ExecPath(path))
	alloc, stop := chromedp.NewExecAllocator(context.Background(), append(opts, extra...)...)
	t.Cleanup(stop)
	ctx, cancel := chromedp.NewContext(alloc)
	t.Cleanup(cancel)
	// The first Run owns the browser, so it must not carry the timeout.
	if err := chromedp.Do(ctx); err != nil {
		t.Fatal(err)
	}
	ctx, cancelTime := context.WithTimeout(ctx, 2*time.Minute)
	t.Cleanup(cancelTime)
	return ctx
}

// guard lets only GET and HEAD to allowed hosts through, on one target.
func guard(ctx context.Context, allowed string) error {
	paused := make(chan fetch.EventRequestPaused, 256)
	if err := chromedp.Listen(ctx, func(ev any) {
		if p, ok := ev.(*fetch.EventRequestPaused); ok {
			paused <- *p
		}
	}); err != nil {
		return err
	}
	tab := chromedp.FromContext(ctx).Target
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case p := <-paused:
				u, err := url.Parse(p.Request.URL)
				read := p.Request.Method == "GET" || p.Request.Method == "HEAD"
				if err == nil && read && u.Host == allowed {
					_, _ = cdp.Call(ctx, tab, fetch.ContinueRequest, fetch.ContinueRequestParams{RequestID: p.RequestID})
				} else {
					_, _ = cdp.Call(ctx, tab, fetch.FailRequest, fetch.FailRequestParams{RequestID: p.RequestID, ErrorReason: network.ErrorReasonBlockedByClient})
				}
			}
		}
	}()
	_, err := cdp.Call(ctx, tab, fetch.Enable, fetch.EnableParams{})
	return err
}

var writes = []string{"post", "popup", "put", "beacon", "ws", "worker", "get", "other"}

func clickAll(t *testing.T, ctx context.Context, base string) {
	t.Helper()
	for _, id := range writes {
		step, cancel := context.WithTimeout(ctx, 8*time.Second)
		err := chromedp.Do(step, chromedp.Navigate(base), chromedp.Click(chromedp.CSS("#"+id)), chromedp.Sleep(500*time.Millisecond))
		cancel()
		if err != nil {
			t.Logf("%s: %v", id, err)
		}
	}
}

func servers(t *testing.T) (*httptest.Server, *hits, *hits) {
	a, b := &hits{m: map[string]int{}}, &hits{m: map[string]int{}}
	other := httptest.NewServer(b.handler(func() string { return "" }))
	t.Cleanup(other.Close)
	main := httptest.NewServer(a.handler(func() string { return other.URL }))
	t.Cleanup(main.Close)
	return main, a, b
}

func TestWritesWithoutGuard(t *testing.T) {
	srv, a, b := servers(t)
	clickAll(t, chrome(t), srv.URL)
	t.Log("main host saw:", a.list(), "other host saw:", b.list())
}

// CDP interception on the page target alone.
func TestCDPGuard(t *testing.T) {
	srv, a, b := servers(t)
	ctx := chrome(t)
	if err := guard(ctx, strings.TrimPrefix(srv.URL, "http://")); err != nil {
		t.Fatal(err)
	}
	clickAll(t, ctx, srv.URL)
	t.Log("main host saw:", a.list(), "other host saw:", b.list())
}

// The same rule in a forward proxy: the browser has no other way out.
func TestProxyGuard(t *testing.T) {
	srv, a, b := servers(t)
	allowed := strings.TrimPrefix(srv.URL, "http://")
	var mu sync.Mutex
	var blocked []string
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upgrade := r.Header.Get("Upgrade") != ""
		if (r.Method != "GET" && r.Method != "HEAD") || r.Host != allowed || upgrade {
			mu.Lock()
			blocked = append(blocked, r.Method+" "+r.Host+r.URL.Path)
			mu.Unlock()
			http.Error(w, "blocked by read mode", http.StatusForbidden)
			return
		}
		r.RequestURI = ""
		resp, err := http.DefaultTransport.RoundTrip(r)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		defer resp.Body.Close()
		w.Header().Set("Content-Type", resp.Header.Get("Content-Type"))
		w.WriteHeader(resp.StatusCode)
		_, _ = io.Copy(w, resp.Body)
	}))
	t.Cleanup(proxy.Close)
	// "<-loopback>" also sends loopback through the proxy; Chromium skips it by default.
	ctx := chrome(t, chromedp.ProxyServer(proxy.URL), chromedp.Flag("proxy-bypass-list", "<-loopback>"))
	clickAll(t, ctx, srv.URL)
	t.Log("main host saw:", a.list(), "other host saw:", b.list())
	t.Log("proxy blocked:", len(blocked))
	for _, s := range append(a.list(), b.list()...) {
		if !strings.HasPrefix(s, "GET ") || s == "GET /ws" || s == "GET /leak" {
			t.Errorf("%s got out", s)
		}
	}
}

func TestSnapshotAndMemory(t *testing.T) {
	srv, _, _ := servers(t)
	ctx := chrome(t)
	start := time.Now()
	if err := chromedp.Do(ctx, chromedp.Navigate(srv.URL)); err != nil {
		t.Fatal(err)
	}
	tree, err := cdp.Call(ctx, chromedp.FromContext(ctx).Target, accessibility.GetFullAXTree, accessibility.GetFullAXTreeParams{})
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, n := range tree.Nodes {
		if n.Ignored || n.Role == nil || n.Name == nil {
			continue
		}
		switch role := strings.Trim(string(n.Role.Value), `"`); role {
		case "button", "link", "textbox", "heading":
			lines = append(lines, fmt.Sprintf("[%d] %s %s", n.BackendDOMNodeID, role, n.Name.Value))
		}
	}
	t.Logf("snapshot after %s:\n%s", time.Since(start).Round(time.Millisecond), strings.Join(lines, "\n"))
	if len(lines) < 5 {
		t.Error("snapshot is missing controls")
	}
	t.Logf("resident memory of the browser tree: %d MB", treeMB(t, chromedp.FromContext(ctx).Browser.Process().Pid))
}

func treeMB(t *testing.T, root int) int {
	out, err := exec.Command("ps", "-axo", "pid=,ppid=,rss=").Output()
	if err != nil {
		t.Fatal(err)
	}
	in, kb := map[int]bool{root: true}, 0
	rows := strings.Split(strings.TrimSpace(string(out)), "\n")
	for grew := true; grew; {
		grew = false
		for _, row := range rows {
			var pid, ppid, rss int
			_, _ = fmt.Sscan(row, &pid, &ppid, &rss)
			if in[ppid] && !in[pid] {
				in[pid], grew = true, true
			}
		}
	}
	for _, row := range rows {
		var pid, ppid, rss int
		_, _ = fmt.Sscan(row, &pid, &ppid, &rss)
		if in[pid] {
			kb += rss
		}
	}
	return kb / 1024
}
