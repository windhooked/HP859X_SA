package saweb

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/windhooked/HP859X_SA/pkg/analyzer"
)

const (
	maxBody       = 32 << 20
	requestWait   = 2 * time.Minute // longer than the slowest sweep
	keepAlive     = 15 * time.Second
	streamTimeout = 10 * time.Second
)

// Handler serves the interface in ui and the API that it uses.
func Handler(e *Engine, ui fs.FS) http.Handler {
	store := files{e.cfg.DataDir}
	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/state", func(w http.ResponseWriter, r *http.Request) { reply(w, e.State()) })
	mux.HandleFunc("GET /api/events", e.stream)
	mux.HandleFunc("POST /api/settings", action(func(ctx context.Context, c analyzer.Change) error {
		return e.Apply(ctx, c)
	}))
	mux.HandleFunc("POST /api/run", action(func(_ context.Context, on bool) error {
		e.SetRunning(on)
		return nil
	}))
	mux.HandleFunc("POST /api/single", action(func(ctx context.Context, _ struct{}) error { return e.Single(ctx) }))
	mux.HandleFunc("POST /api/release", action(e.SetReleased))
	mux.HandleFunc("POST /api/scan", action(e.StartScan))
	mux.HandleFunc("DELETE /api/scan", action(func(context.Context, struct{}) error {
		e.CancelScan()
		return nil
	}))
	mux.HandleFunc("GET /api/scan", func(w http.ResponseWriter, r *http.Request) { reply(w, e.LastScan()) })
	mux.HandleFunc("POST /api/recording", action(func(_ context.Context, label string) error {
		return e.StartRecording(label)
	}))
	mux.HandleFunc("DELETE /api/recording", action(func(context.Context, struct{}) error { return e.StopRecording() }))

	mux.HandleFunc("POST /api/receiver", action(e.receiver.Change))
	mux.HandleFunc("POST /api/receiver/identify", action(e.receiver.Identify))
	mux.HandleFunc("DELETE /api/receiver/decoded", action(func(context.Context, struct{}) error {
		e.forgetDecoded()
		return nil
	}))
	mux.HandleFunc("GET /api/receiver/audio", e.receiver.audio)
	mux.HandleFunc("POST /api/receiver/recording", action(func(_ context.Context, label string) error {
		return e.receiver.StartRecording(label)
	}))
	mux.HandleFunc("DELETE /api/receiver/recording", action(func(context.Context, struct{}) error {
		return e.receiver.StopRecording()
	}))

	e.satellites.handle(mux)

	mux.HandleFunc("GET /api/files/{kind}", func(w http.ResponseWriter, r *http.Request) {
		list, err := store.list(r.PathValue("kind"))
		if err != nil {
			fail(w, err)
			return
		}
		reply(w, list)
	})
	mux.HandleFunc("GET /api/files/{kind}/{name}", func(w http.ResponseWriter, r *http.Request) {
		path, err := store.path(r.PathValue("kind"), r.PathValue("name"))
		if err != nil {
			fail(w, err)
			return
		}
		if r.PathValue("kind") == iqKind {
			if inUse(e.State(), iqKind, r.PathValue("name")) {
				fail(w, errInUse)
				return
			}
			sendIQ(w, path)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		http.ServeFile(w, r, path)
	})
	mux.HandleFunc("PUT /api/files/{kind}/{name}", func(w http.ResponseWriter, r *http.Request) {
		if !slices.Contains(savedKinds, r.PathValue("kind")) {
			fail(w, errNotFound)
			return
		}
		done(w, store.save(r.PathValue("kind"), r.PathValue("name"), http.MaxBytesReader(w, r.Body, maxBody)))
	})
	mux.HandleFunc("DELETE /api/files/{kind}/{name}", func(w http.ResponseWriter, r *http.Request) {
		if inUse(e.State(), r.PathValue("kind"), r.PathValue("name")) {
			fail(w, errInUse)
			return
		}
		done(w, store.remove(r.PathValue("kind"), r.PathValue("name")))
	})
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) { fail(w, errNotFound) })
	mux.Handle("/", static(ui))

	// Without these, any web page open in the user's browser could operate the
	// instrument.
	return knownHost(http.NewCrossOriginProtection().Handler(mux))
}

var errInUse = errors.New("this recording is still being made")

