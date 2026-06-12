// Package policy decides whether a terminal command is dangerous and must be
// blocked. It normalizes the input (collapsing whitespace, stripping sudo/env
// prefixes) and flag-parses rm, so variants like "rm -fr", "rm -r -f" and
// "sudo rm -rf /" are all caught. Enforced for every role, including admin.
package policy

import "strings"

// Result describes a policy decision.
type Result struct {
	Blocked bool   `json:"blocked"`
	Rule    string `json:"rule,omitempty"`
	Message string `json:"message,omitempty"`
}

// Check evaluates a raw command line.
func Check(raw string) Result {
	tokens := strings.Fields(raw)
	// strip benign privilege/env prefixes
	for len(tokens) > 0 && (tokens[0] == "sudo" || tokens[0] == "env" || tokens[0] == "command") {
		tokens = tokens[1:]
	}
	if len(tokens) == 0 {
		return Result{}
	}
	cmd := tokens[0]
	args := tokens[1:]

	switch cmd {
	case "rm":
		if rmIsRecursiveForce(args) {
			return blocked("rm_rf", "递归强制删除（rm -rf）")
		}
	case "shutdown", "poweroff", "halt":
		return blocked("shutdown", "关闭主机（"+cmd+"）")
	case "reboot":
		return blocked("reboot", "重启主机（reboot）")
	case "init":
		if len(args) > 0 && (args[0] == "0" || args[0] == "6") {
			return blocked("init", "改变运行级别（init "+args[0]+"）")
		}
	case "mkfs", "dd":
		return blocked("disk", "磁盘级危险操作（"+cmd+"）")
	case "chmod":
		for _, a := range args {
			if a == "777" || a == "0777" || a == "a+rwx" || a == "ugo+rwx" {
				return blocked("chmod_777", "授予全权限（chmod "+a+"）")
			}
		}
	case ":":
		// fork bomb :(){ :|:& };:
		if strings.Contains(strings.ReplaceAll(raw, " ", ""), ":|:&") {
			return blocked("forkbomb", "疑似 fork 炸弹")
		}
	}
	return Result{}
}

// rmIsRecursiveForce reports whether rm's flags include both recursive and force.
func rmIsRecursiveForce(args []string) bool {
	recursive, force := false, false
	for _, a := range args {
		switch {
		case a == "--recursive":
			recursive = true
		case a == "--force":
			force = true
		case strings.HasPrefix(a, "--"):
			// other long flag, ignore
		case strings.HasPrefix(a, "-"):
			for _, c := range a[1:] {
				switch c {
				case 'r', 'R':
					recursive = true
				case 'f':
					force = true
				}
			}
		}
	}
	return recursive && force
}

func blocked(rule, what string) Result {
	return Result{Blocked: true, Rule: rule, Message: "高危命令已被安全策略拦截：" + what}
}
