package rtltcp

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os/exec"
	"strings"
	"sync"
	"time"
)

const startTimeout = 10 * time.Second

// Start runs program, normally "rtl_tcp", for the receiver on this computer's USB
// and connects to it. Close ends the program.
func Start(program string) (*Client, error) {
	port, err := freePort()
	if err != nil {
		return nil, err
	}
	ctx, stop := context.WithCancel(context.Background())
	said := &lastLines{}
	cmd := exec.CommandContext(ctx, program, "-a", "127.0.0.1", "-p", port)
	cmd.Stdout, cmd.Stderr = said, said
	if err := cmd.Start(); err != nil {
		stop()
		return nil, fmt.Errorf("%w; install the RTL-SDR driver first", err)
	}
	ended := make(chan struct{})
	go func() {
		cmd.Wait()
		close(ended)
	}()
	for deadline := time.Now().Add(startTimeout); ; {
		conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", port), time.Second)
		if err == nil {
			var c *Client
			if c, err = newClient(conn); err == nil {
				c.stop = func() {
					stop()
					<-ended
				}
				return c, nil
			}
			conn.Close()
		}
		select {
		case <-ended:
			stop()
			return nil, fmt.Errorf("rtl_tcp ended: %s", said)
		case <-time.After(100 * time.Millisecond):
		}
		if time.Now().After(deadline) {
			stop()
			<-ended
			return nil, errors.Join(err, fmt.Errorf("rtl_tcp said: %s", said))
		}
	}
}

func freePort() (string, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	defer l.Close()
	_, port, err := net.SplitHostPort(l.Addr().String())
	return port, err
}

// lastLines keeps the end of what a program says.
type lastLines struct {
	mu   sync.Mutex
	text string
}

func (l *lastLines) Write(b []byte) (int, error) {
	const most = 300
	l.mu.Lock()
	defer l.mu.Unlock()
	l.text += string(b)
	l.text = l.text[max(0, len(l.text)-most):]
	return len(b), nil
}

func (l *lastLines) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Join(strings.Fields(l.text), " ")
}
