package auth

import (
	"net/http"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/labstack/echo/v4/middleware"
	"golang.org/x/time/rate"
)

// Limite anti-spam des routes de jeu.
//
// Chaque action de jeu bloque le monde entier le temps d'être traitée (voir
// engine.World.Middleware) : un script qui enverrait des requêtes en boucle
// ferait ramer tous les joueurs. On limite donc le nombre de requêtes par
// joueur, AVANT de prendre le verrou du monde, et sans lire la base (le jeton
// suffit à savoir qui parle).
//
// Un joueur normal envoie 3 à 5 requêtes par seconde en tâche de fond
// (état, capitaines, chat, messagerie...) et quelques actions par clic : les
// valeurs ci-dessous laissent une grosse marge.
const (
	// Toutes les requêtes : 20 par seconde, avec une réserve de 60.
	RateAllPerSecond = 20.0
	RateAllBurst     = 60
	// Actions (POST, PUT, DELETE) : 5 par seconde, avec une réserve de 25.
	RateWritePerSecond = 5.0
	RateWriteBurst     = 25
)

func newLimiterStore(perSecond float64, burst int) *middleware.RateLimiterMemoryStore {
	return middleware.NewRateLimiterMemoryStoreWithConfig(middleware.RateLimiterMemoryStoreConfig{
		Rate:      rate.Limit(perSecond),
		Burst:     burst,
		ExpiresIn: 10 * time.Minute,
	})
}

// rateLimitKey : l'id du joueur si le jeton est valide, sinon l'adresse IP.
func rateLimitKey(c echo.Context) string {
	if claims := bearerClaims(c); claims != nil {
		return "p:" + claims.PlayerID.String()
	}
	return "ip:" + c.RealIP()
}

// PlayerRateLimit renvoie le middleware anti-spam (une réserve par joueur).
func PlayerRateLimit() echo.MiddlewareFunc {
	return playerRateLimit(newLimiterStore(RateAllPerSecond, RateAllBurst), newLimiterStore(RateWritePerSecond, RateWriteBurst))
}

func playerRateLimit(all, writes *middleware.RateLimiterMemoryStore) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			key := rateLimitKey(c)
			ok, _ := all.Allow(key)
			if ok && c.Request().Method != http.MethodGet && c.Request().Method != http.MethodHead {
				ok, _ = writes.Allow(key)
			}
			if !ok {
				return c.JSON(http.StatusTooManyRequests, map[string]string{"error": "Doucement moussaillon ! Trop d'actions d'un coup, réessaie dans une seconde."})
			}
			return next(c)
		}
	}
}
