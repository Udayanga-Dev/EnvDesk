package env

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const (
	Present = "PRESENT"
	Missing = "MISSING"
	Empty   = "EMPTY"
)

var standardFiles = []string{".env", ".env.local", ".env.development", ".env.production", ".env.example"}

type Cell struct {
	Status string  `json:"status"`
	Value  *string `json:"value,omitempty"`
}

type Row struct {
	Key   string `json:"key"`
	Cells []Cell `json:"cells"`
}

type Change struct {
	File   string `json:"file"`
	Key    string `json:"key"`
	Status string `json:"status"`
}

type Matrix struct {
	Directory string   `json:"directory"`
	Files     []string `json:"files"`
	Reference string   `json:"reference"`
	Rows      []Row    `json:"rows"`
	Drift     []Change `json:"drift"`
}

type IgnoreStatus struct {
	File    string `json:"file"`
	Ignored bool   `json:"ignored"`
	Exists  bool   `json:"exists"`
}

type Finding struct {
	Code     string   `json:"code"`
	Severity string   `json:"severity"`
	File     string   `json:"file"`
	Key      string   `json:"key,omitempty"`
	Signals  []string `json:"signals,omitempty"`
}

type Report struct {
	Matrix
	Ignore   []IgnoreStatus `json:"ignore"`
	Findings []Finding      `json:"findings"`
}

// Diff compares the discovered files without reading Git ignore policy.
func Diff(directory string) (Matrix, error) {
	matrix, _, err := loadMatrix(directory, false)
	return matrix, err
}

// Audit compares dotenv files and reports exposure indicators without values by default.
func Audit(directory string, includeValues bool) (Report, error) {
	matrix, values, err := loadMatrix(directory, includeValues)
	if err != nil {
		return Report{}, err
	}
	ignore, err := readIgnorePolicy(matrix.Directory)
	if err != nil {
		return Report{}, err
	}
	report := Report{Matrix: matrix, Ignore: []IgnoreStatus{}, Findings: []Finding{}}
	names := orderedNames(append(slices.Clone(standardFiles), matrix.Files...))
	ignored := make(map[string]bool, len(names))
	for _, name := range names {
		_, exists := values[name]
		ignored[name] = ignore.matches(name)
		report.Ignore = append(report.Ignore, IgnoreStatus{File: name, Exists: exists, Ignored: ignored[name]})
		if !ignored[name] && name != ".env.example" && (exists || (name == ".env" && ignore.inRepo)) {
			report.Findings = append(report.Findings, Finding{Code: "unignored-env", Severity: "CRITICAL", File: name})
		}
	}
	for _, row := range matrix.Rows {
		for _, file := range matrix.Files {
			signals := secretSignals(row.Key, values[file][row.Key])
			if len(signals) == 0 {
				continue
			}
			severity := "WARNING"
			if !ignored[file] || file == ".env.example" {
				severity = "CRITICAL"
			}
			report.Findings = append(report.Findings, Finding{
				Code: "secret", Severity: severity, File: file, Key: row.Key, Signals: signals,
			})
		}
	}
	return report, nil
}

func loadMatrix(directory string, includeValues bool) (Matrix, map[string]map[string]string, error) {
	dir, err := absoluteDirectory(directory)
	if err != nil {
		return Matrix{}, nil, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return Matrix{}, nil, err
	}
	values := make(map[string]map[string]string)
	keys := make(map[string]struct{})
	names := []string{}
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasPrefix(name, ".env") || !entry.Type().IsRegular() {
			continue
		}
		doc, err := readDocument(filepath.Join(dir, name))
		if err != nil {
			return Matrix{}, nil, err
		}
		names = append(names, name)
		values[name] = doc.values
		for key := range doc.values {
			keys[key] = struct{}{}
		}
	}
	matrix := Matrix{Directory: dir, Files: orderedNames(names), Rows: []Row{}, Drift: []Change{}}
	if len(matrix.Files) == 0 {
		return matrix, values, nil
	}
	matrix.Reference = matrix.Files[0]
	if _, ok := values[".env.example"]; ok {
		matrix.Reference = ".env.example"
	}

	sortedKeys := make([]string, 0, len(keys))
	for key := range keys {
		sortedKeys = append(sortedKeys, key)
	}
	slices.Sort(sortedKeys)
	for _, key := range sortedKeys {
		row := Row{Key: key, Cells: make([]Cell, 0, len(matrix.Files))}
		_, inReference := values[matrix.Reference][key]
		for _, file := range matrix.Files {
			value, exists := values[file][key]
			cell := Cell{Status: Missing}
			if exists {
				cell.Status = Present
				if value == "" {
					cell.Status = Empty
				}
				if includeValues {
					cell.Value = &value
				}
			}
			if inReference && !exists {
				matrix.Drift = append(matrix.Drift, Change{File: file, Key: key, Status: Missing})
			} else if !inReference && exists {
				matrix.Drift = append(matrix.Drift, Change{File: file, Key: key, Status: "EXTRA"})
			}
			row.Cells = append(row.Cells, cell)
		}
		matrix.Rows = append(matrix.Rows, row)
	}
	return matrix, values, nil
}

func orderedNames(names []string) []string {
	present := make(map[string]bool, len(names))
	for _, name := range names {
		present[name] = true
	}
	ordered := make([]string, 0, len(present))
	for _, name := range standardFiles {
		if present[name] {
			ordered = append(ordered, name)
			delete(present, name)
		}
	}
	extra := make([]string, 0, len(present))
	for name := range present {
		extra = append(extra, name)
	}
	slices.Sort(extra)
	return append(ordered, extra...)
}

func absoluteDirectory(directory string) (string, error) {
	abs, err := filepath.Abs(directory)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(abs)
}

func (finding Finding) String() string {
	if finding.Code == "unignored-env" {
		return fmt.Sprintf("%s %s is not covered by .gitignore", finding.Severity, finding.File)
	}
	return fmt.Sprintf("%s %s %s: %s", finding.Severity, finding.File, finding.Key, strings.Join(finding.Signals, ", "))
}
