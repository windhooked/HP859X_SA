package decode

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// repeatWait is within what time the same message is a repetition. Many sensors send
// each reading several times.
const repeatWait = 2 * time.Second

func startSensors(s Settings, got func([]Message)) (Decoder, error) {
	path, err := find(Sensors)
	if err != nil {
		return nil, err
	}
	return run(path, &sensorLines{got: got},
		"-r", "cu8:-", "-s", fmt.Sprint(s.RateHz), "-f", fmt.Sprintf("%.0f", s.CenterHz),
		"-F", "json", "-M", "level", "-C", "si",
		// By itself it ignores what is more than 12 dB below full scale.
		"-Y", "autolevel")
}

// sensorLines reads what rtl_433 prints: a JSON object on each line.
type sensorLines struct {
	got  func([]Message)
	rest []byte
	last map[string]said
}

type said struct {
	data string
	at   time.Time
}

func (l *sensorLines) Write(b []byte) (int, error) {
	const longest = 1 << 16
	l.rest = append(l.rest, b...)
	var list []Message
	for {
		line, rest, found := bytes.Cut(l.rest, []byte("\n"))
		if !found {
			break
		}
		l.rest = rest
		if m, ok := readSensor(line); ok && !l.repeated(m) {
			list = append(list, m)
		}
	}
	if len(l.rest) > longest {
		l.rest = nil
	}
	if list != nil {
		l.got(list)
	}
	return len(b), nil
}

// perReception are the values that differ when a message is received again.
var perReception = []string{"time", "freq", "freq1", "freq2", "rssi", "snr", "noise"}

// repeated reports whether the same was said just before.
func (l *sensorLines) repeated(m Message) bool {
	var v map[string]json.RawMessage
	json.Unmarshal(m.Data, &v)
	for _, name := range perReception {
		delete(v, name)
	}
	data, _ := json.Marshal(v)
	now := time.Now()
	for k, s := range l.last {
		if now.Sub(s.at) > repeatWait {
			delete(l.last, k)
		}
	}
	key := m.Source
	before, ok := l.last[key]
	if l.last == nil {
		l.last = map[string]said{}
	}
	l.last[key] = said{string(data), now}
	return ok && before.data == string(data)
}

// readSensor reads one line. The values that name the sensor make its source.
func readSensor(line []byte) (Message, bool) {
	var v map[string]json.RawMessage
	if json.Unmarshal(line, &v) != nil || v["model"] == nil {
		return Message{}, false // it is about something else
	}
	delete(v, "time") // counts from the start of the stream
	var source []string
	for _, name := range []string{"model", "subtype", "id", "channel"} {
		if x, ok := v[name]; ok {
			source = append(source, strings.Trim(string(x), `"`))
		}
	}
	data, err := json.Marshal(v)
	return Message{Source: strings.Join(source, " "), Data: data}, err == nil
}
