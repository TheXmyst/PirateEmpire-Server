package webclient

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
)

func TestDownloads(t *testing.T) {
	dir := t.TempDir()
	e := echo.New()
	RegisterDownloads(e, dir)

	// Rien de publié : 404.
	if rec := get(e, "/version", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("/version sans fichier: %d", rec.Code)
	}

	sha := strings.Repeat("ab", 32)
	os.WriteFile(filepath.Join(dir, "SeaDogs.exe"), []byte("EXE"), 0o644)
	os.WriteFile(filepath.Join(dir, "version.json"), []byte(`{"version":"abc123","file":"SeaDogs.exe","sha256":"`+sha+`"}`), 0o644)
	os.WriteFile(filepath.Join(dir, "autre.exe"), []byte("NON"), 0o644)

	rec := get(e, "/version", map[string]string{"X-Forwarded-Proto": "https"})
	if rec.Code != http.StatusOK {
		t.Fatalf("/version: %d", rec.Code)
	}
	var v map[string]string
	json.Unmarshal(rec.Body.Bytes(), &v)
	if v["version"] != "abc123" || v["sha256"] != sha || v["url"] != "https://example.com/download/SeaDogs.exe" {
		t.Fatalf("réponse inattendue: %v", v)
	}

	if rec := get(e, "/download/SeaDogs.exe", nil); rec.Code != http.StatusOK || rec.Body.String() != "EXE" {
		t.Fatalf("téléchargement: %d %q", rec.Code, rec.Body.String())
	}
	for _, bad := range []string{"/download/autre.exe", "/download/version.json", "/download/..%2fsecret"} {
		if rec := get(e, bad, nil); rec.Code != http.StatusNotFound {
			t.Fatalf("%s devrait être refusé: %d", bad, rec.Code)
		}
	}
}

func TestAndroidDownloads(t *testing.T) {
	dir := t.TempDir()
	e := echo.New()
	RegisterDownloads(e, dir)

	if rec := get(e, "/version?platform=android", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("/version android sans fichier: %d", rec.Code)
	}

	pcSha, apkSha := strings.Repeat("ab", 32), strings.Repeat("cd", 32)
	os.WriteFile(filepath.Join(dir, "SeaDogs.exe"), []byte("EXE"), 0o644)
	os.WriteFile(filepath.Join(dir, "version.json"), []byte(`{"version":"pc1","file":"SeaDogs.exe","sha256":"`+pcSha+`"}`), 0o644)
	os.WriteFile(filepath.Join(dir, "SeaDogs.apk"), []byte("APK"), 0o644)
	os.WriteFile(filepath.Join(dir, "version-android.json"), []byte(`{"version":"and1","file":"SeaDogs.apk","sha256":"`+apkSha+`"}`), 0o644)

	rec := get(e, "/version?platform=android", map[string]string{"X-Forwarded-Proto": "https"})
	var v map[string]string
	json.Unmarshal(rec.Body.Bytes(), &v)
	if rec.Code != http.StatusOK || v["version"] != "and1" || v["sha256"] != apkSha || v["url"] != "https://example.com/download/SeaDogs.apk" {
		t.Fatalf("/version android: %d %v", rec.Code, v)
	}
	// Le PC garde sa propre version.
	rec = get(e, "/version", nil)
	json.Unmarshal(rec.Body.Bytes(), &v)
	if v["version"] != "pc1" {
		t.Fatalf("/version PC: %v", v)
	}
	rec = get(e, "/download/SeaDogs.apk", nil)
	if rec.Code != http.StatusOK || rec.Body.String() != "APK" || !strings.Contains(rec.Header().Get("Content-Type"), "android") {
		t.Fatalf("téléchargement APK: %d %q %s", rec.Code, rec.Body.String(), rec.Header().Get("Content-Type"))
	}
	if rec := get(e, "/download/SeaDogs.exe", nil); rec.Code != http.StatusOK {
		t.Fatalf("téléchargement exe: %d", rec.Code)
	}
}
