package board

import (
	"crypto/rand"
	"fmt"
	"slices"
	"sync"
	"time"

	"agent-desk/internal/engine"
)

const (
	toConfirm = 3 * time.Second // for a page to say that it showed a notice. The page leaves one that is almost that old
	atTheEnd  = 2 * time.Second // for macOS, when the engine stops
)

// notice is one as the page reads it.
type notice struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Body  string `json:"body"`
	Kind  string `json:"kind"`
	Key   string `json:"key"`
	Sent  int64  `json:"sent"`
}

// notices tells the owner each thing once. A page that is open and takes them has a moment to say that it showed one. If it does not, or none is open,
// macOS shows it. Whoever takes one out of waiting decides, so there is exactly one.
type notices struct {
	mac func(title, body, key string) error
	log func(line string)

	mu      sync.Mutex
	pages   []chan notice // the newest one, which is asked, is the last
	waiting map[string]engine.Notice
	going   sync.WaitGroup // those that macOS is showing
}

func (n *notices) join() chan notice {
	n.mu.Lock()
	defer n.mu.Unlock()
	page := make(chan notice, 8)
	n.pages = append(n.pages, page)
	return page
}

func (n *notices) leave(page chan notice) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.pages = slices.DeleteFunc(n.pages, func(p chan notice) bool { return p == page })
}

func (n *notices) tell(what engine.Notice) {
	n.mu.Lock()
	defer n.mu.Unlock()
	id := rand.Text()
	for _, page := range slices.Backward(n.pages) {
		select {
		case page <- notice{id, what.Title, what.Text, what.Kind, what.Key, time.Now().UnixMilli()}:
			if n.waiting == nil {
				n.waiting = map[string]engine.Notice{}
			}
			n.waiting[id] = what
			time.AfterFunc(toConfirm, func() {
				n.mu.Lock()
				defer n.mu.Unlock()
				n.late(id)
			})
			return
		default: // it does not read
		}
	}
	n.show(what)
}

// confirm says whether a page showed that one in time.
func (n *notices) confirm(id string) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	_, is := n.waiting[id]
	delete(n.waiting, id)
	return is
}

// flush shows what is still waiting for a page, and ends when macOS has it, or soon.
func (n *notices) flush() {
	n.mu.Lock()
	for id := range n.waiting {
		n.late(id)
	}
	n.mu.Unlock()
	shown := make(chan struct{})
	go func() { n.going.Wait(); close(shown) }()
	select {
	case <-shown:
	case <-time.After(atTheEnd):
	}
}

// late and show are called with the lock.
func (n *notices) late(id string) {
	if what, is := n.waiting[id]; is {
		delete(n.waiting, id)
		n.show(what)
	}
}

func (n *notices) show(what engine.Notice) {
	n.going.Go(func() {
		if err := n.mac(what.Title, what.Text, what.Key); err != nil {
			n.log(fmt.Sprintf("Could not show the notification: %v", err))
		}
	})
}
