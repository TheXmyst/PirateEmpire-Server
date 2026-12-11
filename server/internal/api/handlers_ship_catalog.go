package api

import (
	"net/http"

	"github.com/TheXmyst/Sea-Dogs/server/internal/economy"
	"github.com/labstack/echo/v4"
)

// GetShipCatalog : GET /ships/catalog, les navires de configs/ships.json
// (coûts, chronos, stats de combat, rhum, réparation). Le client l'affiche au
// Chantier naval au lieu de recopier les chiffres (bug du 11/12/2026 : sloop
// affiché 12 000 bois / 4 000 or, payé 2 500 / 1 000).
func GetShipCatalog(c echo.Context) error {
	return c.JSON(http.StatusOK, map[string]interface{}{"ships": economy.ShipInfos})
}