// inUse reports whether a file is a recording in process.
func inUse(s State, kind, name string) bool {
	switch kind {
	case "recordings":
		return s.Recording != nil && s.Recording.Name == name
	case iqKind:
		return s.Receiver != nil && s.Receiver.Recording != nil && s.Receiver.Recording.Name == name
	}
	return false
}

// action wraps a function whose argument is the JSON body.
func action[T any](do func(context.Context, T) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var v T
		d := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody))
		d.DisallowUnknownFields()
		if r.ContentLength != 0 {
			if err := d.Decode(&v); err != nil {
				fail(w, fmt.Errorf("bad request: %w", err))
				return
			}
		}
		ctx, cancel := context.WithTimeout(r.Context(), requestWait)
		defer cancel()
		done(w, do(ctx, v))
	}
}

func reply(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(v)
}

func done(w http.ResponseWriter, err error) {
	if err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func fail(w http.ResponseWriter, err error) {
	code := http.StatusBadRequest
	switch {
	case errors.Is(err, errNotFound):
		code = http.StatusNotFound
	case errors.Is(err, errOffline):
		code = http.StatusServiceUnavailable
	case errors.Is(err, errReleased), errors.Is(err, errScanning):
		code = http.StatusConflict
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
}

// stream sends the state, traces and scan parts as server-sent events.
func (e *Engine) stream(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	out := http.NewResponseController(w)
	send := func(event string, v any) error {
		b, err := json.Marshal(v)
		if err != nil {
			return err
		}
		out.SetWriteDeadline(time.Now().Add(streamTimeout))
		_, err = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, b)
		return err
	}
	s := e.subscribe()
	defer e.unsubscribe(s)
	tick := time.NewTicker(keepAlive)
	defer tick.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-tick.C:
			out.SetWriteDeadline(time.Now().Add(streamTimeout))
			if _, err := fmt.Fprint(w, ": still here\n\n"); err != nil {
				return
			}
		case <-s.wake:
			n := s.take()
			for _, p := range n.parts {
				if send("scan", p) != nil {
					return
				}
			}
			if n.state != nil && send("state", n.state) != nil {
				return
			}
			if n.trace != nil && send("trace", n.trace) != nil {
				return
			}
			if n.heard != nil && send("receiver", n.heard) != nil {
				return
			}
			if n.found != nil && send("digital", n.found) != nil {
				return
			}
			if n.said != nil && send("decoded", n.said) != nil {
				return
			}
		}
		if out.Flush() != nil {
			return
		}
	}
}

// audio sends the receiver's sound for as long as the page listens: 16-bit samples,
// low byte first, sdr.AudioRate of them a second.
func (r *Receiver) audio(w http.ResponseWriter, req *http.Request) {
	if r == nil {
		fail(w, errNoReceiver)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Cache-Control", "no-store")
	out := http.NewResponseController(w)
	l := r.listen()
	defer r.unlisten(l)
	for out.Flush() == nil {
		select {
		case <-req.Context().Done():
			return
		case sound := <-l.sound:
			out.SetWriteDeadline(time.Now().Add(streamTimeout))
			if _, err := w.Write(sound); err != nil {
				return
			}
		}
	}
}

// static serves the built interface.
func static(ui fs.FS) http.Handler {
	server := http.FileServerFS(ui)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := fs.Stat(ui, "index.html"); err != nil {
			http.Error(w, "The interface is not built. Run: make ui-build", http.StatusNotFound)
			return
		}
		if !strings.HasPrefix(r.URL.Path, "/_app/immutable/") {
			w.Header().Set("Cache-Control", "no-cache")
		}
		server.ServeHTTP(w, r)
	})
}

// knownHost refuses requests for a host name that is not this computer's. A web
// page could otherwise point its own name at this address and get in.
func knownHost(next http.Handler) http.Handler {
	computer, _ := os.Hostname()
	short, _, _ := strings.Cut(strings.ToLower(computer), ".")
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.Host)
		if err != nil {
			host = r.Host
		}
		host = strings.ToLower(strings.Trim(host, "[]"))
		first, _, _ := strings.Cut(host, ".")
		if net.ParseIP(host) == nil && host != "localhost" && (short == "" || first != short) {
			http.Error(w, "unknown host name", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}
