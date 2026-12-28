package saweb

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/windhooked/HP859X_SA/pkg/analyzer"
)

// A recording is a text file with one JSON object per line: a header, then a line
// with settings each time they change, and a line for each sweep.
type (
	recordingHeader struct {
		Format   string            `json:"format"`
		Started  time.Time         `json:"started"`
		Label    string            `json:"label,omitempty"`
		Identity analyzer.Identity `json:"identity"`
	}
	recordingSettings struct {
		Settings analyzer.Settings `json:"settings"`
	}
	recordingSweep struct {
		TimeMs int64     `json:"t"`
		Levels []float64 `json:"levels"`
	}
)

const (
	recordingFormat = "hp859x-recording-1"
	recordingSuffix = ".jsonl"
)

// RecordingInProcess describes the recording being made.
type RecordingInProcess struct {
	Name   string `json:"name"`
	Since  int64  `json:"since"` // ms
	Sweeps int    `json:"sweeps"`
}

type recorder struct {
	f        *os.File
	w        *bufio.Writer
	settings *analyzer.Settings
	info     RecordingInProcess
	flushed  time.Time
}

var notInFileName = regexp.MustCompile(`[^A-Za-z0-9]+`)

func newRecorder(dataDir, label string, id analyzer.Identity) (*recorder, error) {
	dir := filepath.Join(dataDir, "recordings")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	now := time.Now()
	name := recordingName(now, label)
	f, err := os.OpenFile(filepath.Join(dir, name+recordingSuffix), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, err
	}
	r := &recorder{f: f, w: bufio.NewWriter(f), info: RecordingInProcess{Name: name, Since: now.UnixMilli()}}
	return r, r.line(recordingHeader{recordingFormat, now, label, id})
}

func recordingName(at time.Time, label string) string {
	name := at.Format("2006-01-02_150405")
	if s := strings.Trim(notInFileName.ReplaceAllString(label, "-"), "-"); s != "" {
		name += "_" + s[:min(len(s), 40)]
	}
	return name
}

func (r *recorder) line(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = r.w.Write(append(b, '\n'))
	return err
}

func (r *recorder) add(t *Trace) error {
	if r.settings == nil || *r.settings != t.Settings {
		if err := r.line(recordingSettings{t.Settings}); err != nil {
			return err
		}
		set := t.Settings
		r.settings = &set
	}
	if err := r.line(recordingSweep{t.TimeMs, t.Levels}); err != nil {
		return err
	}
	r.info.Sweeps++
	if time.Since(r.flushed) < time.Second {
		return nil
	}
	r.flushed = time.Now()
	return r.w.Flush()
}

func (r *recorder) progress() RecordingInProcess { return r.info }

func (r *recorder) close() error {
	return errors.Join(r.w.Flush(), r.f.Close())
}

// savedKinds are the things a user can save by name.
var savedKinds = []string{"limits", "references", "scans", "labels"}

// Names become file names, so they cannot start with a dot or hold a separator.
var savedName = regexp.MustCompile(`^[\pL\pN_(][\pL\pN_ .()+-]{0,79}$`)

var errNotFound = errors.New("not found")

// files keeps recordings and saved items in the data directory.
type files struct{ dir string }

// File describes a stored file.
type File struct {
	Name     string `json:"name"`
	Bytes    int64  `json:"bytes"`
	Modified int64  `json:"modified"` // ms
}

func (f files) path(kind, name string) (string, error) {
	suffix := ".json"
	switch {
	case kind == "recordings":
		suffix = recordingSuffix
	case kind == iqKind:
		suffix = iqSuffix
	case !slices.Contains(savedKinds, kind):
		return "", errNotFound
	}
	if name != "" && !savedName.MatchString(name) {
		return "", errors.New("a name has letters, digits, spaces and . ( ) + - _ only, at most 80")
	}
	return filepath.Join(f.dir, kind, name+suffix), nil
}

// list returns a kind's files, newest first.
func (f files) list(kind string) ([]File, error) {
	pattern, err := f.path(kind, "")
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(filepath.Dir(pattern))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	out := []File{}
	for _, d := range entries {
		name, ok := strings.CutSuffix(d.Name(), filepath.Base(pattern))
		info, err := d.Info()
		if !ok || err != nil || !savedName.MatchString(name) {
			continue
		}
		out = append(out, File{name, info.Size(), info.ModTime().UnixMilli()})
	}
	slices.SortFunc(out, func(a, b File) int { return int(b.Modified - a.Modified) })
	return out, nil
}

// save writes an item, replacing one of the same name in a single step.
func (f files) save(kind, name string, r io.Reader) error {
	path, err := f.path(kind, name)
	if err != nil {
		return err
	}
	b, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	if !json.Valid(b) {
		return errors.New("the item is not valid JSON")
	}
	return replaceFile(path, b)
}

// replaceFile writes a file in a single step.
func replaceFile(path string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".new-*")
	if err != nil {
		return err
	}
	_, err = tmp.Write(b)
	if err = errors.Join(err, tmp.Close()); err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		os.Remove(tmp.Name())
	}
	return err
}

func (f files) remove(kind, name string) error {
	path, err := f.path(kind, name)
	if err != nil {
		return err
	}
	if kind == iqKind {
		os.Remove(iqMetaPath(path))
	}
	if err := os.Remove(path); errors.Is(err, fs.ErrNotExist) {
		return errNotFound
	} else {
		return err
	}
}
