package infra

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// fakeDocker stands in for docker: it answers what the backup scripts ask and
// writes every call to $DOCKER_LOG with the compose files in use.
const fakeDocker = `#!/bin/sh
if [ "$1 ${2:-}" = "compose -p" ]; then shift 3; set -- compose "$@"; fi
printf '%s | COMPOSE_FILE=%s\n' "$*" "${COMPOSE_FILE:-}" >> "$DOCKER_LOG"
case "$*" in
  "compose ps -q api" | "compose ps -aq api") echo fakecontainer ;;
  inspect*) echo "$FAKE_HOST_IP " ;;
  *pg_dump*) echo dump ;;
  *"pg_restore --list"*) cat > /dev/null ;;
  *pg_restore*) cat > /dev/null ;;
  *psql*) echo 1 ;;
  "cp - "*) cat > /dev/null ;;
  cp*) tar -cf - -T /dev/null ;;
esac
exit 0
`

type stand struct {
	t    *testing.T
	root string // the project directory
	log  string
	env  []string
}

func newStand(t *testing.T, project string) *stand {
	t.Helper()
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh on this machine")
	}
	base := t.TempDir()
	s := &stand{t: t, root: filepath.Join(base, project), log: filepath.Join(base, "docker.log")}
	bin := filepath.Join(base, "bin")
	for _, dir := range []string{filepath.Join(s.root, "scripts"), filepath.Join(s.root, "backups"), bin} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"lib.sh", "backup.sh", "restore.sh", "restore-test.sh"} {
		text, err := os.ReadFile(filepath.Join("..", "..", "scripts", name))
		if err != nil {
			t.Fatal(err)
		}
		s.write(filepath.Join(s.root, "scripts", name), strings.ReplaceAll(string(text), "\r\n", "\n"))
	}
	s.write(filepath.Join(bin, "docker"), fakeDocker)
	s.env = append(os.Environ(),
		"PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"),
		"DOCKER_LOG="+filepath.ToSlash(s.log),
		"BACKUP_KEEP=2", "BACKUP_DIR=", "COMPOSE_FILE=", "FAKE_HOST_IP=0.0.0.0",
		// Two more guards: should the fake ever be missed, there is no daemon to
		// reach and the project is not the real one.
		"DOCKER_HOST=tcp://127.0.0.1:1", "BLACKTRAIL_PROJECT=blacktrail-scripttest")

	// The scripts remove volumes: they run only when "docker" is the fake.
	which := exec.Command("sh", "-c", "command -v docker")
	which.Env = s.env
	out, err := which.Output()
	if found := filepath.ToSlash(strings.TrimSpace(string(out))); err != nil || !strings.HasSuffix(found, filepath.Base(base)+"/bin/docker") {
		t.Skipf("the fake docker is not first on the path (found %q)", found)
	}
	return s
}

func (s *stand) write(path, text string) {
	s.t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o755); err != nil {
		s.t.Fatal(err)
	}
}

func (s *stand) run(script string, args ...string) string {
	s.t.Helper()
	cmd := exec.Command("sh", append([]string{"scripts/" + script}, args...)...)
	cmd.Dir, cmd.Env = s.root, s.env
	out, err := cmd.CombinedOutput()
	if err != nil {
		s.t.Fatalf("%s: %v\n%s", script, err, out)
	}
	return string(out)
}

