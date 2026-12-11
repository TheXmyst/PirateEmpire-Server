//go:build !js

package game

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"github.com/TheXmyst/Sea-Dogs/client/internal/client"
)

// Partie commune des mises à jour automatiques (PC Windows et appli
// Android) : demander la dernière version au serveur, télécharger le
// fichier et vérifier son empreinte. Ce qui change ensuite (remplacer le
// .exe, ou ouvrir l'installeur Android) est dans updater.go et
// updater_android.go.

// UpdateInfo : ce que le serveur annonce.
type UpdateInfo struct {
	Version string `json:"version"`
	URL     string `json:"url"`
	SHA256  string `json:"sha256"`
}

// updateCheckDone : la question « y a-t-il une mise à jour ? » a eu sa
// réponse (ou a échoué).
var updateCheckDone atomic.Bool

var updateHTTP = &http.Client{Timeout: 10 * time.Second}

// CheckForUpdates demande au serveur s'il y a une nouvelle version.
func CheckForUpdates(apiURL string) (bool, UpdateInfo, error) {
	var res UpdateInfo
	if !updatesEnabled() {
		return false, res, nil
	}
	versionURL := strings.TrimRight(apiURL, "/") + versionPath
	if err := client.CheckSecureURL(versionURL); err != nil {
		return false, res, fmt.Errorf("mise à jour refusée: %w", err)
	}
	resp, err := updateHTTP.Get(versionURL)
	if err != nil {
		return false, res, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return false, res, nil // le serveur ne publie pas (encore) cette version
	}
	if resp.StatusCode != http.StatusOK {
		return false, res, fmt.Errorf("status %s", resp.Status)
	}
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		return false, res, err
	}
	if res.Version == "" || res.URL == "" || len(res.SHA256) != 64 {
		return false, res, fmt.Errorf("réponse /version incomplète")
	}
	return res.Version != ClientVersion, res, nil
}

// downloadVerified télécharge info.URL dans dst et vérifie son SHA-256.
// En cas d'échec, dst est effacé.
func downloadVerified(info UpdateInfo, dst string, progress func(float64)) error {
	dl := &http.Client{Timeout: 15 * time.Minute}
	resp, err := dl.Get(info.URL)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("téléchargement échoué: %s", resp.Status)
	}

	out, err := os.Create(dst)
	if err != nil {
		return fmt.Errorf("impossible d'écrire %s: %w", dst, err)
	}
	h := sha256.New()
	var r io.Reader = resp.Body
	if resp.ContentLength > 0 && progress != nil {
		r = &progressReader{r: resp.Body, total: resp.ContentLength, cb: progress}
	}
	_, err = io.Copy(io.MultiWriter(out, h), r)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(dst)
		return err
	}
	if got := hex.EncodeToString(h.Sum(nil)); !strings.EqualFold(got, info.SHA256) {
		os.Remove(dst)
		return fmt.Errorf("fichier téléchargé abîmé (empreinte différente), réessaie plus tard")
	}
	return nil
}

type progressReader struct {
	r     io.Reader
	total int64
	done  int64
	cb    func(float64)
}

func (p *progressReader) Read(b []byte) (int, error) {
	n, err := p.r.Read(b)
	p.done += int64(n)
	p.cb(float64(p.done) / float64(p.total))
	return n, err
}

// fileHasSHA256 : le fichier existe et a bien cette empreinte.
func fileHasSHA256(path, want string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return false
	}
	return strings.EqualFold(hex.EncodeToString(h.Sum(nil)), want)
}
