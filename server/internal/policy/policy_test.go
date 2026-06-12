package policy

import "testing"

func TestDangerousCommands(t *testing.T) {
	blocked := []string{
		"rm -rf /",
		"rm -fr .",
		"rm -r -f /var",
		"rm --recursive --force /tmp",
		"sudo rm -rf /",
		"  rm   -Rf   ~ ",
		"shutdown -h now",
		"poweroff",
		"halt",
		"reboot",
		"init 0",
		"init 6",
		"chmod 777 /etc/passwd",
		"chmod a+rwx secret.key",
		"sudo chmod 0777 /",
		"mkfs /dev/sda1",
		"dd if=/dev/zero of=/dev/sda",
	}
	for _, cmd := range blocked {
		if res := Check(cmd); !res.Blocked {
			t.Errorf("want blocked: %q", cmd)
		}
	}

	allowed := []string{
		"ls -la",
		"rm file.txt",        // not recursive+force
		"rm -r build",        // recursive but not force
		"rm -f file.txt",     // force but not recursive
		"git status",
		"npm run build",
		"pm2 status",
		"chmod 644 app.yaml",
		"echo rm -rf",        // echo of the string, command is echo
		"pwd",
		"",
	}
	for _, cmd := range allowed {
		if res := Check(cmd); res.Blocked {
			t.Errorf("want allowed: %q (rule %s)", cmd, res.Rule)
		}
	}
}
