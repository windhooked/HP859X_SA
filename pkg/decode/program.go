package decode

import (
	"context"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// endWait is how long a program gets to end by itself.
const endWait = 2 * time.Second

// readWait is how long a program may leave samples unread before it is ended.
const readWait = 5 * time.Second

// program is a decoder that runs beside this one and reads samples from its input.
type program struct {
	cmd   *exec.Cmd
	in    io.WriteCloser
	said  lastWords
	stop  context.CancelFunc
	ended chan struct{}
}

// run starts a program; out gets what it prints and may be nil.
func run(path string, out io.Writer, args ...string) (*program, error) {
	ctx, stop := context.WithCancel(context.Background())
	p := &program{cmd: exec.CommandContext(ctx, path, args...), stop: stop, ended: make(chan struct{})}
	p.cmd.Stdout, p.cmd.Stderr, p.cmd.WaitDelay = out, &p.said, endWait
	in, err := p.cmd.StdinPipe()
	if err == nil {
		err = p.cmd.Start()
	}
	if err != nil {
		stop()
		return nil, err
	}
	p.in = in
	go func() {
		p.cmd.Wait()
		close(p.ended)
	}()
	return p, nil
}

func (p *program) Write(iq []byte) (int, error) {
	defer time.AfterFunc(readWait, p.stop).Stop()
	n, err := p.in.Write(iq)
	if err != nil {
		<-p.ended // it can say why until then
		return n, fmt.Errorf("%s ended: %s", p.cmd.Args[0], p.said.String())
	}
	return n, nil
}

// Close ends the program. It must also end a Write that waits for the program.
func (p *program) Close() error {
	p.in.Close()
	select {
	case <-p.ended:
	case <-time.After(endWait):
	}
	p.stop()
	<-p.ended
	return nil
}

// lastWords keeps the end of what a program says.
type lastWords struct {
	mu   sync.Mutex
	text string
}

func (l *lastWords) Write(b []byte) (int, error) {
	const most = 300
	l.mu.Lock()
	defer l.mu.Unlock()
	l.text += string(b)
	l.text = l.text[max(0, len(l.text)-most):]
	return len(b), nil
}

func (l *lastWords) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Join(strings.Fields(strings.ToValidUTF8(l.text, "")), " ")
}
