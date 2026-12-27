package decode

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// aircraftEvery is how often to look for news. dump1090 writes them each second.
const aircraftEvery = 500 * time.Millisecond

// aircraft runs dump1090, which keeps a list of all aircraft in a file.
type aircraft struct {
	*program
	dir     string
	done    chan struct{}
	stopped chan struct{}
}

func startAircraft(got func([]Message)) (Decoder, error) {
	path, err := find(Aircraft)
	if err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "saweb-aircraft")
	if err != nil {
		return nil, err
	}
	p, err := run(path, nil, "--ifile", "-", "--iformat", "UC8", "--quiet", "--write-json", dir, "--write-json-every", "1")
	if err != nil {
		os.RemoveAll(dir)
		return nil, err
	}
	a := &aircraft{program: p, dir: dir, done: make(chan struct{}), stopped: make(chan struct{})}
	go a.watch(got)
	return a, nil
}

func (a *aircraft) watch(got func([]Message)) {
	defer close(a.stopped)
	tick := time.NewTicker(aircraftEvery)
	defer tick.Stop()
	news := aircraftNews{}
	for {
		select {
		case <-a.done:
			return
		case <-tick.C:
		}
		text, err := os.ReadFile(filepath.Join(a.dir, "aircraft.json"))
		if err != nil {
			continue // not yet
		}
		if list := news.read(text); list != nil {
			got(list)
		}
	}
}

func (a *aircraft) Close() error {
	close(a.done)
	<-a.stopped
	a.program.Close()
	return os.RemoveAll(a.dir)
}

// aircraftNews remembers how many messages each aircraft had sent.
type aircraftNews map[string]int

// read returns the aircraft that were heard since the last time.
func (n aircraftNews) read(text []byte) []Message {
	var v struct {
		Aircraft []json.RawMessage `json:"aircraft"`
	}
	if json.Unmarshal(text, &v) != nil {
		return nil
	}
	var list []Message
	there := map[string]bool{}
	for _, data := range v.Aircraft {
		var a struct {
			Hex      string `json:"hex"`
			Messages int    `json:"messages"`
		}
		if json.Unmarshal(data, &a) != nil || a.Hex == "" {
			continue
		}
		there[a.Hex] = true
		if n[a.Hex] != a.Messages {
			n[a.Hex] = a.Messages
			list = append(list, Message{Source: strings.ToUpper(a.Hex), Data: data})
		}
	}
	for hex := range n {
		if !there[hex] {
			delete(n, hex)
		}
	}
	return list
}
