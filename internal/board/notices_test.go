package board

import (
	"bufio"
	"encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"agent-desk/internal/engine"
)

var question = engine.Notice{Title: "Needs you: widgets#7", Text: "Which one?", Kind: "needs-you", Key: "widgets#7"}

// Each notice is shown once: by the newest page that takes them and says that it did, or by macOS.
func TestNotices(t *testing.T) {
	const byMac = "Needs you: widgets#7: Which one? widgets#7"
	for _, x := range []struct {
		name string
		do   func(n *notices, pages []chan notice) // what the pages do
		wait time.Duration                         // until macOS shows it. -1: it does not
	}{
		{"no page is open", func(n *notices, pages []chan notice) { n.leave(pages[0]); n.leave(pages[1]) }, 0},
		{"the page shows it", nil, -1},
		{"the page says nothing", nil, 3 * time.Second},
		{"the newest page does not read, and the other one shows it", func(n *notices, pages []chan notice) {
			for len(pages[1]) < cap(pages[1]) {
				pages[1] <- notice{}
			}
		}, -1},
	} {
		t.Run(x.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				shown := make(chan string, 9)
				n := &notices{mac: func(title, body, key string) error { shown <- title + ": " + body + " " + key; return nil }}
				pages := []chan notice{n.join(), n.join()}
				if x.do != nil {
					x.do(n, pages)
				}
				n.tell(question)
				synctest.Wait()
				if (len(shown) == 1) != (x.wait == 0) {
					t.Errorf("at once macOS shows %d", len(shown))
				}
				var told []notice
				for _, page := range pages {
					for len(page) > 0 {
						if got := <-page; got.ID != "" {
							told = append(told, got)
						}
					}
				}
				if x.wait != 0 && (len(told) != 1 || told[0].Key != "widgets#7") {
					t.Fatalf("the pages are told %v", told)
				}
				if x.wait < 0 && (!n.confirm(told[0].ID) || n.confirm(told[0].ID)) {
					t.Error("a notice is confirmed once")
				}
				time.Sleep(max(x.wait, 0) + time.Millisecond)
				if x.wait > 0 && n.confirm(told[0].ID) {
					t.Error("it was confirmed too late")
				}
				time.Sleep(time.Minute)
				if x.wait < 0 && len(shown) != 0 || x.wait >= 0 && (len(shown) != 1 || <-shown != byMac) {
					t.Error("macOS shows something else")
				}
			})
		})
	}
}

// When the engine stops, what no page has said that it showed is shown by macOS. One that hangs does not hold it, and one that fails is only said.
func TestNoticesAtTheEnd(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		shown, log := make(chan bool, 9), make(chan string, 9)
		n := &notices{mac: func(string, string, string) error { shown <- true; return errors.New("not allowed") }, log: func(line string) { log <- line }}
		n.join()
		n.tell(question)
		n.tell(question)
		n.flush()
		if len(shown) != 2 || len(log) != 2 || !strings.Contains(<-log, "not allowed") {
			t.Errorf("macOS shows %d, and it says something else", len(shown))
		}
		n.mac = func(string, string, string) error { time.Sleep(time.Minute); return nil }
		n.tell(question)
		began := time.Now()
		if n.flush(); time.Since(began) != 2*time.Second {
			t.Errorf("it waits %v", time.Since(began))
		}
		time.Sleep(time.Hour)
		if len(shown) != 2 {
			t.Error("it is shown again")
		}
	})
}

func TestNoticeOnThePage(t *testing.T) {
	w := atDesk(t)
	w.Show([]byte(`{"n":1}`))
	plain, page := w.send("GET /events"), bufio.NewReader(w.send("GET /events?notices=1").Body)
	defer plain.Body.Close()
	event := func() string {
		var lines []string
		for {
			line, err := page.ReadString('\n')
			if err != nil {
				t.Fatal(err)
			}
			if line == "\n" {
				return strings.Join(lines, "")
			}
			lines = append(lines, line)
		}
	}
	event()
	w.Show([]byte(`{"n":2}`)) // the page has to know what it is about before it is told
	w.Tell(question)
	if got := event(); !strings.Contains(got, `data: {"n":2}`) {
		t.Fatalf("first it gets %q", got)
	}
	head, raw, _ := strings.Cut(event(), "\ndata: ")
	var got map[string]any
	if err := json.Unmarshal([]byte(raw), &got); err != nil || head != "event: notice" {
		t.Fatalf("%q %q: %v", head, raw, err)
	}
	sent, _ := got["sent"].(float64)
	if got["title"] != "Needs you: widgets#7" || got["body"] != "Which one?" || got["kind"] != "needs-you" || got["key"] != "widgets#7" || time.Since(time.UnixMilli(int64(sent))) > time.Minute {
		t.Errorf("the page is told %s", raw)
	}
	id := got["id"].(string)
	if _, body := w.post("/noticed", `{"id":"`+id+`"}`, w.from()...); body != `{"confirmed":true}` {
		t.Error(body)
	}
	if err := w.stop(); err != nil {
		t.Error(err)
	}
	if rest, _ := io.ReadAll(plain.Body); strings.Contains(string(rest), "notice") {
		t.Error("a page that takes no notices got one")
	}
	w.Flush()
	if w.mac != nil {
		t.Errorf("macOS shows %q too", w.mac)
	}
}

// A click on a notice of the app: the pages that are open show what it is about, and one that opens then does too. Only a program can ask: any page could.
func TestShow(t *testing.T) {
	w := atDesk(t)
	w.Show([]byte(`{"n":1}`))
	listen := func() (event func() string) {
		page := bufio.NewReader(w.send("GET /events").Body)
		return func() string {
			var lines []string
			for {
				line, err := page.ReadString('\n')
				if err != nil {
					t.Fatal(err)
				}
				if line == "\n" {
					return strings.Join(lines, "")
				}
				lines = append(lines, line)
			}
		}
	}
	open := listen()
	open()
	for _, from := range [][]string{{"Origin", "http://" + w.at}, {"Sec-Fetch-Site", "same-site"}} {
		if r := w.send("POST /show?key=other", from...); r.StatusCode != http.StatusForbidden {
			t.Errorf("a page got %d", r.StatusCode)
		}
	}
	if r := w.send("POST /show?key=dana%2Fwidgets%237"); r.StatusCode != http.StatusNoContent {
		t.Fatalf("the app got %d", r.StatusCode)
	}
	const want = "event: show\ndata: \"dana/widgets#7\"\n"
	if got := open(); got != want {
		t.Errorf("the page that is open gets %q", got)
	}
	then := listen()
	if first, got := then(), then(); !strings.Contains(first, `{"n":1}`) || got != want {
		t.Errorf("the one that opens gets %q and %q", first, got)
	}
	w.Show([]byte(`{"n":2}`))
	if got := open(); !strings.Contains(got, `{"n":2}`) {
		t.Errorf("it gets it again: %q", got)
	}
}
