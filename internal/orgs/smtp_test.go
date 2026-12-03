package orgs

import (
	"bufio"
	"net"
	"strings"
	"sync"
	"testing"
)

// mailbox is a stand-in mail server that keeps everything it is sent.
type mailbox struct {
	port string
	mu   sync.Mutex
	all  []string
}

func (b *mailbox) messages() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]string(nil), b.all...)
}

func newMailbox(t *testing.T) *mailbox {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	_, port, _ := net.SplitHostPort(l.Addr().String())
	b := &mailbox{port: port}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go b.serve(c)
		}
	}()
	return b
}

func (b *mailbox) serve(c net.Conn) {
	defer c.Close()
	r := bufio.NewReader(c)
	say := func(s string) { _, _ = c.Write([]byte(s + "\r\n")) }
	say("220 test")
	var envelope strings.Builder
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		verb := strings.ToUpper(strings.TrimSpace(line))
		switch {
		case strings.HasPrefix(verb, "EHLO"), strings.HasPrefix(verb, "HELO"):
			say("250 test")
		case strings.HasPrefix(verb, "DATA"):
			say("354 go on")
			var msg strings.Builder
			msg.WriteString(envelope.String())
			for {
				l, err := r.ReadString('\n')
				if err != nil {
					return
				}
				if strings.TrimRight(l, "\r\n") == "." {
					break
				}
				msg.WriteString(l)
			}
			b.mu.Lock()
			b.all = append(b.all, msg.String())
			b.mu.Unlock()
			envelope.Reset()
			say("250 kept")
		case strings.HasPrefix(verb, "QUIT"):
			say("221 bye")
			return
		default:
			if strings.HasPrefix(verb, "RCPT") {
				envelope.WriteString(line)
			}
			say("250 ok")
		}
	}
}
