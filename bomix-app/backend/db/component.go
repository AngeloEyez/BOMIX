package db

import (
	"errors"

	"gorm.io/gorm"
)

// CreateComponentsInBatch 批次建立 RevisionComponent 記錄。
// GORM 將自動回填每筆記錄產生的 ID。
//
// 參數：
//   - db：GORM 資料庫連線
//   - comps：待建立的 RevisionComponent 切片
//
// 回傳：建立失敗則回傳錯誤
func CreateComponentsInBatch(db *gorm.DB, comps []RevisionComponent) error {
	if len(comps) == 0 {
		return nil
	}
	return db.CreateInBatches(&comps, 500).Error
}

// DeleteComponentsByRevision 刪除指定 Revision 的所有 RevisionComponent 記錄。
// 同時會連帶清理關聯的 PartLocation 記錄。
//
// 參數：
//   - db：GORM 資料庫連線
//   - revisionID：要刪除的 BOM Revision ID
//
// 回傳：刪除失敗則回傳錯誤
func DeleteComponentsByRevision(db *gorm.DB, revisionID int64) error {
	return db.Transaction(func(tx *gorm.DB) error {
		// 先刪除關聯的 PartLocation
		if err := DeletePartLocationsByRevision(tx, revisionID); err != nil {
			return err
		}
		// 再刪除 RevisionComponent
		return tx.Where("revision_id = ?", revisionID).Delete(&RevisionComponent{}).Error
	})
}

// GetComponentsByRevision 查詢指定 Revision 的所有 RevisionComponent 記錄。
//
// 參數：
//   - db：GORM 資料庫連線
//   - revisionID：要查詢的 BOM Revision ID
//
// 回傳：RevisionComponent 切片或錯誤
func GetComponentsByRevision(db *gorm.DB, revisionID int64) ([]RevisionComponent, error) {
	var comps []RevisionComponent
	if err := db.Where("revision_id = ?", revisionID).Find(&comps).Error; err != nil {
		return nil, err
	}
	return comps, nil
}

// GetComponentsByRevisionWithLocations 查詢指定 Revision 的所有 RevisionComponent 記錄，並 Preload 其 PartLocations。
//
// 參數：
//   - db：GORM 資料庫連線
//   - revisionID：要查詢的 BOM Revision ID
//
// 回傳：含 Locations 的 RevisionComponent 切片或錯誤
func GetComponentsByRevisionWithLocations(db *gorm.DB, revisionID int64) ([]RevisionComponent, error) {
	var comps []RevisionComponent
	if err := db.Preload("Locations").Where("revision_id = ?", revisionID).Find(&comps).Error; err != nil {
		return nil, err
	}
	return comps, nil
}

// GetComponent 依 ID 查詢單一 RevisionComponent。
//
// 參數：
//   - db：GORM 資料庫連線
//   - id：Component 主鍵 ID
//
// 回傳：RevisionComponent 指標或 ErrComponentNotFound
func GetComponent(db *gorm.DB, id int64) (*RevisionComponent, error) {
	var comp RevisionComponent
	if err := db.First(&comp, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrComponentNotFound
		}
		return nil, err
	}
	return &comp, nil
}

// ─────────────────────────────────────────────
// PartLocation CRUD
// ─────────────────────────────────────────────

// CreatePartLocationsInBatch 批次建立 PartLocation 記錄。
// 呼叫前須確保每筆記錄的 ComponentID 已正確指定對應主料的 RevisionComponent.ID。
//
// 參數：
//   - db：GORM 資料庫連線
//   - locations：要建立的 PartLocation 切片
//
// 回傳：建立失敗則回傳錯誤
func CreatePartLocationsInBatch(db *gorm.DB, locations []PartLocation) error {
	if len(locations) == 0 {
		return nil
	}
	return db.CreateInBatches(&locations, 500).Error
}

// GetPartLocationsByComponentIDs 批量查詢指定 Component IDs 的所有 PartLocation 記錄。
//
// 參數：
//   - db：GORM 資料庫連線
//   - componentIDs：要查詢的 Component ID 列表
//
// 回傳：PartLocation 切片或錯誤
func GetPartLocationsByComponentIDs(db *gorm.DB, componentIDs []int64) ([]PartLocation, error) {
	if len(componentIDs) == 0 {
		return nil, nil
	}
	var locations []PartLocation
	if err := db.Where("component_id IN ?", componentIDs).Find(&locations).Error; err != nil {
		return nil, err
	}
	return locations, nil
}

