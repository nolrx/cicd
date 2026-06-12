package scanner

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// Detected is the outcome of inspecting a fixture repository.
type Detected struct {
	ProjectType  string         `json:"projectType"`
	BuildCommand string         `json:"buildCommand"`
	Branch       string         `json:"branch"`
	CommitSHA    string         `json:"commitSha"`
	CommitMsg    string         `json:"commitMsg"`
	Files        map[string]any `json:"files"`
}

// Detect inspects a fixture directory and infers project type + build command.
// Precedence: go.mod -> go, package.json -> node, Dockerfile -> docker,
// *.yaml/*.yml -> generic, else unknown. Returns an error if the dir is absent
// or empty (so a scan of a bad fixture fails, as the acceptance flow requires).
func Detect(fixtureDir string) (*Detected, error) {
	info, err := os.Stat(fixtureDir)
	if err != nil {
		return nil, err // missing fixture -> scan failed
	}
	if !info.IsDir() {
		return nil, &os.PathError{Op: "scan", Path: fixtureDir, Err: os.ErrInvalid}
	}

	entries, err := os.ReadDir(fixtureDir)
	if err != nil {
		return nil, err
	}

	files := map[string]any{}
	var yamls []string
	hasGoMod, hasPkg, hasDocker := false, false, false
	for _, e := range entries {
		name := e.Name()
		switch {
		case name == "go.mod":
			hasGoMod = true
			files["go.mod"] = true
		case name == "package.json":
			hasPkg = true
			files["package.json"] = true
		case name == "Dockerfile":
			hasDocker = true
			files["Dockerfile"] = true
		case strings.HasSuffix(name, ".yaml") || strings.HasSuffix(name, ".yml"):
			yamls = append(yamls, name)
		}
	}
	if len(yamls) > 0 {
		files["yaml"] = yamls
	}
	if len(entries) == 0 {
		return nil, &os.PathError{Op: "scan", Path: fixtureDir, Err: os.ErrInvalid}
	}

	d := &Detected{
		Branch:    "main",
		CommitSHA: randSHA(),
		CommitMsg: "feat: latest changes on main",
		Files:     files,
	}
	switch {
	case hasGoMod:
		d.ProjectType = "go"
		d.BuildCommand = "go build ./..."
	case hasPkg:
		d.ProjectType = "node"
		d.BuildCommand = detectNodeBuild(filepath.Join(fixtureDir, "package.json"))
	case hasDocker:
		d.ProjectType = "docker"
		d.BuildCommand = "docker build -t app ."
	case len(yamls) > 0:
		d.ProjectType = "generic"
		d.BuildCommand = "kubectl apply -f ."
	default:
		d.ProjectType = "unknown"
		d.BuildCommand = ""
	}
	return d, nil
}

// detectNodeBuild reads scripts.build from package.json, defaulting to npm run build.
func detectNodeBuild(pkgPath string) string {
	raw, err := os.ReadFile(pkgPath)
	if err != nil {
		return "npm run build"
	}
	var pkg struct {
		Scripts map[string]string `json:"scripts"`
	}
	if err := json.Unmarshal(raw, &pkg); err == nil {
		if _, ok := pkg.Scripts["build"]; ok {
			return "npm run build"
		}
	}
	return "npm install"
}

func randSHA() string {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "0000000"
	}
	return hex.EncodeToString(b[:])[:7]
}
