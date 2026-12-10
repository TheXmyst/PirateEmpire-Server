package game

import (
	"bytes"
	"image"
	"image/color"
	_ "image/png"
	"math"
	"strings"
	"sync"

	"github.com/hajimehoshi/ebiten/v2"
)

// Icônes peintes des objets du Sac : resources/assets/items/<icône>.png
// (128 px, fond transparent), découpées dans les planches de Kevin.
//
// Chaque objet s'affiche dans une « tuile » : le fond de sa rareté (dégradé
// teinté + liseré, halo pour épique et légendaire), puis l'icône par-dessus.
// Une même icône sert à plusieurs paliers (caisse de 100 ou de 500 k) : c'est
// le fond qui les distingue.
//
// Comme les portraits, les icônes sont chargées à la première demande (dans
// le navigateur, téléchargées depuis le serveur). En attendant, la tuile
// montre seulement le fond.

// itemIconID renvoie l'icône et la rareté d'un objet du Sac. rarity est celle
// envoyée par le serveur (équipement, tickets), utilisée si l'objet n'a pas de
// palier propre. ok est faux pour un objet sans icône peinte.
func itemIconID(id, rarity string) (icon, rar string, ok bool) {
	if icon, ok := equipmentIcons[id]; ok {
		return icon, orDefault(rarity, "common"), true
	}
	if t, ok := itemTiles[id]; ok {
		return t.icon, t.rarity, true
	}
	return "", "", false
}

