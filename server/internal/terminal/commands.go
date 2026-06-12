// Package terminal implements a sandboxed, simulated shell. Filesystem commands
// (pwd/ls/cd) operate on the server's real runtime directory, so directories
// created via the resource-dir API actually appear here. Other commands return
// canned-but-plausible output. Dangerous commands are rejected upstream by the
// policy package before reaching Run.
package terminal

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Engine resolves and runs commands against per-server runtime sandboxes.
type Engine struct {
	runtimeDir string
}

// New returns a terminal engine rooted at runtimeDir.
func New(runtimeDir string) *Engine { return &Engine{runtimeDir: runtimeDir} }

// Result is the outcome of running one command.
type Result struct {
	Output  string `json:"output"`
	Cwd     string `json:"cwd"`
	IsError bool   `json:"isError"`
}

// Run executes command in the context of cwd (a virtual path like "~" or
// "~/releases") for a server, returning output and the (possibly changed) cwd.
func (t *Engine) Run(serverID, cwd, command string) Result {
	cmd := strings.TrimSpace(command)
	if cwd == "" {
		cwd = "~"
	}
	if cmd == "" {
		return Result{Output: "", Cwd: cwd}
	}
	fields := strings.Fields(cmd)
	name, args := fields[0], fields[1:]

	switch name {
	case "pwd":
		return Result{Output: cwd, Cwd: cwd}
	case "whoami":
		return Result{Output: "deploy", Cwd: cwd}
	case "echo":
		return Result{Output: strings.Join(args, " "), Cwd: cwd}
	case "clear":
		return Result{Output: "\x1bc", Cwd: cwd}
	case "help":
		return Result{Output: helpText, Cwd: cwd}
	case "ls":
		return t.ls(serverID, cwd, args)
	case "cd":
		return t.cd(serverID, cwd, args)
	case "git":
		return Result{Output: gitOutput(args), Cwd: cwd}
	case "npm", "pnpm", "yarn":
		return Result{Output: npmOutput(args), Cwd: cwd}
	case "pm2":
		return Result{Output: pm2Output(args), Cwd: cwd}
	default:
		return Result{Output: name + ": command not found", Cwd: cwd, IsError: true}
	}
}

func (t *Engine) realRoot(serverID string) string {
	return filepath.Join(t.runtimeDir, "servers", serverID)
}

// resolve turns a virtual target into a normalized virtual path (clamped to ~).
func resolve(cwd string, target string) string {
	var segs []string
	base := cwd
	if target == "" {
		return cwd
	}
	if strings.HasPrefix(target, "~") {
		base = "~"
		target = strings.TrimPrefix(target, "~")
	} else if strings.HasPrefix(target, "/") {
		base = "~"
	}
	segs = splitVirtual(base)
	for _, part := range strings.Split(target, "/") {
		switch part {
		case "", ".":
		case "..":
			if len(segs) > 0 {
				segs = segs[:len(segs)-1]
			}
		default:
			segs = append(segs, part)
		}
	}
	if len(segs) == 0 {
		return "~"
	}
	return "~/" + strings.Join(segs, "/")
}

func splitVirtual(p string) []string {
	p = strings.TrimPrefix(p, "~")
	p = strings.Trim(p, "/")
	if p == "" {
		return nil
	}
	return strings.Split(p, "/")
}

func (t *Engine) virtualToReal(serverID, virtual string) string {
	return filepath.Join(t.realRoot(serverID), filepath.Join(splitVirtual(virtual)...))
}

func (t *Engine) ls(serverID, cwd string, args []string) Result {
	target := cwd
	for _, a := range args {
		if !strings.HasPrefix(a, "-") {
			target = resolve(cwd, a)
			break
		}
	}
	real := t.virtualToReal(serverID, target)
	entries, err := os.ReadDir(real)
	if err != nil {
		if os.IsNotExist(err) {
			return Result{Output: "ls: " + target + ": No such file or directory", Cwd: cwd, IsError: true}
		}
		return Result{Output: "ls: " + err.Error(), Cwd: cwd, IsError: true}
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() {
			names = append(names, e.Name()+"/")
		} else {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	if len(names) == 0 {
		return Result{Output: "", Cwd: cwd}
	}
	return Result{Output: strings.Join(names, "  "), Cwd: cwd}
}

func (t *Engine) cd(serverID, cwd string, args []string) Result {
	if len(args) == 0 {
		return Result{Output: "", Cwd: "~"}
	}
	target := resolve(cwd, args[0])
	real := t.virtualToReal(serverID, target)
	info, err := os.Stat(real)
	if err != nil || !info.IsDir() {
		return Result{Output: "cd: " + args[0] + ": No such file or directory", Cwd: cwd, IsError: true}
	}
	return Result{Output: "", Cwd: target}
}

const helpText = `可用命令: pwd, ls, cd, git status, npm run build, pm2 status, whoami, echo, clear, help
（高危命令如 rm -rf / shutdown / reboot / chmod 777 会被安全策略拦截并记入审计）`

func gitOutput(args []string) string {
	if len(args) > 0 && args[0] == "status" {
		return "On branch main\nYour branch is up to date with 'origin/main'.\n\nnothing to commit, working tree clean"
	}
	if len(args) > 0 && args[0] == "log" {
		return "commit e4f5a6b (HEAD -> main, origin/main)\nAuthor: deploy <deploy@acme.io>\n\n    feat: latest changes on main"
	}
	return "usage: git status | git log"
}

func npmOutput(args []string) string {
	if len(args) >= 2 && args[0] == "run" && args[1] == "build" {
		return "> build\n> vite build\n\nvite v5.0.0 building for production...\n✓ 42 modules transformed.\ndist/index.html    0.46 kB\ndist/assets/index-4af2.js   142.31 kB │ gzip: 45.9 kB\n✓ built in 1.24s"
	}
	if len(args) >= 1 && args[0] == "install" {
		return "added 312 packages in 4s\n\n42 packages are looking for funding"
	}
	return "npm: 支持 'npm run build' 与 'npm install'"
}

func pm2Output(args []string) string {
	return "┌─────┬──────────────┬─────────┬─────────┬──────────┐\n" +
		"│ id  │ name         │ status  │ cpu     │ memory   │\n" +
		"├─────┼──────────────┼─────────┼─────────┼──────────┤\n" +
		"│ 0   │ shop-web     │ online  │ 0.2%    │ 86.4mb   │\n" +
		"│ 1   │ billing-svc  │ online  │ 0.1%    │ 64.0mb   │\n" +
		"└─────┴──────────────┴─────────┴─────────┴──────────┘"
}