// DeletePartLocationsByRevision 刪除指定 Revision 下所有 Component 關聯的 PartLocation 記錄。
//
// 參數：
//   - db：GORM 資料庫連線
//   - revisionID：要刪除的 BOM Revision ID
//
// 回傳：刪除失敗則回傳錯誤
func DeletePartLocationsByRevision(db *gorm.DB, revisionID int64) error {
	return db.Where(
		"component_id IN (?)",
		db.Model(&RevisionComponent{}).Select("id").Where("revision_id = ?", revisionID),
	).Delete(&PartLocation{}).Error
}

// CleanupStats 記錄資料庫髒資料清理作業的執行統計數據。
type CleanupStats struct {
	// RemovedOrphanMainCount 被清理的 0 點位孤兒主料（role='M' 且無任何 PartLocation）筆數
	RemovedOrphanMainCount int64
	// RemovedOrphanSecondCount 連帶被清理的孤兒主料所屬替代料（role='S'）筆數
	RemovedOrphanSecondCount int64
	// RemovedInvalidSelectionCount 被清理的無效 MatrixSelection 筆數（指向無上件點位、純 NI 主料或無效替代料）
	RemovedInvalidSelectionCount int64
}

// GetInstalledMainComponentIDSet 查詢指定 Revision 中具備至少一筆有效上件點位
// （role='M' 且存在 bom_status != 'X' 之 PartLocation）的主料 RevisionComponent.ID 集合。
//
// 參數：
//   - database: GORM 資料庫實例
//   - revisionID: 目標 BOM Revision ID
//
// 回傳：
//   - map[int64]bool: 有效上件主料的 ComponentID 集合
//   - error: 若查詢失敗則回傳錯誤
func GetInstalledMainComponentIDSet(database *gorm.DB, revisionID int64) (map[int64]bool, error) {
	var ids []int64
	if err := database.Table("revision_components AS rc").
		Select("DISTINCT rc.id").
		Joins("INNER JOIN part_locations AS pl ON pl.component_id = rc.id").
		Where("rc.revision_id = ? AND rc.role = ? AND UPPER(TRIM(pl.bom_status)) != ?", revisionID, "M", "X").
		Pluck("rc.id", &ids).Error; err != nil {
		return nil, err
	}

	result := make(map[int64]bool, len(ids))
	for _, id := range ids {
		result[id] = true
	}
	return result, nil
}

// CleanInvalidMatrixSelectionsByRevision 刪除指定 Revision 中所有無效的 MatrixSelection 紀錄。
//
// 無效條件（滿足任一即清理）：
//  1. 主料（main_material_id）在該 Revision 已不存在，或已無任何有效上件點位（全數為 bom_status='X' 或 0 點位）。
//  2. 被選中物料（selected_material_id）既非該主料本身，亦非該有效上件主料底下的直屬替代料（role='S'）。
//
// 參數：
//   - database: GORM 資料庫實例
//   - revisionID: 目標 BOM Revision ID
//
// 回傳：
//   - int64: 實際刪除的 MatrixSelection 筆數
//   - error: 若刪除失敗則回傳錯誤
func CleanInvalidMatrixSelectionsByRevision(database *gorm.DB, revisionID int64) (int64, error) {
	res := database.Exec(`
		DELETE FROM matrix_selections
		WHERE revision_id = ?
		  AND (
		    NOT EXISTS (
		      SELECT 1
		      FROM revision_components rc
		      INNER JOIN part_locations pl ON pl.component_id = rc.id
		      WHERE rc.revision_id = matrix_selections.revision_id
		        AND rc.material_id = matrix_selections.main_material_id
		        AND rc.role = 'M'
		        AND UPPER(TRIM(pl.bom_status)) != 'X'
		    )
		    OR (
		      matrix_selections.selected_material_id != matrix_selections.main_material_id
		      AND NOT EXISTS (
		        SELECT 1
		        FROM revision_components s
		        INNER JOIN revision_components m ON m.id = s.parent_component_id
		        INNER JOIN part_locations pl ON pl.component_id = m.id
		        WHERE s.revision_id = matrix_selections.revision_id
		          AND s.role = 'S'
		          AND s.material_id = matrix_selections.selected_material_id
		          AND m.revision_id = matrix_selections.revision_id
		          AND m.role = 'M'
		          AND m.material_id = matrix_selections.main_material_id
		          AND UPPER(TRIM(pl.bom_status)) != 'X'
		      )
		    )
		  )
	`, revisionID)
	return res.RowsAffected, res.Error
}