func (s *stand) backups() []string {
	s.t.Helper()
	entries, err := os.ReadDir(filepath.Join(s.root, "backups"))
	if err != nil {
		s.t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func (s *stand) oldBackups(names ...string) {
	s.t.Helper()
	for _, n := range names {
		if err := os.MkdirAll(filepath.Join(s.root, "backups", n), 0o755); err != nil {
			s.t.Fatal(err)
		}
	}
}

func TestBackupKeepsTheNewestInAPathWithASpace(t *testing.T) {
	s := newStand(t, "my project")
	s.oldBackups("20200101T000000Z", "20200102T000000Z", "20200103T000000Z")
	s.run("backup.sh")

	got := s.backups()
	if len(got) != 2 || got[0] != "20200103T000000Z" {
		t.Errorf("BACKUP_KEEP=2 must leave the newest old one and the new one, got %v", got)
	}
}

func TestRestoreOfTheOldestBackupDoesNotRemoveIt(t *testing.T) {
	s := newStand(t, "project")
	s.run("backup.sh")
	made := s.backups()[0]
	const oldest = "20200101T000000Z"
	if err := os.Rename(filepath.Join(s.root, "backups", made), filepath.Join(s.root, "backups", oldest)); err != nil {
		t.Fatal(err)
	}
	s.oldBackups("20200102T000000Z") // the limit is reached: the safety backup makes three

	s.run("restore.sh", "backups/"+oldest, "--yes")

	if _, err := os.Stat(filepath.Join(s.root, "backups", oldest, "db.dump")); err != nil {
		t.Errorf("the restored backup is gone: %v (left: %v)", err, s.backups())
	}
}

func TestRestoreBehindAProxyKeepsTheOverride(t *testing.T) {
	for ip, want := range map[string]bool{"127.0.0.1": true, "0.0.0.0": false} {
		s := newStand(t, "project")
		s.env = append(s.env, "FAKE_HOST_IP="+ip)
		s.run("backup.sh")
		// The restore makes a safety backup named by the second. A fast machine
		// would make both in the same second, so the first one is given an old name.
		const old = "20200101T000000Z"
		if err := os.Rename(filepath.Join(s.root, "backups", s.backups()[0]), filepath.Join(s.root, "backups", old)); err != nil {
			t.Fatal(err)
		}
		s.run("restore.sh", "backups/"+old, "--yes")

		log, err := os.ReadFile(s.log)
		if err != nil {
			t.Fatal(err)
		}
		var create string
		for _, line := range strings.Split(string(log), "\n") {
			if strings.HasPrefix(line, "compose create api ") {
				create = line
			}
		}
		if got := strings.Contains(create, "compose.proxy.yml"); create == "" || got != want {
			t.Errorf("published on %s: the container was made with %q", ip, create)
		}
	}
}

// fail runs a script that must stop with an error and returns what it said.
func (s *stand) fail(script string, args ...string) string {
	s.t.Helper()
	cmd := exec.Command("sh", append([]string{"scripts/" + script}, args...)...)
	cmd.Dir, cmd.Env = s.root, s.env
	out, err := cmd.CombinedOutput()
	if err == nil {
		s.t.Fatalf("%s must have stopped:\n%s", script, out)
	}
	return string(out)
}

// restore-test.sh deletes the project it works in together with its volumes, so it
// must refuse every name that is not clearly its own, before it touches docker.
func TestRestoreTestRefusesProjectsThatAreNotItsOwn(t *testing.T) {
	s := newStand(t, "project")
	s.run("backup.sh")
	src := "backups/" + s.backups()[0]
	for _, name := range []string{"blacktrail", "backend", "student-portal", "x"} {
		if err := os.Remove(s.log); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		s.env = append(s.env, "BLACKTRAIL_TEST_PROJECT="+name)
		out := s.fail("restore-test.sh", src)
		if !strings.Contains(out, "restoretest") {
			t.Errorf("%s: no explanation: %s", name, out)
		}
		if log, _ := os.ReadFile(s.log); strings.Contains(string(log), "down") {
			t.Errorf("%s: docker was asked to remove something:\n%s", name, log)
		}
	}
}

func keyPrint(key, tail string) string {
	sum := sha256.Sum256([]byte("blacktrail-key:" + key + tail))
	return hex.EncodeToString(sum[:])[:16]
}

// Start.bat writes .env with CRLF and a server has LF: the same key is the same key.
// Backups made before that was fixed hold the fingerprint of the key and a CR.
func TestTheLineEndingOfEnvDoesNotChangeTheKeyOfABackup(t *testing.T) {
	const key = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	s := newStand(t, "project")
	// The safety copy of a restore is named by the second; this test is about the key.
	s.env = append(s.env, "BACKUP_SKIP_SAFETY=1")
	env := filepath.Join(s.root, ".env")
	if err := os.WriteFile(env, []byte("BLACKTRAIL_ANSWER_KEY="+key+"\r\nBLACKTRAIL_COOKIE_SECURE=false\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s.run("backup.sh")
	dir := filepath.Join(s.root, "backups", s.backups()[0])
	manifest, err := os.ReadFile(filepath.Join(dir, "manifest.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(manifest), "answer_key_fingerprint "+keyPrint(key, "")) {
		t.Fatalf("the fingerprint must not depend on the line ending:\n%s", manifest)
	}

	// The server has the same key with LF.
	if err := os.WriteFile(env, []byte("BLACKTRAIL_ANSWER_KEY="+key+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s.run("restore.sh", "backups/"+s.backups()[0], "--yes")

	// An older backup of this key, made on Windows.
	old := strings.Replace(string(manifest), keyPrint(key, ""), keyPrint(key, "\r"), 1)
	if err := os.WriteFile(filepath.Join(dir, "manifest.txt"), []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	s.run("restore.sh", "backups/"+filepath.Base(dir), "--yes")

	// Another key is still refused.
	other := strings.Replace(string(manifest), keyPrint(key, ""), keyPrint("fedcba", ""), 1)
	if err := os.WriteFile(filepath.Join(dir, "manifest.txt"), []byte(other), 0o644); err != nil {
		t.Fatal(err)
	}
	if out := s.fail("restore.sh", "backups/"+filepath.Base(dir), "--yes"); !strings.Contains(out, "not the key") {
		t.Errorf("another key: %s", out)
	}
}
