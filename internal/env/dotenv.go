package env

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const maxEnvSize = 4 << 20

var assignment = regexp.MustCompile("^[\t ]*(?:export[\t ]+)?([A-Za-z_][A-Za-z0-9_.-]*)[\t ]*=")

type document struct {
	values   map[string]string
	template string
}

func readDocument(path string) (document, error) {
	file, err := os.Open(path)
	if err != nil {
		return document{}, err
	}
	defer file.Close()

	contents, err := io.ReadAll(io.LimitReader(file, maxEnvSize+1))
	if err != nil {
		return document{}, err
	}
	if len(contents) > maxEnvSize {
		return document{}, fmt.Errorf("%s exceeds the %d MiB dotenv size limit", path, maxEnvSize>>20)
	}

	doc, err := parseDocument(string(contents))
	if err != nil {
		return document{}, fmt.Errorf("%s: %w", path, err)
	}
	return doc, nil
}

func parseDocument(contents string) (document, error) {
	doc := document{values: make(map[string]string)}
	var template strings.Builder
	if remainder, hasBOM := strings.CutPrefix(contents, "\uFEFF"); hasBOM {
		template.WriteString("\uFEFF")
		contents = remainder
	}

	lines := strings.SplitAfter(contents, "\n")
	for i := 0; i < len(lines); i++ {
		line, _ := splitLineEnding(lines[i])
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			template.WriteString(lines[i])
			continue
		}

		match := assignment.FindStringSubmatchIndex(line)
		if match == nil {
			return document{}, fmt.Errorf("line %d: expected a dotenv assignment or comment", i+1)
		}
		value, suffix, end, err := parseValue(lines, i, line[match[1]:])
		if err != nil {
			return document{}, fmt.Errorf("line %d: %w", i+1, err)
		}
		doc.values[line[match[2]:match[3]]] = value
		_, ending := splitLineEnding(lines[end])
		template.WriteString(line[:match[1]])
		template.WriteString("\"\"")
		if strings.HasPrefix(suffix, "#") {
			template.WriteByte(' ')
		}
		template.WriteString(suffix)
		template.WriteString(ending)
		i = end
	}
	doc.template = template.String()
	return doc, nil
}

func splitLineEnding(line string) (string, string) {
	if strings.HasSuffix(line, "\r\n") {
		return line[:len(line)-2], "\r\n"
	}
	if strings.HasSuffix(line, "\n") {
		return line[:len(line)-1], "\n"
	}
	return line, ""
}

func parseValue(lines []string, start int, remainder string) (value, suffix string, end int, err error) {
	trimmed := strings.TrimLeft(remainder, " \t")
	if trimmed == "" || (trimmed[0] != '"' && trimmed[0] != '\'' && trimmed[0] != '\x60') {
		for i := range remainder {
			if remainder[i] == '#' && (i == 0 || remainder[i-1] == ' ' || remainder[i-1] == '\t') {
				value := strings.TrimRight(remainder[:i], " \t")
				return strings.TrimSpace(value), remainder[len(value):], start, nil
			}
		}
		value := strings.TrimRight(remainder, " \t")
		return strings.TrimSpace(value), remainder[len(value):], start, nil
	}

	quote := trimmed[0]
	part := trimmed[1:]
	var quoted strings.Builder
	for i := start; i < len(lines); i++ {
		if i > start {
			part, _ = splitLineEnding(lines[i])
		}
		if closing := closingQuote(part, quote); closing >= 0 {
			quoted.WriteString(part[:closing])
			suffix := part[closing+1:]
			if tail := strings.TrimSpace(suffix); tail != "" && !strings.HasPrefix(tail, "#") {
				return "", "", i, fmt.Errorf("unexpected text after quoted value")
			}
			value := quoted.String()
			if quote == '"' {
				value = doubleQuoteEscapes.Replace(value)
			}
			return value, suffix, i, nil
		}
		quoted.WriteString(part)
		quoted.WriteByte('\n')
	}
	return "", "", start, fmt.Errorf("unterminated quoted value")
}

var doubleQuoteEscapes = strings.NewReplacer(
	"\\n", "\n", "\\r", "\r", "\\t", "\t", "\\\"", "\"", "\\\\", "\\",
)

func closingQuote(part string, quote byte) int {
	for i := 0; i < len(part); i++ {
		switch part[i] {
		case quote:
			return i
		case '\\':
			if quote == '"' {
				i++
			}
		}
	}
	return -1
}

// Sync replaces the example only after a complete template has been written.
func Sync(directory string) (string, error) {
	dir, err := absoluteDirectory(directory)
	if err != nil {
		return "", err
	}
	source := filepath.Join(dir, ".env")
	if err := requireRegular(source); err != nil {
		return "", err
	}
	doc, err := readDocument(source)
	if err != nil {
		return "", err
	}

	target := filepath.Join(dir, ".env.example")
	switch err := requireRegular(target); {
	case err == nil:
		current, err := readTemplate(target)
		if err != nil {
			return "", err
		}
		if string(current) == doc.template {
			return target, nil
		}
	case !os.IsNotExist(err):
		return "", err
	}

	file, err := os.CreateTemp(dir, ".tmp-envdesk-example-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(file.Name())
	if _, err := file.WriteString(doc.template); err != nil {
		file.Close()
		return "", err
	}
	if err := file.Sync(); err != nil {
		file.Close()
		return "", err
	}
	if err := file.Close(); err != nil {
		return "", err
	}
	if err := os.Rename(file.Name(), target); err != nil {
		return "", err
	}
	return target, nil
}

func readTemplate(path string) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return io.ReadAll(io.LimitReader(file, maxEnvSize+1))
}

func requireRegular(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s must be a regular file", path)
	}
	return nil
}