// CleanupInvalidComponentsAndSelections 在單一交易中清理資料庫內所有遺留的髒資料：
//  1. 找出並刪除所有 0 點位孤兒主料（role='M' 且無任何 PartLocation）及其附屬替代料（role='S'）。
//  2. 找出並刪除所有指向無效主料（0 點位或純 NI 'X'）或無效替代料的 MatrixSelection。
//
// 參數：
//   - database: GORM 資料庫實例
//
// 回傳：
//   - *CleanupStats: 清理作業各項目刪除筆數統計
//   - error: 若資料庫操作失敗則回傳錯誤（自動 Rollback）
func CleanupInvalidComponentsAndSelections(database *gorm.DB) (*CleanupStats, error) {
	stats := &CleanupStats{}
	if database == nil {
		return stats, nil
	}

	err := database.Transaction(func(tx *gorm.DB) error {
		// 1. 查詢所有沒有任何 PartLocation 的孤兒主料 ID
		var orphanMainIDs []int64
		if err := tx.Raw(`
			SELECT rc.id
			FROM revision_components rc
			LEFT JOIN part_locations pl ON pl.component_id = rc.id
			WHERE rc.role = 'M' AND pl.id IS NULL
		`).Scan(&orphanMainIDs).Error; err != nil {
			return err
		}

		// 2. 分批清理孤兒主料所屬替代料與孤兒主料自身（避免超過 SQLite IN 參數上限）
		const batchSize = 500
		for start := 0; start < len(orphanMainIDs); start += batchSize {
			end := start + batchSize
			if end > len(orphanMainIDs) {
				end = len(orphanMainIDs)
			}
			batch := orphanMainIDs[start:end]

			secRes := tx.Where("role = ? AND parent_component_id IN ?", "S", batch).Delete(&RevisionComponent{})
			if secRes.Error != nil {
				return secRes.Error
			}
			stats.RemovedOrphanSecondCount += secRes.RowsAffected

			mainRes := tx.Where("id IN ?", batch).Delete(&RevisionComponent{})
			if mainRes.Error != nil {
				return mainRes.Error
			}
			stats.RemovedOrphanMainCount += mainRes.RowsAffected
		}

		// 3. 清理全域所有指向無效主料（無上件點位／純 NI）或無效替代料的 MatrixSelection
		selRes := tx.Exec(`
			DELETE FROM matrix_selections
			WHERE NOT EXISTS (
			    SELECT 1
			    FROM revision_components rc
			    INNER JOIN part_locations pl ON pl.component_id = rc.id
			    WHERE rc.revision_id = matrix_selections.revision_id
			      AND rc.material_id = matrix_selections.main_material_id
			      AND rc.role = 'M'
			      AND UPPER(TRIM(pl.bom_status)) != 'X'
			  )
			  OR (
			    matrix_selections.selected_material_id != matrix_selections.main_material_id
			    AND NOT EXISTS (
			      SELECT 1
			      FROM revision_components s
			      INNER JOIN revision_components m ON m.id = s.parent_component_id
			      INNER JOIN part_locations pl ON pl.component_id = m.id
			      WHERE s.revision_id = matrix_selections.revision_id
			        AND s.role = 'S'
			        AND s.material_id = matrix_selections.selected_material_id
			        AND m.revision_id = matrix_selections.revision_id
			        AND m.role = 'M'
			        AND m.material_id = matrix_selections.main_material_id
			        AND UPPER(TRIM(pl.bom_status)) != 'X'
			    )
			  )
		`)
		if selRes.Error != nil {
			return selRes.Error
		}
		stats.RemovedInvalidSelectionCount = selRes.RowsAffected

		return nil
	})
	if err != nil {
		return nil, err
	}

	return stats, nil
}
