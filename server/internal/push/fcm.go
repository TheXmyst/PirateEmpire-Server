package push

// fcm.go : envoi d'une notification par Firebase Cloud Messaging (API HTTP v1).
//
// Le serveur s'identifie auprès de Google avec la clé du « compte de service »
// du projet Firebase (fichier JSON téléchargé par Kevin, posé dans
// /etc/seadogs/firebase-service-account.json) : il signe un petit jeton
// (JWT) avec cette clé, l'échange contre un jeton d'accès valable 1 h, puis
// appelle https://fcm.googleapis.com/v1/projects/<projet>/messages:send.
// Tout est fait avec la bibliothèque standard de Go (pas de SDK Google).

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const fcmScope = "https://www.googleapis.com/auth/firebase.messaging"

// serviceAccount : les champs utiles du fichier JSON de Google.
type serviceAccount struct {
	ProjectID   string `json:"project_id"`
	ClientEmail string `json:"client_email"`
	PrivateKey  string `json:"private_key"`
	TokenURI    string `json:"token_uri"`
}

type fcmClient struct {
	sa   serviceAccount
	key  *rsa.PrivateKey
	http *http.Client

	mu        sync.Mutex
	token     string
	tokenTill time.Time
}

func newFCMClient(data []byte) (*fcmClient, error) {
	var sa serviceAccount
	if err := json.Unmarshal(data, &sa); err != nil {
		return nil, fmt.Errorf("fichier du compte de service illisible : %w", err)
	}
	if sa.ProjectID == "" || sa.ClientEmail == "" || sa.PrivateKey == "" {
		return nil, errors.New("fichier du compte de service incomplet (project_id, client_email, private_key)")
	}
	if sa.TokenURI == "" {
		sa.TokenURI = "https://oauth2.googleapis.com/token"
	}
	block, _ := pem.Decode([]byte(sa.PrivateKey))
	if block == nil {
		return nil, errors.New("clé privée illisible")
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		if k, err2 := x509.ParsePKCS1PrivateKey(block.Bytes); err2 == nil {
			parsed = k
		} else {
			return nil, fmt.Errorf("clé privée illisible : %w", err)
		}
	}
	key, ok := parsed.(*rsa.PrivateKey)
	if !ok {
		return nil, errors.New("la clé privée n'est pas une clé RSA")
	}
	return &fcmClient{sa: sa, key: key, http: &http.Client{Timeout: 15 * time.Second}}, nil
}

// accessToken : jeton d'accès Google (gardé jusqu'à 5 min avant sa fin).
func (c *fcmClient) accessToken(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.token != "" && time.Now().Before(c.tokenTill) {
		return c.token, nil
	}
	now := time.Now()
	enc := base64.RawURLEncoding
	header := enc.EncodeToString([]byte(`{"alg":"RS256","typ":"JWT"}`))
	claims, _ := json.Marshal(map[string]any{
		"iss":   c.sa.ClientEmail,
		"scope": fcmScope,
		"aud":   c.sa.TokenURI,
		"iat":   now.Unix(),
		"exp":   now.Add(time.Hour).Unix(),
	})
	unsigned := header + "." + enc.EncodeToString(claims)
	sum := sha256.Sum256([]byte(unsigned))
	sig, err := rsa.SignPKCS1v15(rand.Reader, c.key, crypto.SHA256, sum[:])
	if err != nil {
		return "", err
	}
	form := url.Values{
		"grant_type": {"urn:ietf:params:oauth:grant-type:jwt-bearer"},
		"assertion":  {unsigned + "." + enc.EncodeToString(sig)},
	}
	req, _ := http.NewRequestWithContext(ctx, "POST", c.sa.TokenURI, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := c.http.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("jeton Google refusé (%d) : %s", resp.StatusCode, body)
	}
	var tok struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if err := json.Unmarshal(body, &tok); err != nil || tok.AccessToken == "" {
		return "", fmt.Errorf("réponse de Google illisible : %s", body)
	}
	c.token = tok.AccessToken
	c.tokenTill = now.Add(time.Duration(tok.ExpiresIn)*time.Second - 5*time.Minute)
	return c.token, nil
}

// errTokenGone : le téléphone n'existe plus pour Firebase (appli
// désinstallée, jeton périmé) : on l'oublie.
var errTokenGone = errors.New("jeton du téléphone périmé")

// send envoie une notification à un téléphone.
func (c *fcmClient) send(ctx context.Context, token string, n Notification) error {
	at, err := c.accessToken(ctx)
	if err != nil {
		return err
	}
	ttl := "86400s"
	if n.TTL > 0 {
		ttl = fmt.Sprintf("%ds", int(n.TTL.Seconds()))
	}
	priority := "NORMAL"
	if n.Family == FamilyPvP || n.Family == FamilyBuilds || n.Family == FamilyFleets {
		priority = "HIGH" // à l'heure, même téléphone en veille
	}
	androidNotif := map[string]any{
		"channel_id": n.Family,
		"icon":       "ic_stat_seadogs",
		"color":      "#E9BE5C",
	}
	if n.Tag != "" {
		androidNotif["tag"] = n.Tag
	}
	msg := map[string]any{"message": map[string]any{
		"token":        token,
		"notification": map[string]string{"title": n.Title, "body": n.Body},
		"data":         map[string]string{"family": n.Family},
		"android": map[string]any{
			"priority":     priority,
			"ttl":          ttl,
			"notification": androidNotif,
		},
	}}
	payload, _ := json.Marshal(msg)
	endpoint := "https://fcm.googleapis.com/v1/projects/" + c.sa.ProjectID + "/messages:send"
	req, _ := http.NewRequestWithContext(ctx, "POST", endpoint, bytes.NewReader(payload))
	req.Header.Set("Authorization", "Bearer "+at)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	switch {
	case resp.StatusCode == http.StatusOK:
		return nil
	case resp.StatusCode == http.StatusNotFound,
		resp.StatusCode == http.StatusBadRequest && strings.Contains(string(body), "registration token"),
		strings.Contains(string(body), "UNREGISTERED"):
		return errTokenGone
	}
	return fmt.Errorf("Firebase a refusé la notification (%d) : %s", resp.StatusCode, body)
}
