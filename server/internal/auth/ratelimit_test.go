package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"
)

func limitedStatus(e *echo.Echo, mw echo.MiddlewareFunc, method, token string) int {
	req := httptest.NewRequest(method, "/x", nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)
	_ = mw(func(c echo.Context) error { return c.NoContent(http.StatusOK) })(c)
	return rec.Code
}

// Un script qui spamme une action est bloqué, sans gêner un autre joueur.
func TestPlayerRateLimit_BlocksSpamPerPlayer(t *testing.T) {
	e := echo.New()
	mw := playerRateLimit(newLimiterStore(1000, 1000), newLimiterStore(1, 3))
	spammer, _ := GenerateToken(uuid.New(), "spammer", false)
	other, _ := GenerateToken(uuid.New(), "other", false)

	for i := 0; i < 3; i++ {
		if code := limitedStatus(e, mw, http.MethodPost, spammer); code != http.StatusOK {
			t.Fatalf("requête %d refusée trop tôt : %d", i+1, code)
		}
	}
	if code := limitedStatus(e, mw, http.MethodPost, spammer); code != http.StatusTooManyRequests {
		t.Fatalf("le spam aurait dû être bloqué, code %d", code)
	}
	// Les lectures ne consomment pas la réserve des actions.
	if code := limitedStatus(e, mw, http.MethodGet, spammer); code != http.StatusOK {
		t.Fatalf("lecture refusée : %d", code)
	}
	// Un autre joueur n'est pas touché.
	if code := limitedStatus(e, mw, http.MethodPost, other); code != http.StatusOK {
		t.Fatalf("autre joueur bloqué : %d", code)
	}
}

func TestPlayerRateLimit_DefaultsLeaveRoomForNormalPlay(t *testing.T) {
	e := echo.New()
	mw := PlayerRateLimit()
	tok, _ := GenerateToken(uuid.New(), "normal", false)
	// Une rafale de clics rapides (20 actions) passe.
	for i := 0; i < 20; i++ {
		if code := limitedStatus(e, mw, http.MethodPost, tok); code != http.StatusOK {
			t.Fatalf("action %d refusée : %d", i+1, code)
		}
	}
}
