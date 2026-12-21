package env

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func writeFixtures(t *testing.T, directory string, files map[string]string) {
	t.Helper()
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(directory, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDiff(t *testing.T) {
	dir := t.TempDir()
	writeFixtures(t, dir, map[string]string{
		".env":         "PORT=9000\nCACHE=\"\"\nEXTRA=on\n",
		".env.local":   "PORT=8000\n",
		".env.staging": "CACHE=enabled\nPORT=8080\n",
		".env.example": "CACHE=\"\"\nPORT=\"\"\n",
		"settings.env": "IGNORED=true\n",
	})
	report, err := Diff(dir)
	if err != nil {
		t.Fatal(err)
	}
	files := []string{".env", ".env.local", ".env.example", ".env.staging"}
	if report.Reference != ".env.example" || !reflect.DeepEqual(report.Files, files) {
		t.Fatalf("unexpected files %v and reference %q", report.Files, report.Reference)
	}
	want := map[string][]string{
		"CACHE": {Empty, Missing, Empty, Present},
		"EXTRA": {Present, Missing, Missing, Missing},
		"PORT":  {Present, Present, Empty, Present},
	}
	if len(report.Rows) != len(want) {
		t.Fatalf("rows = %v", report.Rows)
	}
	for _, row := range report.Rows {
		var statuses []string
		for _, cell := range row.Cells {
			statuses = append(statuses, cell.Status)
			if cell.Value != nil {
				t.Fatalf("diff disclosed a value for %s", row.Key)
			}
		}
		if !reflect.DeepEqual(statuses, want[row.Key]) {
			t.Errorf("%s = %v, want %v", row.Key, statuses, want[row.Key])
		}
	}
	drift := []Change{
		{File: ".env.local", Key: "CACHE", Status: Missing},
		{File: ".env", Key: "EXTRA", Status: "EXTRA"},
	}
	if !reflect.DeepEqual(report.Drift, drift) {
		t.Errorf("drift = %v, want %v", report.Drift, drift)
	}
}

func TestAuditSeveritiesAndMaskedJSON(t *testing.T) {
	dir := t.TempDir()
	writeFixtures(t, dir, map[string]string{
		".env":         "TOKEN=ghp_fixtureOnly\n",
		".env.local":   "PASSWORD=demo-only\n",
		".env.example": "TOKEN=sk-publicFixture\n",
		".gitignore":   ".env*\n!.env\n!.env.example\n",
	})
	report, err := Audit(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, finding := range report.Findings {
		got = append(got, finding.File+" "+finding.Code+" "+finding.Severity)
	}
	want := []string{
		".env unignored-env CRITICAL",
		".env.local secret WARNING",
		".env secret CRITICAL",
		".env.example secret CRITICAL",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("findings = %v, want %v", got, want)
	}
	data, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"ghp_fixtureOnly", "demo-only", "sk-publicFixture"} {
		if strings.Contains(string(data), secret) {
			t.Fatal("audit JSON disclosed an assignment value")
		}
	}
	visible, err := Audit(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	cell := visible.Rows[1].Cells[0]
	if cell.Value == nil || *cell.Value != "ghp_fixtureOnly" {
		t.Fatal("explicitly visible audit did not return the source value")
	}
}

func TestScopedIgnoreRules(t *testing.T) {
	root := t.TempDir()
	project := filepath.Join(root, "projects", "sample")
	for _, dir := range []string{filepath.Join(root, ".git"), project, filepath.Join(root, "blocked")} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	writeFixtures(t, root, map[string]string{".gitignore": "/.env\n**/.env.local\nprojects/*/.env.production\nblocked/\n!blocked/.env\n"})
	writeFixtures(t, project, map[string]string{".gitignore": "!.env.local\n/.env.[!x]taging\n"})
	policy, err := readIgnorePolicy(project)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]bool{
		".env": false, ".env.local": false, ".env.production": true, ".env.staging": true, ".env.xtaging": false,
	} {
		if got := policy.matches(name); got != want {
			t.Errorf("%s ignored = %t, want %t", name, got, want)
		}
	}
	blocked, err := readIgnorePolicy(filepath.Join(root, "blocked"))
	if err != nil {
		t.Fatal(err)
	}
	if !blocked.matches(".env") {
		t.Fatal("a child rule re-included a file in an excluded directory")
	}
}

func TestSyncPreservesCommentsAndRemovesValues(t *testing.T) {
	dir := t.TempDir()
	source := "\uFEFF# Service settings\r\n" +
		"export TOKEN = \"sk-fixture#suffix\"  # access\r\n" +
		"CERT='-----BEGIN PRIVATE KEY-----\r\nfixture-content\r\n-----END PRIVATE KEY-----' # signing\r\n" +
		"\r\nURL=https://localhost/path#anchor\r\nPORT=5000"
	want := "\uFEFF# Service settings\r\n" +
		"export TOKEN =\"\"  # access\r\n" +
		"CERT=\"\" # signing\r\n" +
		"\r\nURL=\"\"\r\nPORT=\"\""
	writeFixtures(t, dir, map[string]string{".env": source, ".env.example": "OLD_TOKEN=stale\n"})
	path, err := Sync(dir)
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Errorf("template = %q, want %q", got, want)
	}
	writeFixtures(t, dir, map[string]string{".env": "TOKEN=\"unfinished"})
	if _, err := Sync(dir); err == nil {
		t.Fatal("sync accepted an unterminated assignment")
	}
	after, err := os.ReadFile(path)
	if err != nil || string(after) != want {
		t.Fatal("failed sync changed the example")
	}
}

func TestAuditSkipsUnignoredEnvFindingOutsideRepoWithNoEnvFiles(t *testing.T) {
	nonRepo := t.TempDir()
	report, err := Audit(nonRepo, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Findings) != 0 {
		t.Fatalf("expected no findings for empty non-repo dir, got %v", report.Findings)
	}

	writeFixtures(t, nonRepo, map[string]string{".env.example": "PORT=3000\n"})
	report, err = Audit(nonRepo, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Findings) != 0 {
		t.Fatalf("expected no findings for non-repo dir with only .env.example, got %v", report.Findings)
	}

	repo := t.TempDir()
	if err := os.Mkdir(filepath.Join(repo, ".git"), 0700); err != nil {
		t.Fatal(err)
	}
	report, err = Audit(repo, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Findings) != 1 || report.Findings[0].Code != "unignored-env" || report.Findings[0].File != ".env" {
		t.Fatalf("expected unignored-env finding for .env in git repo, got %v", report.Findings)
	}
}
