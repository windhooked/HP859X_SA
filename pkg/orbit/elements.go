// Package orbit predicts where satellites in low orbits are, when they pass a place
// on the ground, and how far their motion moves their signals.
package orbit

import (
	"encoding/json"
	"fmt"
	"io"
	"time"
)

// Elements describe an orbit, with the names that the CCSDS standard (OMM) and
// CelesTrak give them. Angles are in degrees.
type Elements struct {
	Name         string  `json:"OBJECT_NAME"`
	Number       int     `json:"NORAD_CAT_ID"`
	Epoch        Time    `json:"EPOCH"`
	MeanMotion   float64 `json:"MEAN_MOTION"` // turns a day
	Eccentricity float64 `json:"ECCENTRICITY"`
	Inclination  float64 `json:"INCLINATION"`
	Node         float64 `json:"RA_OF_ASC_NODE"`
	Pericenter   float64 `json:"ARG_OF_PERICENTER"`
	MeanAnomaly  float64 `json:"MEAN_ANOMALY"`
	Drag         float64 `json:"BSTAR"`
}

// Time is a UTC time that OMM writes without a zone.
type Time struct{ time.Time }

const omm = "2006-01-02T15:04:05.999999"

func (t Time) MarshalJSON() ([]byte, error) { return json.Marshal(t.UTC().Format(omm)) }

func (t *Time) UnmarshalJSON(b []byte) error {
	var s string
	err := json.Unmarshal(b, &s)
	if err == nil {
		t.Time, err = time.Parse(omm, s)
	}
	return err
}

// Read reads a list of elements in JSON.
func Read(r io.Reader) ([]Elements, error) {
	var list []Elements
	if err := json.NewDecoder(r).Decode(&list); err != nil {
		return nil, fmt.Errorf("the orbits are not readable: %w", err)
	}
	return list, nil
}
