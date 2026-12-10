package env

import (
	"math"
	"regexp"
	"strings"
)

var secretPatterns = []struct {
	signal string
	regexp *regexp.Regexp
}{
	{"sk- token", regexp.MustCompile("\\bsk-[A-Za-z0-9_-]+")},
	{"GitHub token", regexp.MustCompile("\\b(?:gh[pousr]_|github_pat_)[A-Za-z0-9_]+")},
	{"AWS access key", regexp.MustCompile("\\bAKIA[A-Z0-9]{4,}\\b")},
	{"database connection URL", regexp.MustCompile("(?i)\\b(?:postgres(?:ql)?|mysql)://[^\\s]+")},
	{"bearer token", regexp.MustCompile("(?i)\\bbearer[ \t]+[A-Za-z0-9_.~+/-]+")},
	{"private key header", regexp.MustCompile("-----BEGIN (?:[A-Z0-9]+ )*PRIVATE KEY-----")},
}

var (
	credentialKey = regexp.MustCompile("(?i)(?:^|[_.-])(?:password|passwd|secret|token|private[_.-]?key|api[_.-]?key|access[_.-]?key)$")
	entropyTokens = regexp.MustCompile("[a-zA-Z0-9_+=./-]{20,}")
	hexToken      = regexp.MustCompile("(?i)^[a-f0-9]{24,}$")
)

func secretSignals(key, value string) []string {
	value = strings.TrimSpace(value)
	switch strings.ToLower(value) {
	case "", "<redacted>", "redacted", "changeme", "change-me", "replace-me", "your_password_here":
		return nil
	}

	var signals []string
	for _, pattern := range secretPatterns {
		if pattern.regexp.MatchString(value) {
			signals = append(signals, pattern.signal)
		}
	}
	if credentialKey.MatchString(key) {
		signals = append(signals, "credential key")
	}
	for _, token := range entropyTokens.FindAllString(value, -1) {
		threshold := 4.0
		if hexToken.MatchString(token) {
			threshold = 3.5
		}
		if shannonEntropy(token) >= threshold {
			signals = append(signals, "high-entropy value")
			break
		}
	}
	return signals
}

func shannonEntropy(token string) float64 {
	var counts [256]int
	for i := 0; i < len(token); i++ {
		counts[token[i]]++
	}
	var entropy float64
	for _, count := range counts {
		if count != 0 {
			probability := float64(count) / float64(len(token))
			entropy -= probability * math.Log2(probability)
		}
	}
	return entropy
}
