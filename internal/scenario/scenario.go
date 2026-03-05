package scenario

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"
)

// Definition describes a scenario file executed by `apictl scenario run`.
type Definition struct {
	Name            string            `json:"name,omitempty"`
	Profile         string            `json:"profile,omitempty"`
	BaseURL         string            `json:"base_url,omitempty"`
	Timeout         string            `json:"timeout,omitempty"`
	Headers         map[string]string `json:"headers,omitempty"`
	Query           map[string]string `json:"query,omitempty"`
	ContinueOnError bool              `json:"continue_on_error,omitempty"`
	Steps           []Step            `json:"steps"`
}

// Step is one API request in a scenario.
type Step struct {
	Name         string            `json:"name,omitempty"`
	Method       string            `json:"method"`
	Path         string            `json:"path"`
	Headers      map[string]string `json:"headers,omitempty"`
	Query        map[string]string `json:"query,omitempty"`
	Body         string            `json:"body,omitempty"`
	BodyFile     string            `json:"body_file,omitempty"`
	Timeout      string            `json:"timeout,omitempty"`
	ExpectStatus int               `json:"expect_status,omitempty"`
}

// Load reads and validates a JSON scenario file.
func Load(path string) (*Definition, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read scenario file %q: %w", path, err)
	}

	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()

	def := &Definition{}
	if err := dec.Decode(def); err != nil {
		return nil, fmt.Errorf("parse scenario file %q: %w", path, err)
	}

	if err := def.Validate(); err != nil {
		return nil, fmt.Errorf("invalid scenario file %q: %w", path, err)
	}

	return def, nil
}

// Validate performs structural and semantic checks on scenario input.
func (d *Definition) Validate() error {
	d.Name = strings.TrimSpace(d.Name)
	d.Profile = strings.TrimSpace(d.Profile)
	d.BaseURL = strings.TrimRight(strings.TrimSpace(d.BaseURL), "/")
	d.Timeout = strings.TrimSpace(d.Timeout)

	if d.Timeout != "" {
		if _, err := time.ParseDuration(d.Timeout); err != nil {
			return fmt.Errorf("invalid timeout %q: %w", d.Timeout, err)
		}
	}

	if len(d.Steps) == 0 {
		return fmt.Errorf("at least one step is required")
	}

	for i := range d.Steps {
		step := &d.Steps[i]
		step.Name = strings.TrimSpace(step.Name)
		step.Method = strings.ToUpper(strings.TrimSpace(step.Method))
		step.Path = strings.TrimSpace(step.Path)
		step.Body = strings.TrimSpace(step.Body)
		step.BodyFile = strings.TrimSpace(step.BodyFile)
		step.Timeout = strings.TrimSpace(step.Timeout)

		idx := i + 1
		if step.Method == "" {
			return fmt.Errorf("step %d: method is required", idx)
		}
		if step.Path == "" {
			return fmt.Errorf("step %d: path is required", idx)
		}
		if step.Body != "" && step.BodyFile != "" {
			return fmt.Errorf("step %d: body and body_file are mutually exclusive", idx)
		}
		if step.Timeout != "" {
			if _, err := time.ParseDuration(step.Timeout); err != nil {
				return fmt.Errorf("step %d: invalid timeout %q: %w", idx, step.Timeout, err)
			}
		}
		if step.ExpectStatus != 0 && (step.ExpectStatus < 100 || step.ExpectStatus > 599) {
			return fmt.Errorf("step %d: expect_status must be between 100 and 599", idx)
		}
	}

	return nil
}
