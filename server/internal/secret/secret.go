// Package secret detects sensitive fields in yaml/env config content and masks
// them so plaintext is never returned except through the audited reveal path.
package secret

import (
	"regexp"
	"strings"
)

// Mask is the fixed-length placeholder shown instead of a secret value (fixed
// length so it doesn't leak the real value's length).
const Mask = "******"

var keyRe = regexp.MustCompile(`(?i)(password|passwd|secret|token|api[_-]?key|access[_-]?key|private[_-]?key|credential|auth|cert|salt|dsn|conn(ection)?[_-]?string)`)

// IsSecretKey reports whether a key name denotes a secret.
func IsSecretKey(key string) bool { return keyRe.MatchString(key) }

// Detect returns the dotted paths of secret fields in the content.
func Detect(content, format string) []string {
	if format == "env" {
		return detectEnv(content)
	}
	return detectYAML(content)
}

// MaskContent returns content with secret values replaced by Mask. A field is
// masked if its key looks secret OR its dotted path is in secretPaths.
func MaskContent(content, format string, secretPaths []string) string {
	set := toSet(secretPaths)
	if format == "env" {
		return maskEnv(content, set)
	}
	return maskYAML(content, set)
}

// RestoreMasked replaces any value that is still the literal Mask placeholder in
// content with the real value from prev (the previous plaintext version). This
// lets a client edit the masked view and save without destroying secrets.
func RestoreMasked(content, format, prev string) string {
	if format == "env" {
		prevVals := map[string]string{}
		for _, line := range strings.Split(prev, "\n") {
			if k, v, ok := splitEnv(line); ok {
				prevVals[k] = v
			}
		}
		lines := strings.Split(content, "\n")
		for i, line := range lines {
			if k, v, ok := splitEnv(line); ok && strings.TrimSpace(v) == Mask {
				if pv, exists := prevVals[k]; exists {
					lines[i] = k + "=" + pv
				}
			}
		}
		return strings.Join(lines, "\n")
	}

	prevVals := map[string]string{}
	walkYAML(prev, func(path, _, value string, _ int) string {
		if value != "" {
			prevVals[path] = value
		}
		return ""
	})
	lines := strings.Split(content, "\n")
	walkYAML(content, func(path, leaf, value string, idx int) string {
		if value == Mask {
			if pv, exists := prevVals[path]; exists {
				m := yamlLineRe.FindStringSubmatch(lines[idx])
				if m != nil {
					lines[idx] = m[1] + m[2] + ": " + pv
				}
			}
		}
		return ""
	})
	return strings.Join(lines, "\n")
}

// ---- env -----------------------------------------------------------------

func detectEnv(content string) []string {
	var paths []string
	for _, line := range strings.Split(content, "\n") {
		k, _, ok := splitEnv(line)
		if ok && IsSecretKey(k) {
			paths = append(paths, k)
		}
	}
	return paths
}

func maskEnv(content string, set map[string]bool) string {
	lines := strings.Split(content, "\n")
	for i, line := range lines {
		k, _, ok := splitEnv(line)
		if ok && (IsSecretKey(k) || set[k]) {
			lines[i] = k + "=" + Mask
		}
	}
	return strings.Join(lines, "\n")
}

// splitEnv parses "KEY=VALUE" (ignoring comments/blanks).
func splitEnv(line string) (key, val string, ok bool) {
	t := strings.TrimSpace(line)
	if t == "" || strings.HasPrefix(t, "#") {
		return "", "", false
	}
	i := strings.IndexByte(line, '=')
	if i < 0 {
		return "", "", false
	}
	return strings.TrimSpace(line[:i]), line[i+1:], true
}

// ---- yaml (indentation-based dotted paths; sufficient for flat/nested maps) --

var yamlLineRe = regexp.MustCompile(`^(\s*)([\w.\-]+):(.*)$`)

func detectYAML(content string) []string {
	var paths []string
	walkYAML(content, func(path, leaf, value string, _ int) string {
		if value != "" && IsSecretKey(leaf) {
			paths = append(paths, path)
		}
		return ""
	})
	return paths
}

func maskYAML(content string, set map[string]bool) string {
	lines := strings.Split(content, "\n")
	walkYAML(content, func(path, leaf, value string, idx int) string {
		if value != "" && (IsSecretKey(leaf) || set[path]) {
			m := yamlLineRe.FindStringSubmatch(lines[idx])
			if m != nil {
				lines[idx] = m[1] + m[2] + ": " + Mask
			}
		}
		return ""
	})
	return strings.Join(lines, "\n")
}

// walkYAML invokes fn for each "key: value" line with its dotted path.
func walkYAML(content string, fn func(path, leaf, value string, idx int) string) {
	type frame struct {
		indent int
		key    string
	}
	var stack []frame
	for idx, line := range strings.Split(content, "\n") {
		m := yamlLineRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		indent := len(m[1])
		leaf := m[2]
		value := strings.TrimSpace(m[3])
		for len(stack) > 0 && stack[len(stack)-1].indent >= indent {
			stack = stack[:len(stack)-1]
		}
		var b strings.Builder
		for _, f := range stack {
			b.WriteString(f.key)
			b.WriteByte('.')
		}
		b.WriteString(leaf)
		fn(b.String(), leaf, value, idx)
		if value == "" { // a parent key
			stack = append(stack, frame{indent: indent, key: leaf})
		}
	}
}

func toSet(xs []string) map[string]bool {
	m := make(map[string]bool, len(xs))
	for _, x := range xs {
		m[x] = true
	}
	return m
}
