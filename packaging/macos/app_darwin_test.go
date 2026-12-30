// Package macos has the tests of the app for macOS: it is made in a folder of the test, and neither registered nor opened.
package macos

import (
	"bytes"
	"encoding/json"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const fakeEngine = "#!/bin/sh\n"

func put(t *testing.T, path, text string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func says(t *testing.T, name string, args ...string) string {
	t.Helper()
	out, err := exec.CommandContext(t.Context(), name, args...).CombinedOutput()
	if err != nil {
		t.Fatalf("%s: %v\n%s", name, err, out)
	}
	return string(out)
}

func build(t *testing.T, out, engine string, env ...string) (string, error) {
	t.Helper()
	c := exec.CommandContext(t.Context(), "./app.sh", out)
	c.Env = append(os.Environ(), append([]string{"AGENT_DESK_ENGINE=" + engine, "MACOS_SIGN_IDENTITY=-", "VERSION=1.2.3"}, env...)...)
	said, err := c.CombinedOutput()
	return string(said), err
}

func TestApp(t *testing.T) {
	t.Parallel()
	out := filepath.Join(t.TempDir(), "o'ut dir")
	engine := put(t, filepath.Join(t.TempDir(), "engine"), fakeEngine)
	if said, err := build(t, out, engine); err != nil {
		t.Fatal(err, said)
	}
	app := filepath.Join(out, "Agent Desk.app")
	says(t, "codesign", "--verify", "--strict", "--deep", app)

	var info map[string]any
	if err := json.Unmarshal([]byte(says(t, "plutil", "-convert", "json", "-o", "-", filepath.Join(app, "Contents/Info.plist"))), &info); err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]any{"CFBundleIdentifier": "app.agent-desk", "CFBundleShortVersionString": "1.2.3", "LSUIElement": true, "CFBundleIconFile": "desk"} {
		if info[key] != want {
			t.Errorf("%s is %v", key, info[key])
		}
	}
	urls, _ := json.Marshal(info["CFBundleURLTypes"])
	if !strings.Contains(string(urls), `"CFBundleURLSchemes":["agent-desk"]`) {
		t.Errorf("it answers to %s", urls)
	}

	if got := strings.Fields(says(t, "lipo", "-archs", filepath.Join(app, "Contents/MacOS/launcher"))); info["CFBundleExecutable"] != "launcher" || len(got) != 2 {
		t.Errorf("it runs %v, for %q", info["CFBundleExecutable"], got)
	}

	// The mascot, also at the smallest size.
	icons := filepath.Join(t.TempDir(), "x.iconset")
	says(t, "iconutil", "-c", "iconset", "-o", icons, filepath.Join(app, "Contents/Resources/desk.icns"))
	raw, err := os.ReadFile(filepath.Join(icons, "icon_32x32.png"))
	if err != nil {
		t.Fatal(err)
	}
	small, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	blue := 0
	for y := range 32 {
		for x := range 32 {
			if c := color.NRGBAModel.Convert(small.At(x, y)).(color.NRGBA); c.B > 200 && c.R < 80 && c.A == 255 {
				blue++
			}
		}
	}
	if blue < 100 {
		t.Errorf("%d blue points in the smallest icon", blue)
	}

	// One that cannot be made leaves the one that is there.
	before, _ := os.Stat(app)
	if _, err := build(t, out, "/nowhere"); err == nil {
		t.Error("it was made with no engine")
	}
	if now, err := os.Stat(app); err != nil || !os.SameFile(before, now) {
		t.Error("the one before is gone")
	}
	if left, _ := filepath.Glob(filepath.Join(out, ".app.*")); left != nil {
		t.Errorf("it left %q", left)
	}
}
