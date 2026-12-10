package env

import (
	"slices"
	"testing"
)

func TestSecretSignals(t *testing.T) {
	tests := []struct {
		key, value, signal string
	}{
		{"VALUE", "sk-fixtureOnly", "sk- token"},
		{"VALUE", "ghp_fixtureOnly", "GitHub token"},
		{"VALUE", "AKIA00000000EXAMPLE0", "AWS access key"},
		{"VALUE", "postgres://fixture@localhost/local", "database connection URL"},
		{"VALUE", "mysql://fixture@localhost/local", "database connection URL"},
		{"VALUE", "Bearer demo.fixture", "bearer token"},
		{"VALUE", "-----BEGIN OPENSSH PRIVATE KEY-----", "private key header"},
		{"VALUE", "z9SA_2huQ8Y37kK1Xc0Njm6w", "high-entropy value"},
		{"VALUE", "014af83d076e25b9ff13e8ac498e6023", "high-entropy value"},
		{"DB_PASSWORD", "low-entropy", "credential key"},
		{"DB_PASSWORD", "<REDACTED>", ""},
		{"TOKEN", "", ""},
		{"PORT", "8080", ""},
		{"FLAG", "aaaaaaaaaaaaaaaaaaaaaaaa", ""},
	}
	for _, tt := range tests {
		t.Run(tt.key+"/"+tt.value, func(t *testing.T) {
			got := secretSignals(tt.key, tt.value)
			if tt.signal == "" {
				if len(got) != 0 {
					t.Errorf("unexpected signals %v", got)
				}
			} else if !slices.Contains(got, tt.signal) {
				t.Errorf("signals %v did not include %q", got, tt.signal)
			}
		})
	}
}
