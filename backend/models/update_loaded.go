package models

import (
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// UpdateLoaded writes every column of a row that was loaded earlier, as Save does,
// but only if the row is still there. Save falls back to an insert when its UPDATE
// matches no row, which brings back a row that was deleted in the meantime (by
// another request, a CardDAV client, a merge, the user during a long sync), without
// the data that was deleted with it. A row that is gone, or in the trash, gives
// gorm.ErrRecordNotFound.
func UpdateLoaded(tx *gorm.DB, row any) error {
	result := tx.Model(row).Select("*").Omit(clause.Associations).Updates(row)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}