func orDefault(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

type itemTile struct{ icon, rarity string }

// itemTiles : objets hors équipement. La rareté suit le palier de quantité ou
// de durée (choix de Kevin, 09/12).
var itemTiles = func() map[string]itemTile {
	m := map[string]itemTile{}
	// Caisses de bois, de pierre, coffrets d'or.
	tiers := []struct{ suffix, rar string }{
		{"100", "common"}, {"500", "common"}, {"1k", "uncommon"}, {"5k", "rare"},
		{"25k", "epic"}, {"100k", "legendary"}, {"500k", "legendary"},
	}
	for _, t := range tiers {
		m["crate_wood_"+t.suffix] = itemTile{"treasure_grid_01", t.rar}
		m["crate_stone_"+t.suffix] = itemTile{"treasure_grid_02", t.rar}
		gold := "treasure_grid_03"
		if t.rar == "legendary" {
			gold = "treasure_grid_08" // coffre débordant d'or et de perles
		}
		m["crate_gold_"+t.suffix] = itemTile{gold, t.rar}
	}
	m["crate_rum_100"] = itemTile{"treasure_grid_04", "common"}
	m["crate_rum_500"] = itemTile{"treasure_grid_04", "uncommon"}
	m["crate_rum_2500"] = itemTile{"treasure_grid_09", "rare"}
	m["crate_rum_10k"] = itemTile{"treasure_grid_09", "epic"}
	m["pearls_10"] = itemTile{"treasure_grid_05", "common"}
	m["pearls_20"] = itemTile{"treasure_grid_05", "uncommon"}
	m["pearls_50"] = itemTile{"treasure_grid_05", "rare"}
	m["pearls_100"] = itemTile{"treasure_grid_10", "epic"}
	m["pearls_200"] = itemTile{"treasure_grid_10", "legendary"}
	m["coral_pearls"] = itemTile{"treasure_grid_05", "rare"} // perles de corail (compteur du Sac)
	// Coffres.
	m["chest_welcome"] = itemTile{"treasure_grid_11", "legendary"}
	for i, r := range []string{"common", "uncommon", "rare", "epic", "legendary"} {
		m["chest_eq_"+r] = itemTile{"treasure_grid_" + twoDigits(12+i), r}
	}
	// Accélérateurs généraux : sablier simple, sablier aux lauriers, sablier royal.
	m["speed_1min"] = itemTile{"boost_grid_06", "common"}
	m["speed_5min"] = itemTile{"boost_grid_06", "common"}
	m["speed_15min"] = itemTile{"boost_grid_06", "uncommon"}
	m["speed_1h"] = itemTile{"boost_grid_01", "rare"}
	m["speed_3h"] = itemTile{"boost_grid_01", "rare"}
	m["speed_8h"] = itemTile{"boost_grid_01", "epic"}
	m["speed_24h"] = itemTile{"boost_grid_07", "legendary"}
	// Accélérateurs spécifiques.
	spec := map[string]string{"build": "boost_grid_02", "research": "boost_grid_03", "ship": "boost_grid_04", "heal": "boost_grid_05"}
	durs := []struct{ d, rar string }{
		{"5min", "common"}, {"10min", "common"}, {"30min", "uncommon"}, {"1h", "rare"},
		{"2h", "rare"}, {"5h", "epic"}, {"8h", "epic"},
	}
	for scope, icon := range spec {
		for _, d := range durs {
			m["speed_"+scope+"_"+d.d] = itemTile{icon, d.rar}
		}
	}
	m["boost_prod_24h"] = itemTile{"boost_grid_08", "rare"}
	m["boost_prod_48h"] = itemTile{"boost_grid_08", "epic"}
	m["shield_8h"] = itemTile{"boost_grid_10", "rare"}
	m["shield_24h"] = itemTile{"boost_grid_11", "legendary"}
	m["tickets"] = itemTile{"boost_grid_12", "rare"} // tickets de recrutement (Taverne)
	m["ticket_legendary"] = itemTile{"boost_grid_13", "legendary"}
	m["ticket_ultra"] = itemTile{"boost_grid_14", "ultra"}
	// Montée de rareté des capitaines (10/12/2026) : icônes provisoires.
	m["mat_kraken_tear"] = itemTile{"mat_tear", "epic"}
	m["mat_leviathan_heart"] = itemTile{"mat_heart", "lr"}
	return m
}()

func twoDigits(n int) string {
	return string([]byte{byte('0' + n/10), byte('0' + n%10)})
}

// equipmentIcons : pièce d'équipement -> icône (validé par Kevin le 09/12).
var equipmentIcons = map[string]string{
	"eq_common_weapon":        "weapon_grid_01",
	"eq_common_weapon_2":      "weapon_grid_02",
	"eq_common_weapon_3":      "weapon_grid_03",
	"eq_common_weapon_4":      "weapon_grid_04",
	"eq_common_weapon_5":      "weapon_grid_05",
	"eq_common_weapon_6":      "weapon_grid_06",
	"eq_uncommon_weapon_1":    "weapon_grid_07",
	"eq_uncommon_weapon_2":    "weapon_grid_08",
	"eq_uncommon_weapon_3":    "weapon_grid_09",
	"eq_uncommon_weapon_4":    "weapon_grid_10",
	"eq_uncommon_weapon_5":    "weapon_grid_11",
	"eq_rare_weapon_1":        "weapon_grid_12",
	"eq_rare_weapon_2":        "weapon_grid_13",
	"eq_rare_weapon_3":        "weapon_grid_14",
	"eq_rare_weapon_4":        "weapon_grid_15",
	"eq_epic_weapon_1":        "weapon_grid_16",
	"eq_epic_weapon_2":        "weapon_sheet_01",
	"eq_epic_weapon_3":        "weapon_sheet_02",
	"eq_legendary_weapon_1":   "weapon_sheet_03",
	"eq_legendary_weapon_2":   "weapon_sheet_04",
	"eq_common_arms":          "arms_grid_01",
	"eq_common_arms_2":        "arms_grid_02",
	"eq_common_arms_3":        "arms_grid_03",
	"eq_common_arms_4":        "arms_grid_04",
	"eq_common_arms_5":        "arms_grid_05",
	"eq_common_arms_6":        "arms_grid_06",
	"eq_uncommon_arms_1":      "arms_grid_07",
	"eq_uncommon_arms_2":      "arms_grid_08",
	"eq_uncommon_arms_3":      "arms_grid_09",
	"eq_uncommon_arms_4":      "arms_grid_10",
	"eq_uncommon_arms_5":      "arms_grid_11",
	"eq_rare_arms_1":          "arms_grid_12",
	"eq_rare_arms_2":          "arms_grid_13",
	"eq_rare_arms_3":          "arms_grid_14",
	"eq_rare_arms_4":          "arms_grid_15",
	"eq_epic_arms_1":          "arms_sheet_04",
	"eq_epic_arms_2":          "arms_sheet_01",
	"eq_epic_arms_3":          "arms_sheet_02",
	"eq_legendary_arms_1":     "arms_sheet_03",
	"eq_legendary_arms_2":     "arms_sheet_05",
	"eq_common_legs":          "legs_grid_01",
	"eq_common_legs_2":        "legs_grid_02",
	"eq_common_legs_3":        "legs_grid_03",
	"eq_common_legs_4":        "legs_grid_04",
	"eq_common_legs_5":        "legs_grid_05",
	"eq_common_legs_6":        "legs_grid_06",
	"eq_uncommon_legs_1":      "legs_grid_07",
	"eq_uncommon_legs_2":      "legs_grid_08",
	"eq_uncommon_legs_3":      "legs_grid_09",
	"eq_uncommon_legs_4":      "legs_grid_10",
	"eq_uncommon_legs_5":      "legs_grid_11",
	"eq_rare_legs_1":          "legs_grid_12",
	"eq_rare_legs_2":          "legs_grid_13",
	"eq_rare_legs_3":          "legs_grid_14",
	"eq_rare_legs_4":          "legs_grid_15",
	"eq_epic_legs_1":          "legs_grid_16",
	"eq_epic_legs_2":          "legs_sheet_03",
	"eq_epic_legs_3":          "legs_sheet_02",
	"eq_legendary_legs_1":     "legs_sheet_05",
	"eq_legendary_legs_2":     "legs_sheet_04",
	"eq_common_necklace":      "necklace_grid_01",
	"eq_common_necklace_2":    "necklace_grid_02",
	"eq_common_necklace_3":    "necklace_grid_03",
	"eq_common_necklace_4":    "necklace_grid_04",
	"eq_common_necklace_5":    "necklace_grid_05",
	"eq_common_necklace_6":    "necklace_grid_06",
	"eq_uncommon_necklace_1":  "necklace_grid_07",
	"eq_uncommon_necklace_2":  "necklace_grid_08",
	"eq_uncommon_necklace_3":  "necklace_grid_09",
	"eq_uncommon_necklace_4":  "necklace_grid_10",
	"eq_uncommon_necklace_5":  "necklace_grid_11",
	"eq_rare_necklace_1":      "necklace_grid_12",
	"eq_rare_necklace_2":      "necklace_grid_13",
	"eq_rare_necklace_3":      "necklace_grid_14",
	"eq_rare_necklace_4":      "necklace_grid_15",
	"eq_epic_necklace_1":      "necklace_grid_16",
	"eq_epic_necklace_2":      "necklace_sheet_01",
	"eq_epic_necklace_3":      "necklace_sheet_02",
	"eq_legendary_necklace_1": "necklace_sheet_03",
	"eq_legendary_necklace_2": "necklace_sheet_04",
	"eq_common_earrings":      "earrings_grid_01",
	"eq_common_earrings_2":    "earrings_grid_02",
	"eq_common_earrings_3":    "earrings_grid_03",
	"eq_common_earrings_4":    "earrings_grid_04",
	"eq_common_earrings_5":    "earrings_grid_05",
	"eq_common_earrings_6":    "earrings_grid_06",
	"eq_uncommon_earrings_1":  "earrings_grid_07",
	"eq_uncommon_earrings_2":  "earrings_grid_08",
	"eq_uncommon_earrings_3":  "earrings_grid_09",
	"eq_uncommon_earrings_4":  "earrings_grid_10",
	"eq_uncommon_earrings_5":  "earrings_grid_11",
	"eq_rare_earrings_1":      "earrings_grid_12",
	"eq_rare_earrings_2":      "earrings_grid_13",
	"eq_rare_earrings_3":      "earrings_grid_14",
	"eq_rare_earrings_4":      "earrings_grid_15",
	"eq_epic_earrings_1":      "earrings_grid_16",
	"eq_epic_earrings_2":      "earrings_sheet_01",
	"eq_epic_earrings_3":      "earrings_sheet_02",
	"eq_legendary_earrings_1": "earrings_sheet_03",
	"eq_legendary_earrings_2": "earrings_sheet_04"}

var itemIconCache struct {
	sync.Mutex
	imgs    map[string]*ebiten.Image
	loading map[string]bool
}

// itemIconImage renvoie l'image d'une icône, ou nil si elle n'est pas (encore)
// chargée.
func itemIconImage(icon string) *ebiten.Image {
	c := &itemIconCache
	c.Lock()
	defer c.Unlock()
	if c.imgs == nil {
		c.imgs = map[string]*ebiten.Image{}
		c.loading = map[string]bool{}
	}
	if img, ok := c.imgs[icon]; ok {
		return img
	}
	if !c.loading[icon] {
		c.loading[icon] = true
		go func() {
			var img *ebiten.Image
			if data, err := readAsset("resources/assets/items/" + icon + ".png"); err == nil {
				if dec, _, err := image.Decode(bytes.NewReader(data)); err == nil {
					img = ebiten.NewImageFromImage(dec)
				}
			}
			c.Lock()
			c.imgs[icon] = img
			c.Unlock()
		}()
	}
	return nil
}

// drawItemTile dessine la tuile d'un objet (fond de rareté + icône) dans le
// carré (x, y, size). Renvoie false si l'objet n'a pas d'icône peinte :
// l'appelant garde alors son pictogramme habituel.
func drawItemTile(screen *ebiten.Image, id, rarity string, x, y, size float64) bool {
	icon, rar, ok := itemIconID(id, rarity)
	if !ok || size < 4 {
		return false
	}
	drawRarityFrame(screen, rar, x, y, size)
	if img := itemIconImage(icon); img != nil {
		b := img.Bounds()
		inner := size * 0.86
		op := &ebiten.DrawImageOptions{}
		op.Filter = ebiten.FilterLinear
		op.GeoM.Scale(inner/float64(b.Dx()), inner/float64(b.Dy()))
		op.GeoM.Translate(x+(size-inner)/2, y+(size-inner)/2)
		screen.DrawImage(img, op)
	}
	return true
}

// drawItemTileCentered : comme drawItemTile, centré sur (cx, cy).
func drawItemTileCentered(screen *ebiten.Image, id, rarity string, cx, cy, size float64) bool {
	return drawItemTile(screen, id, rarity, cx-size/2, cy-size/2, size)
}

// --- Fond de rareté -------------------------------------------------------

type rarityFrameKey struct {
	rarity string
	size   int
}

var rarityFrames = map[rarityFrameKey]*ebiten.Image{}

// drawRarityFrame dessine le fond d'une rareté. Le fond est calculé une fois
// par rareté et par taille (au pixel près), puis réutilisé.
func drawRarityFrame(screen *ebiten.Image, rarity string, x, y, size float64) {
	px := int(math.Round(size))
	if px < 4 {
		return
	}
	key := rarityFrameKey{strings.ToLower(rarity), px}
	img := rarityFrames[key]
	if img == nil {
		img = ebiten.NewImageFromImage(buildRarityFrame(key.rarity, px))
		rarityFrames[key] = img
	}
	op := &ebiten.DrawImageOptions{}
	op.GeoM.Translate(math.Round(x), math.Round(y))
	screen.DrawImage(img, op)
}

// buildRarityFrame : carré arrondi, dégradé radial de la couleur de rareté
// (clair au centre, sombre au bord), reflet en haut, liseré de la rareté sur
// un trait sombre, et halo intérieur pour épique, ultra et légendaire.
func buildRarityFrame(rarity string, s int) *image.NRGBA {
	cr, cg, cb, _ := rarityColor(rarity).RGBA()
	base := [3]float64{float64(cr >> 8), float64(cg >> 8), float64(cb >> 8)}
	glow := rarity == "epic" || rarity == "legendary" || rarity == "ultra" || rarity == "lr"
	img := image.NewNRGBA(image.Rect(0, 0, s, s))
	S := float64(s)
	rad := S * 0.16
	dark := math.Max(1.5, S/64)  // trait sombre extérieur
	line := math.Max(2, S*3/128) // liseré de rareté
	const ss = 3                 // sur-échantillonnage des bords
	for py := 0; py < s; py++ {
		for px := 0; px < s; px++ {
			var acc [4]float64
			for sy := 0; sy < ss; sy++ {
				for sx := 0; sx < ss; sx++ {
					fx := float64(px) + (float64(sx)+0.5)/ss
					fy := float64(py) + (float64(sy)+0.5)/ss
					d := roundRectDist(fx, fy, S, rad) // >0 à l'intérieur, en px
					if d <= 0 {
						continue
					}
					var c [3]float64
					switch {
					case d < dark:
						c = [3]float64{20, 14, 8}
					case d < dark+line:
						for i := range c {
							c[i] = math.Min(255, base[i]*1.1)
						}
					default:
						nx, ny := fx/S-0.5, fy/S-0.42
						t := math.Min(1, math.Sqrt(nx*nx+ny*ny)/0.7)
						for i := range c {
							c[i] = base[i]*0.62*(1-t) + base[i]*0.16*t
						}
						// Reflet doux dans le haut.
						if h := 1 - math.Abs(fy/S-0.22)/0.2; h > 0 {
							k := 0.15 * h * h
							for i := range c {
								c[i] += (255 - c[i]) * k
							}
						}
						// Halo intérieur le long du liseré.
						if glow {
							g := math.Max(0, 1-(d-dark-line)/(S*0.12))
							k := 0.45 * g * g
							for i := range c {
								c[i] += (math.Min(255, base[i]*1.1) - c[i]) * k
							}
						}
					}
					acc[0] += c[0]
					acc[1] += c[1]
					acc[2] += c[2]
					acc[3]++
				}
			}
			if acc[3] == 0 {
				continue
			}
			n := acc[3]
			img.SetNRGBA(px, py, color.NRGBA{
				R: uint8(acc[0] / n), G: uint8(acc[1] / n), B: uint8(acc[2] / n),
				A: uint8(255 * n / (ss * ss)),
			})
		}
	}
	return img
}

// roundRectDist : distance au bord d'un carré arrondi de côté S (positive à
// l'intérieur).
func roundRectDist(x, y, S, r float64) float64 {
	qx := math.Abs(x-S/2) - (S/2 - r)
	qy := math.Abs(y-S/2) - (S/2 - r)
	out := math.Hypot(math.Max(qx, 0), math.Max(qy, 0)) + math.Min(math.Max(qx, qy), 0)
	return r - out
}
