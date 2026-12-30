package services

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"meerkat/models"

	"gorm.io/gorm"
)

// RecomputePhones refreshes the phone entries of the user's contacts, trashed ones
// included, and returns how many changed. It never removes an entry and leaves updated_at
// alone; a contact whose card changes gets a new ETag so devices fetch it.
func RecomputePhones(db *gorm.DB, userID uint) (int, error) {
	region, err := models.DefaultRegion(db, userID)
	if err != nil {
		return 0, err
	}
	var rows []struct {
		ID     uint
		Phones string
	}
	if err := db.Table("contacts").Select("id, phones").
		Where("user_id = ? AND phones IS NOT NULL AND phones NOT IN ('', '[]', 'null')", userID).
		Scan(&rows).Error; err != nil {
		return 0, err
	}
	changed := 0
	for _, row := range rows {
		var phones []models.ContactPhone
		if json.Unmarshal([]byte(row.Phones), &phones) != nil || len(phones) == 0 {
			continue
		}
		cardChanged := false
		for i := range phones {
			before := phones[i].Value
			models.SettlePhone(&phones[i], region)
			cardChanged = cardChanged || phones[i].Value != before
		}
		next, err := json.Marshal(phones)
		if err != nil {
			return changed, err
		}
		if string(next) == row.Phones {
			continue
		}
		columns := map[string]any{"phones": string(next), "phone": phones[0].Value}
		if cardChanged {
			columns["etag"] = fmt.Sprintf("e-%d-%d", row.ID, time.Now().UnixNano())
		}
		// Matching the old text too: a save that came in between wins.
		res := db.Table("contacts").Where("id = ? AND phones = ?", row.ID, row.Phones).UpdateColumns(columns)
		if res.Error != nil {
			return changed, res.Error
		}
		changed += int(res.RowsAffected)
	}
	return changed, nil
}

// RecomputeAllPhones does it for every user when version differs from the stored one.
func RecomputeAllPhones(db *gorm.DB, version string) (int, error) {
	var stored string
	if err := db.Raw("SELECT version FROM phone_parser_state WHERE id = 1").Scan(&stored).Error; err != nil {
		return 0, err
	}
	if stored == version && !strings.HasSuffix(version, "unknown") {
		return 0, nil
	}
	var userIDs []uint
	if err := db.Table("contacts").Where("user_id IS NOT NULL").Distinct("user_id").Pluck("user_id", &userIDs).Error; err != nil {
		return 0, err
	}
	total := 0
	for _, id := range userIDs {
		n, err := RecomputePhones(db, id)
		total += n
		if err != nil {
			return total, err
		}
	}
	return total, db.Exec("INSERT INTO phone_parser_state (id, version) VALUES (1, ?) "+
		"ON CONFLICT (id) DO UPDATE SET version = excluded.version", version).Error
}
