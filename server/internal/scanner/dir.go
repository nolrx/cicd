// Package scanner performs the real filesystem and fixture-repository inspection
// the console exposes: resource-directory check/create and git-fixture project
// detection. Nothing here touches a real remote — fixtures are local files.
package scanner

import "os"

// DirStatus is the result of checking a resource directory on disk.
type DirStatus string

const (
	DirPresent DirStatus = "present"
	DirMissing DirStatus = "missing"
	DirCreated DirStatus = "created"
	DirError   DirStatus = "error"
)

// CheckDir reports whether the absolute path exists and is a directory.
func CheckDir(abs string) (DirStatus, string) {
	info, err := os.Stat(abs)
	if err != nil {
		if os.IsNotExist(err) {
			return DirMissing, ""
		}
		return DirError, err.Error()
	}
	if !info.IsDir() {
		return DirError, "路径已存在但不是目录"
	}
	return DirPresent, ""
}

// CreateDir creates the directory (and parents). Returns DirCreated on success.
func CreateDir(abs string) (DirStatus, string) {
	if err := os.MkdirAll(abs, 0o755); err != nil {
		return DirError, err.Error()
	}
	return DirCreated, ""
}
