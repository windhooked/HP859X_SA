package saweb

import (
	"archive/tar"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Recordings of the receiver's samples are in the SigMF format, which other radio
// programs read: a file with the samples and one in JSON that describes them.
const (
	iqKind       = "iq"
	iqSuffix     = ".sigmf-data"
	iqMetaSuffix = ".sigmf-meta"
	// maxIQBytes keeps a forgotten recording from filling the disk. It is about ten
	// minutes at the widest setting.
	maxIQBytes = 3_000_000_000
)

type (
	sigMF struct {
		Global      sigMFGlobal    `json:"global"`
		Captures    []sigMFCapture `json:"captures"`
		Annotations []struct{}     `json:"annotations"`
	}
	sigMFGlobal struct {
		Datatype    string `json:"core:datatype"`
		SampleRate  int    `json:"core:sample_rate"`
		Version     string `json:"core:version"`
		Description string `json:"core:description,omitempty"`
		Recorder    string `json:"core:recorder"`
		Hardware    string `json:"core:hw"`
	}
	sigMFCapture struct {
		SampleStart int64     `json:"core:sample_start"`
		FrequencyHz float64   `json:"core:frequency"`
		Time        time.Time `json:"core:datetime"`
	}
)

// IQInProcess describes the recording being made.
type IQInProcess struct {
	Name    string  `json:"name"`
	Seconds float64 `json:"seconds"`
	Bytes   int64   `json:"bytes"`
}

type iqRecorder struct {
	f     *os.File
	meta  sigMF
	info  IQInProcess
	limit int64
}

func newIQRecorder(dataDir, label string, rate int, tuner string) (*iqRecorder, error) {
	dir := filepath.Join(dataDir, iqKind)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	name := recordingName(time.Now(), label)
	f, err := os.OpenFile(filepath.Join(dir, name+iqSuffix), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, err
	}
	return &iqRecorder{f: f, limit: maxIQBytes, info: IQInProcess{Name: name}, meta: sigMF{
		Global: sigMFGlobal{
			Datatype: "cu8", SampleRate: rate, Version: "1.0.0", Description: label,
			Recorder: "saweb", Hardware: "RTL-SDR, " + tuner,
		},
		Captures: []sigMFCapture{}, Annotations: []struct{}{},
	}}, nil
}

// add writes samples of the band around centerHz.
func (r *iqRecorder) add(iq []byte, centerHz float64) error {
	if n := len(r.meta.Captures); n == 0 || r.meta.Captures[n-1].FrequencyHz != centerHz {
		r.meta.Captures = append(r.meta.Captures, sigMFCapture{r.info.Bytes / 2, centerHz, time.Now().UTC()})
		if err := r.describe(); err != nil {
			return err
		}
	}
	if r.info.Bytes+int64(len(iq)) > r.limit {
		return fmt.Errorf("it reached %.1f GB", float64(r.limit)/1e9)
	}
	n, err := r.f.Write(iq)
	r.info.Bytes += int64(n)
	r.info.Seconds = float64(r.info.Bytes) / 2 / float64(r.meta.Global.SampleRate)
	return err
}

func (r *iqRecorder) describe() error {
	b, err := json.MarshalIndent(r.meta, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(iqMetaPath(r.f.Name()), b, 0o644)
}

func (r *iqRecorder) close() error { return errors.Join(r.describe(), r.f.Close()) }

func iqMetaPath(data string) string { return strings.TrimSuffix(data, iqSuffix) + iqMetaSuffix }

// sendIQ sends a recording as one SigMF archive, which is a tar file.
func sendIQ(w http.ResponseWriter, data string) {
	name := strings.TrimSuffix(filepath.Base(data), iqSuffix)
	var parts []*os.File
	size := int64(0)
	for _, path := range []string{iqMetaPath(data), data} {
		f, err := os.Open(path)
		if err != nil {
			fail(w, errNotFound)
			return
		}
		defer f.Close()
		parts = append(parts, f)
	}
	const block = 512 // of a tar file; it ends with two empty ones
	for _, f := range parts {
		info, err := f.Stat()
		if err != nil {
			fail(w, err)
			return
		}
		size += block + (info.Size()+block-1)/block*block
	}
	w.Header().Set("Content-Type", "application/x-tar")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", name+".sigmf"))
	w.Header().Set("Content-Length", fmt.Sprint(size+2*block))
	t := tar.NewWriter(w)
	for _, f := range parts {
		info, err := f.Stat()
		if err != nil {
			return
		}
		h := &tar.Header{Name: name + "/" + filepath.Base(f.Name()), Mode: 0o644, Size: info.Size(), ModTime: info.ModTime()}
		if t.WriteHeader(h) != nil {
			return
		}
		if _, err := io.Copy(t, f); err != nil {
			return
		}
	}
	t.Close()
}
