// Package infra checks the deployment rules of the Dockerfile and compose.yml.
package infra

import (
	"encoding/json"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

type service struct {
	CapDrop     []string          `json:"cap_drop"`
	SecurityOpt []string          `json:"security_opt"`
	Restart     string            `json:"restart"`
	ReadOnly    bool              `json:"read_only"`
	Tmpfs       []string          `json:"tmpfs"`
	Networks    map[string]any    `json:"networks"`
	Environment map[string]string `json:"environment"`
	Ports       []struct {
		Target    int    `json:"target"`
		Published string `json:"published"`
	} `json:"ports"`
	Volumes []struct {
		Type   string `json:"type"`
		Source string `json:"source"`
		Target string `json:"target"`
	} `json:"volumes"`
}

type project struct {
	Services map[string]service `json:"services"`
	Networks map[string]struct {
		Internal bool `json:"internal"`
	} `json:"networks"`
}

func compose(t *testing.T) project {
	t.Helper()
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skip("docker is not installed")
	}
	cmd := exec.Command("docker", "compose", "-f", "../../compose.yml", "config", "--format", "json")
	cmd.Env = append(os.Environ(), "BLACKTRAIL_DB_OWNER_PASSWORD=owner-secret", "BLACKTRAIL_DB_APP_PASSWORD=app-secret", "BLACKTRAIL_ANSWER_KEY=unused")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("docker compose config: %v", err)
	}
	var p project
	if err := json.Unmarshal(out, &p); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestCompose(t *testing.T) {
	p := compose(t)
	if len(p.Services) != 2 {
		t.Fatalf("services = %d, want api and db", len(p.Services))
	}
	api, db := p.Services["api"], p.Services["db"]

	check := func(ok bool, rule string) {
		t.Helper()
		if !ok {
			t.Error(rule)
		}
	}
	check(api.ReadOnly, "api: root filesystem must be read only")
	check(len(api.Tmpfs) == 1 && strings.HasPrefix(api.Tmpfs[0], "/tmp"), "api: the only tmpfs is /tmp")
	check(len(api.Volumes) == 1 && api.Volumes[0].Type == "volume" && api.Volumes[0].Source == "blacktrail_uploads" && api.Volumes[0].Target == "/data",
		"api: the only volume is blacktrail_uploads on /data")
	check(slices.Equal(api.CapDrop, []string{"ALL"}), "api: cap_drop must be ALL")
	check(api.Restart == "always", "api: restart must be always")
	check(db.Restart == "unless-stopped", "db: restart must be unless-stopped")
	for name, s := range p.Services {
		check(slices.Contains(s.SecurityOpt, "no-new-privileges:true"), name+": no-new-privileges is missing")
	}
	check(len(api.Ports) == 1 && api.Ports[0].Published == "8000" && api.Ports[0].Target == 8000, "api: only 8000:8000 is published")
	check(len(db.Ports) == 0, "db: no port may be published")
	_, onBackend := db.Networks["backend"]
	check(onBackend && len(db.Networks) == 1, "db: only on the backend network")
	check(len(api.Networks) == 2, "api: on frontend and backend")
	check(p.Networks["backend"].Internal, "backend network must be internal")
	for key, value := range api.Environment {
		check(!strings.Contains(value, "owner-secret"), "api: the owner password is in "+key)
	}
}

func TestDockerfile(t *testing.T) {
	raw, err := os.ReadFile("../../Dockerfile")
	if err != nil {
		t.Fatal(err)
	}
	var stages [][]string
	for line := range strings.SplitSeq(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "FROM ") {
			if !strings.Contains(line, "@sha256:") {
				t.Errorf("image is not pinned: %s", line)
			}
			stages = append(stages, nil)
		}
		if len(stages) > 0 {
			stages[len(stages)-1] = append(stages[len(stages)-1], line)
		}
	}
	if len(stages) != 2 {
		t.Fatalf("stages = %d, want a build stage and a runtime stage", len(stages))
	}
	for i, stage := range stages {
		var users []string
		for _, line := range stage {
			if u, ok := strings.CutPrefix(line, "USER "); ok {
				users = append(users, u)
			}
		}
		if !slices.Equal(users, []string{"blacktrail"}) {
			t.Errorf("stage %d: USER = %v, want blacktrail", i+1, users)
		}
	}
	runtime := strings.Join(stages[1], "\n")
	if !strings.Contains(runtime, "distroless") || !strings.Contains(runtime, "HEALTHCHECK") {
		t.Error("the runtime stage must be distroless and have a HEALTHCHECK")
	}
}
