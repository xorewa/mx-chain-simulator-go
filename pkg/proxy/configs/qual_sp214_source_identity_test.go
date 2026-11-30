package configs

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func qualSP214Git(root string, args ...string) ([]byte, error) {
	argv := append([]string{"-c", "protocol.allow=never", "-C", root}, args...)
	cmd := exec.Command("git", argv...)
	cmd.Env = append(os.Environ(), "GIT_NO_LAZY_FETCH=1")
	return cmd.Output()
}

func qualSP214CheckCommit(root, pin string, clean bool) error {
	if !filepath.IsAbs(root) || len(pin) != 40 {
		return fmt.Errorf("exact source path/full commit required: %s", root)
	}
	head, err := qualSP214Git(root, "rev-parse", "HEAD")
	if err != nil || strings.TrimSpace(string(head)) != pin {
		return fmt.Errorf("source identity changed: %s %s %v", root, head, err)
	}
	if clean {
		dirty, e := qualSP214Git(root, "status", "--porcelain", "--untracked-files=all")
		if e != nil || len(dirty) != 0 {
			return fmt.Errorf("source differs from pinned commit: %s %s %v", root, dirty, e)
		}
	}
	return nil
}
