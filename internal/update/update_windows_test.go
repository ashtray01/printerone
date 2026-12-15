package update

import (
	"crypto/sha256"
	"fmt"
	"io/ioutil"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestVersions(t *testing.T) {
	for tag, want := range map[string]bool{"v" + Version: false, "v1.0.0": false, "v99.10.0": true, "v99.1.0-rc": false, "v99.1.x": false, "v99.1.01": false, "99.1.0": false} {
		if newer(tag) != want {
			t.Errorf("unexpected comparison for %s", tag)
		}
	}
}
func TestVerify(t *testing.T) {
	a := asset{Size: 3, Digest: fmt.Sprintf("sha256:%x", sha256.Sum256([]byte("abc")))}
	if a.verify([]byte("abc")) != nil || a.verify([]byte("xyz")) == nil || a.verify([]byte("ab")) == nil {
		t.Fatal("incorrect digest or length check")
	}
}
func TestReplaceRunningImage(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if os.Getenv("PRINTERONE_SWAP_TEST") == exe {
		if err := replace(exe, []byte("replacement")); err != nil {
			t.Fatal(err)
		}
		return
	}
	dir, err := ioutil.TempDir("", "printerone-test-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	copyPath := filepath.Join(dir, "PrinterOne.exe")
	data, err := ioutil.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	if err = ioutil.WriteFile(copyPath, data, 0700); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(copyPath, "-test.run=^TestReplaceRunningImage$")
	cmd.Env = append(os.Environ(), "PRINTERONE_SWAP_TEST="+copyPath)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	result, err := ioutil.ReadFile(copyPath)
	if err != nil || string(result) != "replacement" {
		t.Fatal("running file was not replaced", err)
	}
	backups, _ := filepath.Glob(filepath.Join(dir, "*.bak"))
	if len(backups) != 1 {
		t.Fatal("expected one backup")
	}
}
