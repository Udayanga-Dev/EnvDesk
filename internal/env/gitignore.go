package env

import (
	"bufio"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
)

type ignoreRule struct {
	pattern  []string
	base     int
	negated  bool
	anchored bool
	dirOnly  bool
}

type ignorePolicy struct {
	inRepo        bool
	parentIgnored bool
	directory     []string
	rules         []ignoreRule
}

func readIgnorePolicy(dir string) (ignorePolicy, error) {
	root := dir
	inRepo := false
	for candidate := dir; ; candidate = filepath.Dir(candidate) {
		_, err := os.Lstat(filepath.Join(candidate, ".git"))
		if err == nil {
			root = candidate
			inRepo = true
			break
		}
		if !os.IsNotExist(err) {
			return ignorePolicy{}, err
		}
		if filepath.Dir(candidate) == candidate {
			break
		}
	}
	relative, err := filepath.Rel(root, dir)
	if err != nil {
		return ignorePolicy{}, err
	}
	policy := ignorePolicy{inRepo: inRepo}
	if relative != "." {
		policy.directory = strings.Split(filepath.ToSlash(relative), "/")
	}

	current := root
	for depth := 0; ; depth++ {
		rules, err := readIgnoreFile(filepath.Join(current, ".gitignore"), depth)
		if err != nil {
			return ignorePolicy{}, err
		}
		policy.rules = append(policy.rules, rules...)
		if depth == len(policy.directory) {
			break
		}
		if rulesIgnore(policy.rules, policy.directory[:depth+1], true) {
			policy.parentIgnored = true
			break
		}
		current = filepath.Join(current, policy.directory[depth])
	}
	return policy, nil
}

func readIgnoreFile(filename string, base int) ([]ignoreRule, error) {
	info, err := os.Lstat(filename)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, nil
	}
	file, err := os.Open(filename)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	var rules []ignoreRule
	scanner := bufio.NewScanner(file)
	for line := 1; scanner.Scan(); line++ {
		pattern := scanner.Text()
		if line == 1 {
			pattern = strings.TrimPrefix(pattern, "\uFEFF")
		}
		pattern = trimPatternSpaces(pattern)
		if pattern == "" || strings.HasPrefix(pattern, "#") {
			continue
		}
		pattern, negated := strings.CutPrefix(pattern, "!")
		pattern, dirOnly := strings.CutSuffix(pattern, "/")
		pattern, rooted := strings.CutPrefix(pattern, "/")
		if pattern == "" {
			continue
		}
		parts := strings.Split(pattern, "/")
		for i, part := range parts {
			parts[i] = translateNegatedClass(part)
		}
		rules = append(rules, ignoreRule{
			pattern: parts, base: base, negated: negated, anchored: rooted || len(parts) > 1, dirOnly: dirOnly,
		})
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("%s: %w", filename, err)
	}
	return rules, nil
}

func trimPatternSpaces(pattern string) string {
	for len(pattern) > 0 && pattern[len(pattern)-1] == ' ' {
		i := len(pattern) - 2
		for i >= 0 && pattern[i] == '\\' {
			i--
		}
		if (len(pattern)-2-i)%2 == 1 {
			break
		}
		pattern = pattern[:len(pattern)-1]
	}
	return pattern
}

func translateNegatedClass(pattern string) string {
	if !strings.Contains(pattern, "[!") {
		return pattern
	}
	bytes := []byte(pattern)
	for i := 0; i+1 < len(bytes); i++ {
		switch {
		case bytes[i] == '\\':
			i++
		case bytes[i] == '[' && bytes[i+1] == '!':
			bytes[i+1] = '^'
		}
	}
	return string(bytes)
}

func (policy ignorePolicy) matches(name string) bool {
	if policy.parentIgnored {
		return true
	}
	parts := append(append([]string{}, policy.directory...), name)
	return rulesIgnore(policy.rules, parts, false)
}

func rulesIgnore(rules []ignoreRule, parts []string, directory bool) bool {
	ignored := false
	for _, rule := range rules {
		if rule.dirOnly && !directory {
			continue
		}
		relative := parts[rule.base:]
		if len(relative) == 0 {
			continue
		}
		matches := false
		if rule.anchored {
			matches = matchPath(rule.pattern, relative)
		} else {
			matches, _ = path.Match(rule.pattern[0], relative[len(relative)-1])
		}
		if matches {
			ignored = !rule.negated
		}
	}
	return ignored
}

func matchPath(pattern, parts []string) bool {
	type position struct{ pattern, part int }
	visited := make(map[position]bool)
	var match func(int, int) bool
	match = func(i, j int) bool {
		if i == len(pattern) {
			return j == len(parts)
		}
		state := position{i, j}
		if visited[state] {
			return false
		}
		visited[state] = true
		if pattern[i] == "**" {
			if i == len(pattern)-1 {
				return j < len(parts)
			}
			return match(i+1, j) || (j < len(parts) && match(i, j+1))
		}
		if j == len(parts) {
			return false
		}
		ok, _ := path.Match(pattern[i], parts[j])
		return ok && match(i+1, j+1)
	}
	return match(0, 0)
}
