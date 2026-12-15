// Package update is also compiled with Go 1.10.8 for XP.
package update

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"io/ioutil"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

const Version = "1.2.2"
const latest = "https://api.github.com/repos/ashtray01/printerone/releases/latest"
const downloads = "https://github.com/ashtray01/printerone/releases/download/"

type asset struct {
	Name, Digest string
	Size         int64
}
type release struct {
	Tag               string `json:"tag_name"`
	Draft, Prerelease bool
	Assets            []asset
}

func newer(tag string) bool {
	if !strings.HasPrefix(tag, "v") {
		return false
	}
	parts, current := strings.Split(tag[1:], "."), strings.Split(Version, ".")
	if len(parts) != 3 {
		return false
	}
	diff := 0
	for i, p := range parts {
		n, err := strconv.ParseUint(p, 10, 31)
		if err != nil || strconv.FormatUint(n, 10) != p {
			return false
		}
		old, _ := strconv.Atoi(current[i])
		if diff == 0 {
			diff = int(n) - old
		}
	}
	return diff > 0
}

func fetch(url string, limit int64, timeout time.Duration) ([]byte, error) {
	client := http.Client{Timeout: timeout, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if req.URL.Scheme != "https" || len(via) > 5 {
			return fmt.Errorf("invalid redirect")
		}
		return nil
	}}
	res, err := client.Get(url)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("GitHub HTTP %d", res.StatusCode)
	}
	data, err := ioutil.ReadAll(io.LimitReader(res.Body, limit+1))
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("response too large")
	}
	return data, err
}

func (a asset) verify(data []byte) error {
	if int64(len(data)) != a.Size || fmt.Sprintf("sha256:%x", sha256.Sum256(data)) != a.Digest {
		return fmt.Errorf("invalid update size or SHA-256")
	}
	return nil
}

var messageBox = syscall.NewLazyDLL("user32.dll").NewProc("MessageBoxW")

func dialog(text string, flags uintptr) bool {
	msg, _ := syscall.UTF16PtrFromString(text)
	title, _ := syscall.UTF16PtrFromString("PrinterOne")
	result, _, _ := messageBox.Call(0, uintptr(unsafe.Pointer(msg)), uintptr(unsafe.Pointer(title)), flags)
	return result == 6 // IDYES
}

// Shutdown waits only for the local file swap, never for GitHub or a dialog.
var installMu sync.Mutex
var closing bool

func Finish() {
	installMu.Lock()
	closing = true
	installMu.Unlock()
}

// Candidate keeps the validated asset and tag together on the Go side.
type Candidate struct {
	tag  string
	file asset
}

func (c Candidate) Tag() string { return c.tag }
func (c Candidate) Install() error {
	if c.tag == "" {
		return fmt.Errorf("no update available")
	}
	return install(c.tag, c.file)
}

func Check(name string) (Candidate, error) {
	data, err := fetch(latest, 1<<20, 12*time.Second)
	if err != nil {
		return Candidate{}, err
	}
	var r release
	if err = json.Unmarshal(data, &r); err != nil {
		return Candidate{}, err
	}
	return r.selectAsset(name)
}

func (r release) selectAsset(name string) (Candidate, error) {
	if r.Draft || r.Prerelease || !newer(r.Tag) {
		return Candidate{}, nil
	}
	for _, a := range r.Assets {
		if a.Name == name && a.Size > 0 && a.Size <= 64<<20 && len(a.Digest) == 71 && strings.HasPrefix(a.Digest, "sha256:") {
			return Candidate{r.Tag, a}, nil
		}
	}
	return Candidate{}, fmt.Errorf("no verified release asset for %s", name)
}

func Start(name string, log func(string)) {
	go func() {
		candidate, err := Check(name)
		if err != nil {
			log("[WARN] Update check: " + err.Error())
			return
		}
		if candidate.Tag() == "" {
			return
		}
		if !dialog("Доступна версия "+candidate.Tag()+" (установлена "+Version+"). Скачать и установить из GitHub? Обновление вступит в силу при следующем запуске.", 0x124) {
			return
		}
		if err := candidate.Install(); err != nil {
			log("[WARN] Update: " + err.Error())
			dialog("Не удалось обновить PrinterOne. Подробности в журнале.", 0x10)
		} else {
			log("[INFO] Installed " + candidate.Tag())
			dialog("Установлена версия "+candidate.Tag()+". Она будет доступна при следующем запуске.", 0x40)
		}
	}()
}

func install(tag string, a asset) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	data, err := fetch(downloads+tag+"/"+a.Name, a.Size, 2*time.Minute)
	if err != nil {
		return err
	}
	if err = a.verify(data); err != nil {
		return err
	}
	installMu.Lock()
	defer installMu.Unlock()
	if closing {
		return fmt.Errorf("application exiting")
	}
	return replace(exe, data)
}

// Windows allows renaming a running image but prevents overwriting it.
func replace(exe string, data []byte) error {
	f, err := ioutil.TempFile(filepath.Dir(exe), ".printerone-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	backup := f.Name() + ".bak"
	if err = os.Rename(exe, backup); err != nil {
		return err
	}
	if err = os.Rename(f.Name(), exe); err != nil {
		if restore := os.Rename(backup, exe); restore != nil {
			return fmt.Errorf("%v; restore from %s: %v", err, backup, restore)
		}
		return err
	}
	return nil
}
