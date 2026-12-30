package claude

import (
	"fmt"
	"os"
	"slices"
	"testing"

	"agent-desk/internal/config"
)

// Only what is not as on a Mac: the rest is the same code.
func TestSettingsOnLinux(t *testing.T) {
	t.Parallel()
	equal(t, "root", TempRoot(), fmt.Sprintf("/tmp/ad-%d", os.Getuid()))
	temp, err := TaskTemp(TempRoot(), "dana/widgets", 7)
	check(t, err)
	repo := config.Repo{Name: "dana/widgets", Path: "/home/dana/widgets", Base: "main"}
	s := sessionSettings(repo, "/home/dana/.agent-desk/workspaces/widgets/7", nil, temp)
	files := s.Sandbox.Filesystem
	equal(t, "reads", files.AllowRead, []string{"/home/dana/.agent-desk/workspaces/widgets/7", "/home/dana/widgets/.git", temp})
	equal(t, "does not read", files.DenyRead, []string{"/home", "/var/home", "/root", "/media", "/mnt", "/run", "/tmp", "/var/tmp"})
	if slices.ContainsFunc(s.Env, func(m config.Member) bool { return m.Name == "SSL_CERT_FILE" }) {
		t.Error("the file with the certificates of a Mac is not here")
	}
	// Claude Code leaves there the socket by which a session gets to the sites of the repo. In /tmp, which is closed, it would get to none.
	if !slices.Contains(s.Env, config.Member{Name: "TMPDIR", Value: temp}) {
		t.Errorf("the temporary folder of the session: %v", s.Env)
	}
}

func TestHidesOnLinux(t *testing.T) {
	for path, want := range map[string]bool{
		"/home/dana/.agent-desk": true, "/root/.agent-desk": true, "/mnt/c/x": true, "/tmp/x": true, "/opt/x": false, "/homes/x": false, "/srv/x": false,
	} {
		if Hides(path) != want {
			t.Errorf("%s: %v", path, !want)
		}
	}
}
