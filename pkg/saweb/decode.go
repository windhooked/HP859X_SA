package saweb

import (
	"time"

	"github.com/windhooked/HP859X_SA/pkg/decode"
)

// decodedKept is how many decoded messages the server keeps for pages that open later.
const decodedKept = 500

// Decoded is a message that was decoded.
type Decoded struct {
	TimeMs int64       `json:"t"`
	Kind   decode.Kind `json:"kind"`
	decode.Message
}

func (s ReceiverSettings) decoding() decode.Settings {
	d := decode.Settings{Kind: s.Decode, RateHz: s.RateHz}
	switch s.Decode {
	case decode.Sensors:
		d.CenterHz = s.CenterHz
	case decode.Pagers:
		d.OffsetHz = s.ListenHz - s.CenterHz
	}
	return d // without what does not matter, so that changing that restarts nothing
}

// decode decodes pieces until there are no more. When the decoder fails it waits for
// other settings.
func (r *Receiver) decode(pieces <-chan piece) {
	var (
		d  decode.Decoder
		of decode.Settings
	)
	stop := func() {
		if d != nil {
			d.Close()
			d = nil
		}
	}
	defer func() { stop() }()
	for p := range pieces {
		if is := p.set.decoding(); is != of {
			stop()
			of = is
			r.decodeProblem("")
			if is.Kind == "" {
				continue
			}
			var err error
			if d, err = decode.Start(is, func(m []decode.Message) { r.engine.addDecoded(is.Kind, m) }); err != nil {
				d = nil
				r.decodeProblem(err.Error())
			}
		}
		if d == nil {
			continue
		}
		if _, err := d.Write(p.iq); err != nil {
			stop()
			r.decodeProblem(err.Error())
		}
	}
}

// decodeProblem tells the user what is wrong with the decoding; empty for nothing.
func (r *Receiver) decodeProblem(text string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.state.DecodeError != text {
		r.state.DecodeError = text
		r.publish()
	}
}

func (s *subscriber) putDecoded(list []Decoded) {
	if len(list) == 0 {
		return
	}
	s.put(func() {
		s.said = append(s.said, list...)
		s.said = s.said[max(0, len(s.said)-decodedKept):]
	})
}

// addDecoded passes messages on and keeps the last ones.
func (e *Engine) addDecoded(kind decode.Kind, messages []decode.Message) {
	now := time.Now().UnixMilli()
	list := make([]Decoded, len(messages))
	for i, m := range messages {
		list[i] = Decoded{now, kind, m}
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.decoded = append(e.decoded, list...)
	e.decoded = e.decoded[max(0, len(e.decoded)-decodedKept):]
	for s := range e.subs {
		s.putDecoded(list)
	}
}

func (e *Engine) forgetDecoded() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.decoded = nil
}
