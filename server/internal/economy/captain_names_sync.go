package economy

import "gorm.io/gorm"

// SyncCaptainNames recopie le nom des modèles sur les capitaines déjà
// recrutés (le nom est stocké sur chaque capitaine). Sert quand on renomme un
// modèle dans gacha.go, par exemple les 40 noms « Prénom « Surnom » » du
// 13/12/2026. Sans effet si tout est déjà à jour. Rend le nombre de
// capitaines renommés.
func SyncCaptainNames(db *gorm.DB) (int64, error) {
	var total int64
	for _, t := range ascensionPool() {
		res := db.Exec("UPDATE captains SET name = ? WHERE template_id = ? AND name <> ?", t.Name, t.TemplateID, t.Name)
		if res.Error != nil {
			return total, res.Error
		}
		total += res.RowsAffected
	}
	return total, nil
}
