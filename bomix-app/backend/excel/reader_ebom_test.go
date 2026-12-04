package excel

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/xuri/excelize/v2"
	"gorm.io/gorm"

	"bomix-app/backend/db"
	"bomix-app/backend/logger"
	"bomix-app/backend/task"
	"bomix-app/backend/types"
)

// TestParseHeader tests header parsing from EBOM format
func TestParseHeader(t *testing.T) {
	f := excelize.NewFile()
	wb := &ExcelizeWorkbook{f: f}
	_ = wb
	defer f.Close()

	f.NewSheet("SMD")

	// Set header values according to product-spec 7.1.1
	f.SetCellValue("SMD", "B3", "Product Code: TANGLED")
	f.SetCellValue("SMD", "B4", "Description: MBD,Tangled,Test Board")
	f.SetCellValue("SMD", "D3", "Schematic Version: 1.0")
	f.SetCellValue("SMD", "J3", "Phase: PV")
	f.SetCellValue("SMD", "F3", "PCB Version: 2.1")
	f.SetCellValue("SMD", "F4", "PCA PN: ABC-123")
	f.SetCellValue("SMD", "H3", "BOM Version: 0.3")
	f.SetCellValue("SMD", "H4", "Date: 2026-01-15")

	reader := &EBOMReader{}
	phase, version, description, schematicVersion, pcbVersion, pcaPn, date, projectCode, err := reader.parseHeader(wb, "SMD")

	if err != nil {
		t.Fatalf("parseHeader failed: %v", err)
	}

	if projectCode != "TANGLED" {
		t.Errorf("Expected projectCode 'TANGLED', got '%s'", projectCode)
	}
	if description != "MBD,Tangled,Test Board" {
		t.Errorf("Expected description 'MBD,Tangled,Test Board', got '%s'", description)
	}
	if schematicVersion != "1.0" {
		t.Errorf("Expected schematicVersion '1.0', got '%s'", schematicVersion)
	}
	if phase != "PV" {
		t.Errorf("Expected phase 'PV', got '%s'", phase)
	}
	if pcbVersion != "2.1" {
		t.Errorf("Expected pcbVersion '2.1', got '%s'", pcbVersion)
	}
	if pcaPn != "ABC-123" {
		t.Errorf("Expected pcaPn 'ABC-123', got '%s'", pcaPn)
	}
	if version != "0.3" {
		t.Errorf("Expected version '0.3', got '%s'", version)
	}
	if date != "2026-01-15" {
		t.Errorf("Expected date '2026-01-15', got '%s'", date)
	}
}

// TestParseHeaderVariations tests header parsing with missing colon spaces or direct values
func TestParseHeaderVariations(t *testing.T) {
	tests := []struct {
		name          string
		rawPhase      string
		expectedPhase string
	}{
		{"With Space J3", "Phase: EVT", "EVT"},
		{"Without Space J3", "Phase:DVT", "DVT"},
		{"Multiple Spaces J3", "Phase:   PV", "PV"},
		{"Case Variation J3", "phase: MP", "MP"},
		{"Raw Value Without Prefix J3", "EVT", "EVT"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := excelize.NewFile()
			wb := &ExcelizeWorkbook{f: f}
			defer f.Close()

			f.NewSheet("SMD")
			f.SetCellValue("SMD", "J3", tt.rawPhase)

			reader := &EBOMReader{}
			phase, _, _, _, _, _, _, _, err := reader.parseHeader(wb, "SMD")
			if err != nil {
				t.Fatalf("parseHeader failed: %v", err)
			}
			if phase != tt.expectedPhase {
				t.Errorf("Expected phase '%s', got '%s'", tt.expectedPhase, phase)
			}
		})
	}
}

// TestMainVsSecondSource tests Main Source vs 2nd Source determination
func TestMainVsSecondSource(t *testing.T) {
	f := excelize.NewFile()
	wb := &ExcelizeWorkbook{f: f}
	_ = wb
	defer f.Close()

	f.NewSheet("SMD")

	// Set header
	f.SetCellValue("SMD", "H5", "Qty")
	f.SetCellValue("SMD", "J5", "CCL")

	// Row 6: Main Source (has item number)
	f.SetCellValue("SMD", "A6", "1")
	f.SetCellValue("SMD", "B6", "HHPN-001")
	f.SetCellValue("SMD", "E6", "CAPACITOR 10uF")
	f.SetCellValue("SMD", "F6", "Samsung")
	f.SetCellValue("SMD", "G6", "CL10A106MQ8NNNC")
	f.SetCellValue("SMD", "I6", "C1,C2,C3")
	f.SetCellValue("SMD", "J6", "Y")

	// Row 7: 2nd Source (empty item, follows Main Source)
	f.SetCellValue("SMD", "A7", "") // Empty item
	f.SetCellValue("SMD", "B7", "HHPN-001")
	f.SetCellValue("SMD", "E7", "CAPACITOR 10uF Alt")
	f.SetCellValue("SMD", "F7", "Murata")
	f.SetCellValue("SMD", "G7", "GRM188R61A106KE15D")
	f.SetCellValue("SMD", "I7", "")
	f.SetCellValue("SMD", "J7", "N")

	reader := &EBOMReader{}
	matMap := map[string]db.Material{
		"Samsung|CL10A106MQ8NNNC":   {ID: 1, Supplier: "Samsung", SupplierPN: "CL10A106MQ8NNNC"},
		"Murata|GRM188R61A106KE15D": {ID: 2, Supplier: "Murata", SupplierPN: "GRM188R61A106KE15D"},
	}
	mainCompMap := make(map[string]*parsedComponentMain)
	var mainCompList []*parsedComponentMain
	var secondCompList []*parsedComponentSecond
	locSheetMap := make(map[string]string)

	_, _ = reader.parsePhase1Sheet(wb, "SMD", "SMD", "I", true, matMap, mainCompMap, &mainCompList, &secondCompList, locSheetMap, nil, nil)

	if len(mainCompList) != 1 {
		t.Errorf("Expected 1 Main Source component, got %d", len(mainCompList))
	}
	if len(secondCompList) != 1 {
		t.Errorf("Expected 1 Second Source component, got %d", len(secondCompList))
	}
	if len(mainCompList[0].Locations) != 3 {
		t.Errorf("Expected 3 locations, got %d", len(mainCompList[0].Locations))
	}

	if mainCompList[0].Supplier != "Samsung" {
		t.Errorf("Expected Main Source Supplier Samsung, got %s", mainCompList[0].Supplier)
	}
	if secondCompList[0].Supplier != "Murata" {
		t.Errorf("Expected Second Source Supplier Murata, got %s", secondCompList[0].Supplier)
	}
}



// TestAtomizeLocation tests location atomization
func TestAtomizeLocation(t *testing.T) {
	tests := []struct {
		input    string
		expected []string
	}{
		{"C1,C2,C3", []string{"C1", "C2", "C3"}},
		{"C1, C2, C3", []string{"C1", "C2", "C3"}},
		{"C1  ,  C2  ,  C3", []string{"C1", "C2", "C3"}},
		{"C1", []string{"C1"}},
		{"", []string{}},
	}

	for _, test := range tests {
		result := atomizeLocations(test.input)
		if len(result) != len(test.expected) {
			t.Errorf("atomizeLocations(%q) len = %d, expected %d", test.input, len(result), len(test.expected))
			continue
		}
		for i := range result {
			if result[i] != test.expected[i] {
				t.Errorf("atomizeLocations(%q)[%d] = %q, expected %q", test.input, i, result[i], test.expected[i])
			}
		}
	}
}

// TestMergeAlgorithm tests the EBOM merge algorithm (product-spec 7.1.7)
func TestMergeAlgorithm(t *testing.T) {
	// Create in-memory database
	database, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("Failed to connect database: %v", err)
	}

	// Auto migrate
	if err := db.AutoMigrate(database); err != nil {
		t.Fatalf("Failed to auto migrate: %v", err)
	}

	// Create test data
	// Setup: Create project and revision
	project := db.Project{
		Code:        "TEST",
		Description: "Test Project",
	}
	if err := database.Create(&project).Error; err != nil {
		t.Fatalf("Failed to create project: %v", err)
	}

	revision := db.BomRevision{
		ProjectID: project.ID,
		Phase:     "PV",
		Version:   "0.2",
	}
	if err := database.Create(&revision).Error; err != nil {
		t.Fatalf("Failed to create revision: %v", err)
	}

	// 建立物料 (P1=主料, P2=將被刪除的替代料, P3=保留的替代料, P4=新增的替代料)
	mats := []db.Material{
		{ID: 1, Supplier: "SupplierX", SupplierPN: "PN-001", Description: "Main Part P1"},
		{ID: 2, Supplier: "SupplierY", SupplierPN: "PN-002", Description: "Old 2nd Source P2"},
		{ID: 3, Supplier: "SupplierZ", SupplierPN: "PN-003", Description: "Old 2nd Source P3"},
		{ID: 4, Supplier: "SupplierW", SupplierPN: "PN-004", Description: "New 2nd Source P4"},
	}
	for _, m := range mats {
		if err := database.Create(&m).Error; err != nil {
			t.Fatalf("Failed to create material: %v", err)
		}
	}

	// 初始 RevisionComponents: P1 為主料，P2 與 P3 為替代料
	mainComp := db.RevisionComponent{
		RevisionID: revision.ID,
		MaterialID: 1,
		Role:       "M",
		Item:       "1",
	}
	_ = database.Create(&mainComp).Error
	_ = database.Create(&db.PartLocation{
		ComponentID: mainComp.ID,
		Location:    "R1",
		Type:        "SMD",
		BomStatus:   "I",
	}).Error

	secComp2 := db.RevisionComponent{
		RevisionID:        revision.ID,
		MaterialID:        2,
		Role:              "S",
		ParentComponentID: mainComp.ID,
	}
	secComp3 := db.RevisionComponent{
		RevisionID:        revision.ID,
		MaterialID:        3,
		Role:              "S",
		ParentComponentID: mainComp.ID,
	}
	_ = database.Create(&secComp2).Error
	_ = database.Create(&secComp3).Error

	// Create MatrixModels
	modelA := db.MatrixModel{RevisionID: revision.ID, SortOrder: 0, ModelName: "A", Qty: 1}
	modelB := db.MatrixModel{RevisionID: revision.ID, SortOrder: 1, ModelName: "B", Qty: 1}
	modelC := db.MatrixModel{RevisionID: revision.ID, SortOrder: 2, ModelName: "C", Qty: 1}
	_ = database.Create(&modelA).Error
	_ = database.Create(&modelB).Error
	_ = database.Create(&modelC).Error

	// Create MatrixSelections
	selections := []db.MatrixSelection{
		{
			RevisionID:         revision.ID,
			ModelID:            modelA.ID,
			ComponentID:        mainComp.ID,
			MainMaterialID:     1,
			SelectedMaterialID: 1, // 選主料 P1
		},
		{
			RevisionID:         revision.ID,
			ModelID:            modelB.ID,
			ComponentID:        mainComp.ID,
			MainMaterialID:     1,
			SelectedMaterialID: 2, // 選替代料 P2
		},
		{
			RevisionID:         revision.ID,
			ModelID:            modelC.ID,
			ComponentID:        mainComp.ID,
			MainMaterialID:     1,
			SelectedMaterialID: 3, // 選替代料 P3
		},
	}
	for _, sel := range selections {
		_ = database.Create(&sel).Error
	}

	// 模擬新 EBOM 匯入後更新元件：P2 被移除，P4 被加入
	_ = database.Delete(&secComp2).Error
	secComp4 := db.RevisionComponent{
		RevisionID:        revision.ID,
		MaterialID:        4,
		Role:              "S",
		ParentComponentID: mainComp.ID,
	}
	_ = database.Create(&secComp4).Error

	// 執行清理無效 Selection
	reader := &EBOMReader{db: database, revisionID: revision.ID}
	if err := reader.cleanInvalidMatrixSelections(); err != nil {
		t.Fatalf("cleanInvalidMatrixSelections failed: %v", err)
	}

	// 驗證 Selection：
	// Model A (選主料 P1) 應保留
	var selA []db.MatrixSelection
	database.Where("revision_id = ? AND model_id = ?", revision.ID, modelA.ID).Find(&selA)
	if len(selA) != 1 {
		t.Errorf("Expected Model A selection to be preserved, got %d", len(selA))
	}

	// Model B (選已被移除的替代料 P2) 應被刪除
	var selB []db.MatrixSelection
	database.Where("revision_id = ? AND model_id = ?", revision.ID, modelB.ID).Find(&selB)
	if len(selB) != 0 {
		t.Errorf("Expected Model B selection to be deleted, got %d", len(selB))
	}

	// Model C (選保留的替代料 P3) 應保留
	var selC []db.MatrixSelection
	database.Where("revision_id = ? AND model_id = ?", revision.ID, modelC.ID).Find(&selC)
	if len(selC) != 1 {
		t.Errorf("Expected Model C selection to be preserved, got %d", len(selC))
	}

}

// TestImportMatrixSelections tests the Matrix selection import functionality
func TestImportMatrixSelections(t *testing.T) {
	// Create in-memory database
	database, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("Failed to connect database: %v", err)
	}

	// Auto migrate
	if err := db.AutoMigrate(database); err != nil {
		t.Fatalf("Failed to auto migrate: %v", err)
	}

	// Create source revision
	sourceProject := db.Project{
		Code:        "TEST",
		Description: "Test Project",
	}
	if err := database.Create(&sourceProject).Error; err != nil {
		t.Fatalf("Failed to create project: %v", err)
	}

	sourceRevision := db.BomRevision{
		ProjectID: sourceProject.ID,
		Phase:     "PV",
		Version:   "0.1",
	}
	if err := database.Create(&sourceRevision).Error; err != nil {
		t.Fatalf("Failed to create source revision: %v", err)
	}

	// Create target revision
	targetRevision := db.BomRevision{
		ProjectID: sourceProject.ID,
		Phase:     "PV",
		Version:   "0.2",
	}
	if err := database.Create(&targetRevision).Error; err != nil {
		t.Fatalf("Failed to create target revision: %v", err)
	}

	// 建立物料
	mat := db.Material{
		Supplier:    "Samsung",
		SupplierPN:  "CL10A106MQ8NNNC",
		Description: "CAPACITOR 10uF",
	}
	if err := database.Create(&mat).Error; err != nil {
		t.Fatalf("Failed to create material: %v", err)
	}

	// Create component in source revision
	sourceComp := db.RevisionComponent{
		RevisionID: sourceRevision.ID,
		MaterialID: mat.ID,
		Role:       "M",
	}
	if err := database.Create(&sourceComp).Error; err != nil {
		t.Fatalf("Failed to create source component: %v", err)
	}

	// Create MatrixModels in source revision
	sourceModelA := db.MatrixModel{
		RevisionID: sourceRevision.ID,
		SortOrder:  0,
		ModelName:  "A",
		Qty:        1,
	}
	sourceModelB := db.MatrixModel{
		RevisionID: sourceRevision.ID,
		SortOrder:  1,
		ModelName:  "B",
		Qty:        2,
	}
	if err := database.Create(&sourceModelA).Error; err != nil {
		t.Fatalf("Failed to create source model A: %v", err)
	}
	if err := database.Create(&sourceModelB).Error; err != nil {
		t.Fatalf("Failed to create source model B: %v", err)
	}

	// Create MatrixSelections in source revision
	sourceSelections := []db.MatrixSelection{
		{
			RevisionID:         sourceRevision.ID,
			ModelID:            sourceModelA.ID,
			ComponentID:        sourceComp.ID,
			MainMaterialID:     mat.ID,
			SelectedMaterialID: mat.ID,
		},
		{
			RevisionID:         sourceRevision.ID,
			ModelID:            sourceModelB.ID,
			ComponentID:        sourceComp.ID,
			MainMaterialID:     mat.ID,
			SelectedMaterialID: mat.ID,
		},
	}
	for _, sel := range sourceSelections {
		if err := database.Create(&sel).Error; err != nil {
			t.Fatalf("Failed to create source selection: %v", err)
		}
	}

	// Create matching component in target revision
	targetComp := db.RevisionComponent{
		RevisionID: targetRevision.ID,
		MaterialID: mat.ID,
		Role:       "M",
	}
	if err := database.Create(&targetComp).Error; err != nil {
		t.Fatalf("Failed to create target component: %v", err)
	}
	if err := database.Create(&db.PartLocation{
		ComponentID: targetComp.ID,
		Location:    "C1",
		Type:        "SMD",
		BomStatus:   "I",
	}).Error; err != nil {
		t.Fatalf("Failed to create target part location: %v", err)
	}

	// Create MatrixModels in target revision
	targetModelA := db.MatrixModel{
		RevisionID: targetRevision.ID,
		SortOrder:  0,
		ModelName:  "A",
		Qty:        1,
	}
	targetModelB := db.MatrixModel{
		RevisionID: targetRevision.ID,
		SortOrder:  1,
		ModelName:  "B",
		Qty:        2,
	}
	targetModelC := db.MatrixModel{
		RevisionID: targetRevision.ID,
		SortOrder:  2,
		ModelName:  "C",
		Qty:        3,
	}
	if err := database.Create(&targetModelA).Error; err != nil {
		t.Fatalf("Failed to create target model A: %v", err)
	}
	if err := database.Create(&targetModelB).Error; err != nil {
		t.Fatalf("Failed to create target model B: %v", err)
	}
	if err := database.Create(&targetModelC).Error; err != nil {
		t.Fatalf("Failed to create target model C: %v", err)
	}

	// Import Matrix selections from source to target
	if _, err := db.ImportMatrixSelections(database, sourceRevision.ID, targetRevision.ID, nil); err != nil {
		t.Fatalf("ImportMatrixSelections failed: %v", err)
	}

	// Verify target selections
	var targetSelections []db.MatrixSelection
	if err := database.Where("revision_id = ?", targetRevision.ID).Find(&targetSelections).Error; err != nil {
		t.Fatalf("Failed to query target selections: %v", err)
	}

	// Should have 2 selections (Model A and Model B)
	if len(targetSelections) != 2 {
		t.Errorf("Expected 2 target selections, got %d", len(targetSelections))
	}

	// Check that Model C was not imported (no corresponding source selection)
	var modelCSelections []db.MatrixSelection
	if err := database.Where("revision_id = ? AND model_id = ?", targetRevision.ID, targetModelC.ID).Find(&modelCSelections).Error; err != nil {
		t.Fatalf("Failed to query Model C selections: %v", err)
	}

	if len(modelCSelections) != 0 {
		t.Errorf("Expected no Model C selections, got %d", len(modelCSelections))
	}

	// Check that selections are marked as auto-selected
	for _, sel := range targetSelections {
		if !sel.IsAutoSelected {
			t.Errorf("Expected selection to be marked as auto-selected")
		}
	}
}

// TestSafeGetCol tests row helper function
func TestSafeGetCol(t *testing.T) {
	row := []string{"1", "HHPN-001", "", "", "CAPACITOR 10uF", "Samsung"}
	if safeGetCol(row, 0) != "1" {
		t.Errorf("Expected '1', got '%s'", safeGetCol(row, 0))
	}
	if safeGetCol(row, 5) != "Samsung" {
		t.Errorf("Expected 'Samsung', got '%s'", safeGetCol(row, 5))
	}
	if safeGetCol(row, 10) != "" {
		t.Errorf("Expected '', got '%s'", safeGetCol(row, 10))
	}
}

// TestParseStatusSheet tests parsing of NI/PROTO/MP sheets
func TestParseStatusSheet(t *testing.T) {
	f := excelize.NewFile()
	wb := &ExcelizeWorkbook{f: f}
	_ = wb
	defer f.Close()

	f.NewSheet("NI")

	// Set header
	f.SetCellValue("NI", "H5", "Qty")
	f.SetCellValue("NI", "J5", "CCL")

	// Add some parts in NI sheet starting from row 6
	f.SetCellValue("NI", "A6", "1")
	f.SetCellValue("NI", "B6", "HHPN-001")
	f.SetCellValue("NI", "E6", "CAPACITOR")
	f.SetCellValue("NI", "F6", "Samsung")
	f.SetCellValue("NI", "G6", "CL10A106MQ8NNNC")
	f.SetCellValue("NI", "I6", "C1,C2")
	f.SetCellValue("NI", "J6", "Y")

	f.SetCellValue("NI", "A7", "2")
	f.SetCellValue("NI", "B7", "HHPN-002")
	f.SetCellValue("NI", "E7", "RESISTOR")
	f.SetCellValue("NI", "F7", "Yageo")
	f.SetCellValue("NI", "G7", "RC0402FR-0710KL")
	f.SetCellValue("NI", "I7", "R1,R2")
	f.SetCellValue("NI", "J7", "N")

	reader := &EBOMReader{}
	locations := reader.parsePhase2Sheet(wb, "NI", nil)

	if len(locations) != 4 {
		t.Errorf("Expected 4 locations, got %d", len(locations))
	}
}

// isValidLocationFormat checks if locationStr looks like valid component locations
func isValidLocationFormat(locStr string) bool {
	locStr = strings.TrimSpace(locStr)
	if locStr == "" {
		return true // empty location is ok for 2nd source or items without location
	}

	// Descriptions often contain commas, Ohm, ROHS, uF, +/- etc.
	lower := strings.ToLower(locStr)
	if len(locStr) > 35 ||
		strings.Contains(lower, "ohm") ||
		strings.Contains(lower, "rohs") ||
		strings.Contains(lower, "+/-") ||
		strings.Contains(lower, "uf") ||
		strings.Contains(lower, "pf") ||
		strings.Contains(lower, "khz") ||
		strings.Contains(lower, "mhz") ||
		strings.Contains(lower, "dip") ||
		strings.Contains(lower, "smd") {
		return false
	}
	return true
}

func TestCompareXlsLibrariesOnEBOMShort(t *testing.T) {
	filePath := "testdata/EBOM-Short.xls"

	t.Logf("=== 1. Testing extrame/xls ===")
	wbExtrame, err := newExtrameXlsWorkbook(filePath)
	if err != nil {
		t.Skipf("Skipping test: newExtrameXlsWorkbook failed: %v", err)
		return
	}
	defer wbExtrame.Close()

	rowsExtrame, err := wbExtrame.GetRows("BOTTOM")
	if err == nil && len(rowsExtrame) >= 6 {
		t.Logf("extrame/xls BOTTOM Row 6: %v", rowsExtrame[5])
	}

	t.Logf("\n=== 2. Testing shakinm/xlsReader ===")
	wbShakinm, err := newShakinmXlsWorkbook(filePath)
	if err != nil {
		t.Skipf("Skipping test: newShakinmXlsWorkbook failed: %v", err)
		return
	}
	defer wbShakinm.Close()

	rowsShakinm, err := wbShakinm.GetRows("BOTTOM")
	if err == nil && len(rowsShakinm) >= 6 {
		t.Logf("shakinm/xlsReader BOTTOM Row 6: %v", rowsShakinm[5])
	}
}

// TestInspectSERENNO inspects actual column alignment for testdata XLS file
func TestInspectSERENNO(t *testing.T) {
	filePath := "testdata/EBOM-Short.xls"
	
	wb, err := OpenWorkbook(filePath, nil)
	if err != nil {
		t.Skipf("Skipping test: OpenWorkbook failed: %v", err)
		return
	}
	defer wb.Close()

	for _, sheetName := range wb.GetSheetList() {
		rows, err := wb.GetRows(sheetName)
		if err != nil {
			t.Logf("GetRows(%s) failed: %v", sheetName, err)
			continue
		}

		if sheetName != "SMD" {
			continue
		}
		t.Logf("=== Sheet %s (Total rows: %d) ===", sheetName, len(rows))
		if len(rows) >= 5 {
			t.Logf("[%s] Header Row 5: %v", sheetName, rows[4])
		}
		for i := 5; i < len(rows); i++ {
			t.Logf("[%s] Row %d:", sheetName, i+1)
			for j, val := range rows[i] {
				if val != "" {
					headerName := ""
					if len(rows) >= 5 && j < len(rows[4]) {
						headerName = rows[4][j]
					}
					t.Logf("   Col %d [%s / %s]: %q", j, colToLetter(j), headerName, val)
				}
			}
		}
	}
}


func colToLetter(col int) string {
	result := ""
	for col >= 0 {
		result = string(rune('A'+col%26)) + result
		col = col/26 - 1
	}
	return result
}

// TestEBOMReader_Phase2UnestablishedLocationsWarning 測試當 PROTO 或 MP sheet 含有 Phase 1 未建立的 location 時，回傳 WarningError 並記錄警告
func TestEBOMReader_Phase2UnestablishedLocationsWarning(t *testing.T) {
	database, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("Failed to connect database: %v", err)
	}
	if err := db.AutoMigrate(database); err != nil {
		t.Fatalf("AutoMigrate failed: %v", err)
	}

	// 建立系列與專案
	series, err := db.CreateSeries(database, "TEST_SERIES", "Test Series")
	if err != nil {
		t.Fatalf("CreateSeries failed: %v", err)
	}
	_, err = db.GetOrCreateProject(database, series.ID, "TANGLED", "Test Project")
	if err != nil {
		t.Fatalf("GetOrCreateProject failed: %v", err)
	}

	f := excelize.NewFile()
	wb := &ExcelizeWorkbook{f: f}
	defer f.Close()

	// 建立 SMD sheet（表頭與一個 Phase 1 零件 R1）
	f.NewSheet("SMD")
	f.SetCellValue("SMD", "B3", "Product Code: TANGLED")
	f.SetCellValue("SMD", "B4", "Description: Test Board")
	f.SetCellValue("SMD", "D3", "Schematic Version: 1.0")
	f.SetCellValue("SMD", "J3", "Phase: PV")
	f.SetCellValue("SMD", "F3", "PCB Version: 2.1")
	f.SetCellValue("SMD", "F4", "PCA PN: ABC-123")
	f.SetCellValue("SMD", "H3", "BOM Version: 0.1")
	f.SetCellValue("SMD", "H4", "Date: 2026-01-15")

	f.SetCellValue("SMD", "A6", "1")
	f.SetCellValue("SMD", "B6", "HHPN-001")
	f.SetCellValue("SMD", "E6", "RESISTOR 10K")
	f.SetCellValue("SMD", "F6", "Yageo")
	f.SetCellValue("SMD", "G6", "RC0402")
	f.SetCellValue("SMD", "I6", "R1")

	// 建立 PROTO sheet（包含一個未在 Phase 1 建立的位號 R99）
	f.NewSheet("PROTO")
	f.SetCellValue("PROTO", "A6", "1")
	f.SetCellValue("PROTO", "F6", "Yageo")
	f.SetCellValue("PROTO", "G6", "RC0402")
	f.SetCellValue("PROTO", "I6", "R99")

	// 建立 MP sheet（僅存在於 MP 工作表之零件 U99 與其替代料）
	f.NewSheet("MP")
	f.SetCellValue("MP", "A6", "1")
	f.SetCellValue("MP", "F6", "TI")
	f.SetCellValue("MP", "G6", "TPS54331")
	f.SetCellValue("MP", "I6", "U99")
	f.SetCellValue("MP", "J6", "Y")

	// 替代料（Item 為空，無 Location）
	f.SetCellValue("MP", "F7", "MPS")
	f.SetCellValue("MP", "G7", "MP2307")

	logBuffer := logger.NewLogger(100)
	reader := &EBOMReader{
		db:     database,
		logger: logBuffer,
	}

	err = reader.Import(wb)
	if err == nil {
		t.Fatalf("預期 Import 回傳 WarningError (因 PROTO R99 未在 Phase 1 建立)，但得到 nil")
	}

	if !task.IsWarningError(err) {
		t.Fatalf("預期回傳 task.WarningError，實際得到: %T (%v)", err, err)
	}

	errMsg := err.Error()
	if !strings.Contains(errMsg, "PROTO location 'R99' 在 Phase 1 中未建立，略過") {
		t.Errorf("錯誤訊息應包含 PROTO location 'R99' 未建立警告，實際為: %s", errMsg)
	}

	// 驗證 Phase 1 SMD 零件 R1 依然有正常寫入資料庫
	var locR1 db.PartLocation
	if err := database.Where("location = ?", "R1").First(&locR1).Error; err != nil {
		t.Errorf("合法零件 R1 應已建立在資料庫中: %v", err)
	}
	if locR1.BomStatus != "I" {
		t.Errorf("R1 BomStatus 應為 'I'，實際為 %s", locR1.BomStatus)
	}

	// 驗證僅存在於 MP sheet 的零件 U99 確實有在 Phase 1 建立，且 BomStatus='M'，CCL=true
	var locU99 db.PartLocation
	if err := database.Where("location = ?", "U99").First(&locU99).Error; err != nil {
		t.Fatalf("MP 專用零件 U99 應在 Phase 1 成功建立: %v", err)
	}
	if locU99.BomStatus != "M" {
		t.Errorf("U99 BomStatus 應為 'M'，實際為 %s", locU99.BomStatus)
	}
	if !locU99.CCL {
		t.Errorf("U99 CCL 應為 true，實際為 false")
	}

	// 驗證 MP sheet 中的替代料 MPS MP2307 也有成功建立並關聯到 U99 所屬之主料 Component
	var secComp db.RevisionComponent
	if err := database.Where("role = 'S' AND parent_component_id = ?", locU99.ComponentID).First(&secComp).Error; err != nil {
		t.Errorf("MP sheet 替代料應已建立並指向 U99 之 ComponentID: %v", err)
	}
}

func setupEBOMTestDB(t *testing.T) *gorm.DB {
	database, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("Failed to connect database: %v", err)
	}
	if err := db.AutoMigrate(database); err != nil {
		t.Fatalf("AutoMigrate failed: %v", err)
	}
	return database
}

// TestEBOMReader_DuplicateLocation 測試同表與跨工作表 Location 去重與錯誤中斷機制
func TestEBOMReader_DuplicateLocation(t *testing.T) {
	t.Run("同工作表內重複Location應報錯並回傳ErrDuplicateLocation", func(t *testing.T) {
		database := setupEBOMTestDB(t)
		series, err := db.CreateSeries(database, "TEST_SERIES", "Test Series")
		if err != nil {
			t.Fatalf("CreateSeries failed: %v", err)
		}
		_, err = db.GetOrCreateProject(database, series.ID, "TANGLED", "Test Project")
		if err != nil {
			t.Fatalf("GetOrCreateProject failed: %v", err)
		}

		f := excelize.NewFile()
		wb := &ExcelizeWorkbook{f: f}
		defer f.Close()

		f.NewSheet("SMD")
		f.SetCellValue("SMD", "B3", "Product Code: TANGLED")
		f.SetCellValue("SMD", "J3", "Phase: PV")
		f.SetCellValue("SMD", "H3", "BOM Version: 0.1")

		// 第一筆主料包含 R1, R2
		f.SetCellValue("SMD", "A6", "1")
		f.SetCellValue("SMD", "F6", "Yageo")
		f.SetCellValue("SMD", "G6", "RC0402")
		f.SetCellValue("SMD", "I6", "R1, R2")

		// 第二筆主料又包含 R2 (同表重複)
		f.SetCellValue("SMD", "A7", "2")
		f.SetCellValue("SMD", "F7", "Panasonic")
		f.SetCellValue("SMD", "G7", "ERJ-2GE")
		f.SetCellValue("SMD", "I7", "R2, R3")

		logBuffer := logger.NewLogger(100)
		reader := &EBOMReader{
			db:     database,
			logger: logBuffer,
		}

		err = reader.Import(wb)
		if err == nil {
			t.Fatalf("預期 Import 失敗，但得到 nil")
		}
		if !errors.Is(err, types.ErrDuplicateLocation) {
			t.Fatalf("預期錯誤包含 types.ErrDuplicateLocation，實際得到: %v", err)
		}
		if !strings.Contains(err.Error(), "工作表 [SMD] 發現重複的 Location: 'R2' (在工作表內重複定義)") {
			t.Errorf("錯誤訊息不符預期: %s", err.Error())
		}
	})

	t.Run("跨工作表重複Location應報錯並回傳ErrDuplicateLocation", func(t *testing.T) {
		database := setupEBOMTestDB(t)
		series, err := db.CreateSeries(database, "TEST_SERIES", "Test Series")
		if err != nil {
			t.Fatalf("CreateSeries failed: %v", err)
		}
		_, err = db.GetOrCreateProject(database, series.ID, "TANGLED", "Test Project")
		if err != nil {
			t.Fatalf("GetOrCreateProject failed: %v", err)
		}

		f := excelize.NewFile()
		wb := &ExcelizeWorkbook{f: f}
		defer f.Close()

		f.NewSheet("SMD")
		f.SetCellValue("SMD", "B3", "Product Code: TANGLED")
		f.SetCellValue("SMD", "J3", "Phase: PV")
		f.SetCellValue("SMD", "H3", "BOM Version: 0.1")

		// SMD 表包含 R1, R2
		f.SetCellValue("SMD", "A6", "1")
		f.SetCellValue("SMD", "F6", "Yageo")
		f.SetCellValue("SMD", "G6", "RC0402")
		f.SetCellValue("SMD", "I6", "R1, R2")

		// PTH 表包含 R1 (跨表重複)
		f.NewSheet("PTH")
		f.SetCellValue("PTH", "A6", "1")
		f.SetCellValue("PTH", "F6", "Yageo")
		f.SetCellValue("PTH", "G6", "CFR-25")
		f.SetCellValue("PTH", "I6", "R1, R10")

		logBuffer := logger.NewLogger(100)
		reader := &EBOMReader{
			db:     database,
			logger: logBuffer,
		}

		err = reader.Import(wb)
		if err == nil {
			t.Fatalf("預期 Import 失敗，但得到 nil")
		}
		if !errors.Is(err, types.ErrDuplicateLocation) {
			t.Fatalf("預期錯誤包含 types.ErrDuplicateLocation，實際得到: %v", err)
		}
		if !strings.Contains(err.Error(), "發現重複的 Location: 'R1' (工作表 [SMD] 與工作表 [PTH] 重複)") {
			t.Errorf("錯誤訊息不符預期: %s", err.Error())
		}
	})

	t.Run("NI與MP工作表遇到已建立Location自動忽略跳過不中斷", func(t *testing.T) {
		database := setupEBOMTestDB(t)
		series, err := db.CreateSeries(database, "TEST_SERIES", "Test Series")
		if err != nil {
			t.Fatalf("CreateSeries failed: %v", err)
		}
		_, err = db.GetOrCreateProject(database, series.ID, "TANGLED", "Test Project")
		if err != nil {
			t.Fatalf("GetOrCreateProject failed: %v", err)
		}

		f := excelize.NewFile()
		wb := &ExcelizeWorkbook{f: f}
		defer f.Close()

		f.NewSheet("SMD")
		f.SetCellValue("SMD", "B3", "Product Code: TANGLED")
		f.SetCellValue("SMD", "J3", "Phase: PV")
		f.SetCellValue("SMD", "H3", "BOM Version: 0.1")
		f.SetCellValue("SMD", "A6", "1")
		f.SetCellValue("SMD", "F6", "Yageo")
		f.SetCellValue("SMD", "G6", "RC0402")
		f.SetCellValue("SMD", "I6", "R1")

		// NI 表包含 R1 (已在 SMD 建立，應自動略過) 以及 D1 (新位號，應建立)
		f.NewSheet("NI")
		f.SetCellValue("NI", "A6", "1")
		f.SetCellValue("NI", "F6", "Vishay")
		f.SetCellValue("NI", "G6", "RC0402-ALT")
		f.SetCellValue("NI", "I6", "R1")
		f.SetCellValue("NI", "A7", "2")
		f.SetCellValue("NI", "F7", "Diodes")
		f.SetCellValue("NI", "G7", "1N4148")
		f.SetCellValue("NI", "I7", "D1")

		// MP 表包含 U1 (新位號，建立為 'M') 以及重複的 U1 (在 MP 內重複，應自動略過)
		f.NewSheet("MP")
		f.SetCellValue("MP", "A6", "1")
		f.SetCellValue("MP", "F6", "TI")
		f.SetCellValue("MP", "G6", "TPS54331")
		f.SetCellValue("MP", "I6", "U1")
		f.SetCellValue("MP", "A7", "2")
		f.SetCellValue("MP", "F7", "TI-ALT")
		f.SetCellValue("MP", "G7", "TPS54331-ALT")
		f.SetCellValue("MP", "I7", "U1")

		logBuffer := logger.NewLogger(100)
		reader := &EBOMReader{
			db:     database,
			logger: logBuffer,
		}

		err = reader.Import(wb)
		if err != nil && !task.IsWarningError(err) {
			t.Fatalf("預期 Import 成功 (NI/MP 應自動略過重複位號)，但得到錯誤: %v", err)
		}

		// 驗證 R1 依然是 SMD 之 'I' 狀態，未被 NI 重複覆蓋
		var plR1 db.PartLocation
		if err := database.Where("location = ?", "R1").First(&plR1).Error; err != nil {
			t.Fatalf("R1 應存在於資料庫: %v", err)
		}
		if plR1.BomStatus != "I" {
			t.Errorf("R1 BomStatus 應為 'I'，實際為 %s", plR1.BomStatus)
		}

		// 驗證 D1 成功建立為 NI 之 'X' 狀態
		var plD1 db.PartLocation
		if err := database.Where("location = ?", "D1").First(&plD1).Error; err != nil {
			t.Fatalf("D1 應存在於資料庫: %v", err)
		}
		if plD1.BomStatus != "X" {
			t.Errorf("D1 BomStatus 應為 'X'，實際為 %s", plD1.BomStatus)
		}

		// 驗證 U1 成功建立為 MP 之 'M' 狀態
		var plU1 db.PartLocation
		if err := database.Where("location = ?", "U1").First(&plU1).Error; err != nil {
			t.Fatalf("U1 應存在於資料庫: %v", err)
		}
		if plU1.BomStatus != "M" {
			t.Errorf("U1 BomStatus 應為 'M'，實際為 %s", plU1.BomStatus)
		}
	})

	t.Run("PTH與BOTTOM製程工作表跨表重複Location應報錯", func(t *testing.T) {
		database := setupEBOMTestDB(t)
		series, err := db.CreateSeries(database, "TEST_SERIES", "Test Series")
		if err != nil {
			t.Fatalf("CreateSeries failed: %v", err)
		}
		_, err = db.GetOrCreateProject(database, series.ID, "TANGLED", "Test Project")
		if err != nil {
			t.Fatalf("GetOrCreateProject failed: %v", err)
		}

		f := excelize.NewFile()
		wb := &ExcelizeWorkbook{f: f}
		defer f.Close()

		f.NewSheet("SMD")
		f.SetCellValue("SMD", "B3", "Product Code: TANGLED")
		f.SetCellValue("SMD", "J3", "Phase: PV")
		f.SetCellValue("SMD", "H3", "BOM Version: 0.1")

		f.NewSheet("PTH")
		f.SetCellValue("PTH", "A6", "1")
		f.SetCellValue("PTH", "F6", "Nichicon")
		f.SetCellValue("PTH", "G6", "UVZ")
		f.SetCellValue("PTH", "I6", "C100")

		f.NewSheet("BOTTOM")
		f.SetCellValue("BOTTOM", "A6", "1")
		f.SetCellValue("BOTTOM", "F6", "Rubycon")
		f.SetCellValue("BOTTOM", "G6", "YXA")
		f.SetCellValue("BOTTOM", "I6", "C100") // 跨 PTH 與 BOTTOM 重複

		logBuffer := logger.NewLogger(100)
		reader := &EBOMReader{
			db:     database,
			logger: logBuffer,
		}

		err = reader.Import(wb)
		if err == nil {
			t.Fatalf("預期 Import 失敗，但得到 nil")
		}
		if !errors.Is(err, types.ErrDuplicateLocation) {
			t.Fatalf("預期錯誤包含 types.ErrDuplicateLocation，實際得到: %v", err)
		}
		if !strings.Contains(err.Error(), "發現重複的 Location: 'C100' (工作表 [PTH] 與工作表 [BOTTOM] 重複)") {
			t.Errorf("錯誤訊息不符預期: %s", err.Error())
		}
	})

	t.Run("各工作表無重複Location應正常匯入成功", func(t *testing.T) {
		database := setupEBOMTestDB(t)
		series, err := db.CreateSeries(database, "TEST_SERIES", "Test Series")
		if err != nil {
			t.Fatalf("CreateSeries failed: %v", err)
		}
		_, err = db.GetOrCreateProject(database, series.ID, "TANGLED", "Test Project")
		if err != nil {
			t.Fatalf("GetOrCreateProject failed: %v", err)
		}

		f := excelize.NewFile()
		wb := &ExcelizeWorkbook{f: f}
		defer f.Close()

		f.NewSheet("SMD")
		f.SetCellValue("SMD", "B3", "Product Code: TANGLED")
		f.SetCellValue("SMD", "J3", "Phase: PV")
		f.SetCellValue("SMD", "H3", "BOM Version: 0.1")
		f.SetCellValue("SMD", "A6", "1")
		f.SetCellValue("SMD", "F6", "Yageo")
		f.SetCellValue("SMD", "G6", "RC0402")
		f.SetCellValue("SMD", "I6", "R1, R2")

		f.NewSheet("PTH")
		f.SetCellValue("PTH", "A6", "1")
		f.SetCellValue("PTH", "F6", "Nichicon")
		f.SetCellValue("PTH", "G6", "UVZ")
		f.SetCellValue("PTH", "I6", "C1")

		f.NewSheet("BOTTOM")
		f.SetCellValue("BOTTOM", "A6", "1")
		f.SetCellValue("BOTTOM", "F6", "TDK")
		f.SetCellValue("BOTTOM", "G6", "VLS")
		f.SetCellValue("BOTTOM", "I6", "L1")

		f.NewSheet("NI")
		f.SetCellValue("NI", "A6", "1")
		f.SetCellValue("NI", "F6", "Diodes")
		f.SetCellValue("NI", "G6", "1N4148")
		f.SetCellValue("NI", "I6", "D1")

		f.NewSheet("MP")
		f.SetCellValue("MP", "A6", "1")
		f.SetCellValue("MP", "F6", "TI")
		f.SetCellValue("MP", "G6", "TPS54331")
		f.SetCellValue("MP", "I6", "U1")

		logBuffer := logger.NewLogger(100)
		reader := &EBOMReader{
			db:     database,
			logger: logBuffer,
		}

		err = reader.Import(wb)
		if err != nil {
			t.Fatalf("預期 Import 成功，但得到錯誤: %v", err)
		}

		// 驗證 6 個位號全部成功寫入
		expectedLocs := []string{"R1", "R2", "C1", "L1", "D1", "U1"}
		for _, loc := range expectedLocs {
			var pl db.PartLocation
			if err := database.Where("location = ?", loc).First(&pl).Error; err != nil {
				t.Errorf("位號 %s 應已寫入資料庫: %v", loc, err)
			}
		}
	})
}

// TestEBOM_NILocationDuplicationAndPhase2StrictOverride 測試：
// 1. NI 工作表之 Location 允許與主製程 (SMD/PTH/BOTTOM) 重複並成功成立獨立記錄 (BomStatus="X")
// 2. 主製程 (SMD/PTH) 之間若有重複 Location 依然嚴格報錯 ErrDuplicateLocation
// 3. Phase 2 狀態覆寫依 (Supplier, SupplierPN, Location) 複合鍵嚴格比對
// 4. PROTO 僅覆蓋 BomStatus="I" 的記錄；MP 僅覆蓋 BomStatus="X" 的記錄；CCL 則全面覆蓋
func TestEBOM_NILocationDuplicationAndPhase2StrictOverride(t *testing.T) {
	t.Run("NI 表與 SMD 重複 Location 正常成立紀錄，且 Phase 2 依複合鍵與前置條件嚴格覆寫", func(t *testing.T) {
		database := setupEBOMTestDB(t)
		series, err := db.CreateSeries(database, "TEST_SERIES", "Test Series")
		if err != nil {
			t.Fatalf("CreateSeries failed: %v", err)
		}
		_, err = db.GetOrCreateProject(database, series.ID, "PROJ_DUP_TEST", "Test Project")
		if err != nil {
			t.Fatalf("GetOrCreateProject failed: %v", err)
		}

		f := excelize.NewFile()
		wb := &ExcelizeWorkbook{f: f}
		defer f.Close()

		f.NewSheet("SMD")
		f.SetCellValue("SMD", "B3", "Product Code: PROJ_DUP_TEST")
		f.SetCellValue("SMD", "J3", "Phase: EVT")
		f.SetCellValue("SMD", "H3", "BOM Version: 0.1")
		// SMD 主料 A: @U4, R1
		f.SetCellValue("SMD", "A6", "1")
		f.SetCellValue("SMD", "F6", "SupplierA")
		f.SetCellValue("SMD", "G6", "PN-A")
		f.SetCellValue("SMD", "I6", "@U4, R1")

		f.NewSheet("PTH")
		// PTH 主料 PTH: C1
		f.SetCellValue("PTH", "A6", "1")
		f.SetCellValue("PTH", "F6", "SupplierPTH")
		f.SetCellValue("PTH", "G6", "PN-PTH")
		f.SetCellValue("PTH", "I6", "C1")

		f.NewSheet("NI")
		// NI 主料 B: @U4, R2 （其中 @U4 與 SMD 的主料 A 重複）
		f.SetCellValue("NI", "A6", "1")
		f.SetCellValue("NI", "F6", "SupplierB")
		f.SetCellValue("NI", "G6", "PN-B")
		f.SetCellValue("NI", "I6", "@U4, R2")

		f.NewSheet("PROTO")
		// PROTO 1: 指向 SupplierA / PN-A 的 @U4（原狀態為 "I" -> 應成功覆寫為 "P"）
		f.SetCellValue("PROTO", "F6", "SupplierA")
		f.SetCellValue("PROTO", "G6", "PN-A")
		f.SetCellValue("PROTO", "I6", "@U4")
		// PROTO 2: 指向 SupplierB / PN-B 的 @U4（原狀態為 "X"，非 "I" -> 不應被 PROTO 覆寫，維持 "X"）
		f.SetCellValue("PROTO", "F7", "SupplierB")
		f.SetCellValue("PROTO", "G7", "PN-B")
		f.SetCellValue("PROTO", "I7", "@U4")

		f.NewSheet("MP")
		// MP 1: 指向 SupplierB / PN-B 的 R2（原狀態為 "X" -> 應成功覆寫為 "M"）
		f.SetCellValue("MP", "F6", "SupplierB")
		f.SetCellValue("MP", "G6", "PN-B")
		f.SetCellValue("MP", "I6", "R2")
		// MP 2: 指向 SupplierA / PN-A 的 R1（原狀態為 "I"，非 "X" -> 不應被 MP 覆寫，維持 "I"）
		f.SetCellValue("MP", "F7", "SupplierA")
		f.SetCellValue("MP", "G7", "PN-A")
		f.SetCellValue("MP", "I7", "R1")

		f.NewSheet("CCL")
		// CCL 1: 指向 SupplierA / PN-A 的 @U4（全面覆蓋 -> 應成功設為 ccl=true）
		f.SetCellValue("CCL", "F6", "SupplierA")
		f.SetCellValue("CCL", "G6", "PN-A")
		f.SetCellValue("CCL", "I6", "@U4")

		logBuffer := logger.NewLogger(100)
		reader := &EBOMReader{
			db:     database,
			logger: logBuffer,
		}

		if err := reader.Import(wb); err != nil {
			t.Fatalf("匯入失敗: %v", err)
		}

		// 1. 驗證資料庫中存在兩筆 @U4 紀錄
		var u4Locations []db.PartLocation
		if err := database.Where("location = ?", "@U4").Find(&u4Locations).Error; err != nil {
			t.Fatalf("查詢 @U4 失敗: %v", err)
		}
		if len(u4Locations) != 2 {
			t.Fatalf("預期 @U4 有 2 筆獨立紀錄，實際取得 %d 筆", len(u4Locations))
		}

		// 2. 驗證各自 Component 的 Supplier 與狀態
		for _, loc := range u4Locations {
			var comp db.RevisionComponent
			if err := database.First(&comp, loc.ComponentID).Error; err != nil {
				t.Fatalf("查詢 Component 失敗: %v", err)
			}
			var mat db.Material
			if err := database.First(&mat, comp.MaterialID).Error; err != nil {
				t.Fatalf("查詢 Material 失敗: %v", err)
			}

			if mat.Supplier == "SupplierA" && mat.SupplierPN == "PN-A" {
				// 物料 A 的 @U4 應被 PROTO 覆寫為 "P"，且被 CCL 設為 true
				if loc.BomStatus != "P" {
					t.Errorf("預期 SupplierA 之 @U4 狀態為 'P'，實際為 '%s'", loc.BomStatus)
				}
				if !loc.CCL {
					t.Errorf("預期 SupplierA 之 @U4 CCL 為 true，實際為 false")
				}
			} else if mat.Supplier == "SupplierB" && mat.SupplierPN == "PN-B" {
				// 物料 B 的 @U4 原為 "X"，不符合 PROTO 前置條件，應維持 "X"，CCL 為 false
				if loc.BomStatus != "X" {
					t.Errorf("預期 SupplierB 之 @U4 狀態維持 'X'，實際為 '%s'", loc.BomStatus)
				}
				if loc.CCL {
					t.Errorf("預期 SupplierB 之 @U4 CCL 為 false，實際為 true")
				}
			} else {
				t.Errorf("意外的物料: %s %s", mat.Supplier, mat.SupplierPN)
			}
		}

		// 3. 驗證 R1（原狀態為 "I"，遭 MP 略過，維持 "I"）
		var r1Loc db.PartLocation
		if err := database.Where("location = ?", "R1").First(&r1Loc).Error; err != nil {
			t.Fatalf("查詢 R1 失敗: %v", err)
		}
		if r1Loc.BomStatus != "I" {
			t.Errorf("預期 R1 狀態維持 'I'，實際為 '%s'", r1Loc.BomStatus)
		}

		// 4. 驗證 R2（原狀態為 "X"，符合 MP 前置條件，應覆寫為 "M"）
		var r2Loc db.PartLocation
		if err := database.Where("location = ?", "R2").First(&r2Loc).Error; err != nil {
			t.Fatalf("查詢 R2 失敗: %v", err)
		}
		if r2Loc.BomStatus != "M" {
			t.Errorf("預期 R2 狀態覆寫為 'M'，實際為 '%s'", r2Loc.BomStatus)
		}
	})

	t.Run("主製程 (SMD 與 PTH) 若重複 Location 依然拋出 ErrDuplicateLocation 錯誤", func(t *testing.T) {
		database := setupEBOMTestDB(t)
		series, err := db.CreateSeries(database, "TEST_SERIES", "Test Series")
		if err != nil {
			t.Fatalf("CreateSeries failed: %v", err)
		}
		_, err = db.GetOrCreateProject(database, series.ID, "PROJ_DUP_ERR", "Test Project")
		if err != nil {
			t.Fatalf("GetOrCreateProject failed: %v", err)
		}

		f := excelize.NewFile()
		wb := &ExcelizeWorkbook{f: f}
		defer f.Close()

		f.NewSheet("SMD")
		f.SetCellValue("SMD", "B3", "Product Code: PROJ_DUP_ERR")
		f.SetCellValue("SMD", "J3", "Phase: EVT")
		f.SetCellValue("SMD", "H3", "BOM Version: 0.1")
		f.SetCellValue("SMD", "A6", "1")
		f.SetCellValue("SMD", "F6", "Supplier1")
		f.SetCellValue("SMD", "G6", "PN-1")
		f.SetCellValue("SMD", "I6", "C100")

		f.NewSheet("PTH")
		// PTH 與 SMD 同時使用 C100
		f.SetCellValue("PTH", "A6", "1")
		f.SetCellValue("PTH", "F6", "Supplier2")
		f.SetCellValue("PTH", "G6", "PN-2")
		f.SetCellValue("PTH", "I6", "C100")

		reader := &EBOMReader{
			db: database,
		}

		err = reader.Import(wb)
		if err == nil {
			t.Fatalf("預期主製程重複應拋出錯誤，但成功匯入")
		}
		if !errors.Is(err, types.ErrDuplicateLocation) {
			t.Errorf("預期錯誤包含 ErrDuplicateLocation，實際錯誤: %v", err)
		}
	})
}

// TestEBOM_MPDifferentPartSameLocation_STRATOS 測試真實檔案 STRATOS_EZBOM_SI_0.2_BOM_20261008_1100.WithProtoPart(compared)-2.xls
// 驗證：
// 1. SMD/PROTO 使用試產紅板 (PI, HP10071065, PCB1)，而 MP 使用量產黑板 (PI, T-SLIMTWR-575-G, PCB1)
// 2. 匯入時不應產生 Phase 2 未建立的 WarningError (零警告成功匯入)
// 3. 資料庫中成功分別建立 HP10071065 (BomStatus="P") 與 T-SLIMTWR-575-G (BomStatus="M") 之獨立 PartLocation 記錄
// 4. 兩者皆成功套用 CCL = true
func TestEBOM_MPDifferentPartSameLocation_STRATOS(t *testing.T) {
	database := setupEBOMTestDB(t)
	series, err := db.CreateSeries(database, "TEST_SERIES", "Test Series")
	if err != nil {
		t.Fatalf("CreateSeries failed: %v", err)
	}
	_, err = db.GetOrCreateProject(database, series.ID, "STRATOS", "Test Project")
	if err != nil {
		t.Fatalf("GetOrCreateProject failed: %v", err)
	}

	filePath := filepath.Join("testdata", "STRATOS_EZBOM_SI_0.2_BOM_20261008_1100.WithProtoPart(compared)-2.xls")
	wb, err := OpenWorkbook(filePath, nil)
	if err != nil {
		t.Fatalf("OpenWorkbook failed: %v", err)
	}

	logBuffer := logger.NewLogger(100)
	reader := &EBOMReader{
		db:       database,
		logger:   logBuffer,
		filePath: filePath,
	}

	err = reader.Import(wb)
	if err != nil {
		t.Fatalf("預期匯入成功無警告，但得到錯誤: %v", err)
	}

	// 驗證 PCB1 擁有兩筆獨立記錄（試產紅板 P 與 量產黑板 M）
	var pcbLocations []db.PartLocation
	if err := database.Where("location = ?", "PCB1").Find(&pcbLocations).Error; err != nil {
		t.Fatalf("查詢 PCB1 失敗: %v", err)
	}

	if len(pcbLocations) != 2 {
		t.Fatalf("預期 PCB1 有 2 筆獨立紀錄，實際取得 %d 筆", len(pcbLocations))
	}

	// 驗證兩筆紀錄分別對應到的物料與狀態
	statusCount := make(map[string]int)
	for _, loc := range pcbLocations {
		statusCount[loc.BomStatus]++
		if !loc.CCL {
			t.Errorf("預期 PCB1 (ID: %d) CCL 應為 true", loc.ID)
		}

		// 查出所屬 Component 與 Material
		var comp db.RevisionComponent
		if err := database.Where("id = ?", loc.ComponentID).First(&comp).Error; err != nil {
			t.Fatalf("查詢 Component 失敗: %v", err)
		}
		var mat db.Material
		if err := database.Where("id = ?", comp.MaterialID).First(&mat).Error; err != nil {
			t.Fatalf("查詢 Material 失敗: %v", err)
		}

		if loc.BomStatus == "P" {
			if mat.SupplierPN != "HP10071065" {
				t.Errorf("預期 Proto PCB1 (P) 料號為 HP10071065，實際為 %s", mat.SupplierPN)
			}
		} else if loc.BomStatus == "M" {
			if mat.SupplierPN != "T-SLIMTWR-575-G" {
				t.Errorf("預期 MP PCB1 (M) 料號為 T-SLIMTWR-575-G，實際為 %s", mat.SupplierPN)
			}
		}
	}

	if statusCount["P"] != 1 || statusCount["M"] != 1 {
		t.Errorf("預期 PCB1 包含 1 筆 'P' 與 1 筆 'M'，實際分佈為: %+v", statusCount)
	}
}

// TestEBOM_NISameLocationMultiplePartsAndDedupe 測試：
// 1. NI 工作表同一點位 (U4) 出現多筆不同料號時，各自都能建立獨立的 bom_status='X' PartLocation（不被第一筆覆蓋跳過）。
// 2. 同一列 NI 物料重複寫同點位 (如 "U4,U4") 時，依 (Supplier, SupplierPN, Location) 去重僅建立 1 筆 PartLocation。
// 3. 完全沒有 Location 的 0 點位主料（含其替代料）不會被寫入資料庫。
func TestEBOM_NISameLocationMultiplePartsAndDedupe(t *testing.T) {
	database := setupEBOMTestDB(t)
	series, err := db.CreateSeries(database, "TEST_SERIES", "Test Series")
	if err != nil {
		t.Fatalf("CreateSeries failed: %v", err)
	}
	_, err = db.GetOrCreateProject(database, series.ID, "TARIS", "Test Project")
	if err != nil {
		t.Fatalf("GetOrCreateProject failed: %v", err)
	}

	f := excelize.NewFile()
	wb := &ExcelizeWorkbook{f: f}
	defer f.Close()

	f.NewSheet("SMD")
	f.SetCellValue("SMD", "B3", "Product Code: TARIS")
	f.SetCellValue("SMD", "J3", "Phase: PV1")
	f.SetCellValue("SMD", "H3", "BOM Version: 0.4")
	f.SetCellValue("SMD", "A6", "1362")
	f.SetCellValue("SMD", "F6", "INTEL")
	f.SetCellValue("SMD", "G6", "FHQ970[VER.QADA]")
	f.SetCellValue("SMD", "I6", "U4")
	f.SetCellValue("SMD", "J6", "Y")

	f.NewSheet("NI")
	// NI 1: PCH-900-NVL-1.0 @ U4
	f.SetCellValue("NI", "A6", "1356")
	f.SetCellValue("NI", "F6", "INTEL")
	f.SetCellValue("NI", "G6", "PCH-900-NVL-1.0")
	f.SetCellValue("NI", "I6", "U4")
	f.SetCellValue("NI", "J6", "Y")
	// NI 2: FHNVPSSKUDTWSL[VER.A0,Q9LE] @ U4,U4 (同料同點位重複)
	f.SetCellValue("NI", "A7", "1361")
	f.SetCellValue("NI", "F7", "INTEL")
	f.SetCellValue("NI", "G7", "FHNVPSSKUDTWSL[VER.A0,Q9LE]")
	f.SetCellValue("NI", "I7", "U4,U4")
	f.SetCellValue("NI", "J7", "Y")
	// NI 3: FHW980[VER.QCN3] @ U4
	f.SetCellValue("NI", "A8", "1364")
	f.SetCellValue("NI", "F8", "INTEL")
	f.SetCellValue("NI", "G8", "FHW980[VER.QCN3]")
	f.SetCellValue("NI", "I8", "U4")
	f.SetCellValue("NI", "J8", "Y")
	// NI 4: 空點位主料 + 替代料（不得寫入 DB）
	f.SetCellValue("NI", "A9", "9999")
	f.SetCellValue("NI", "F9", "GHOST")
	f.SetCellValue("NI", "G9", "GHOST-MAIN")
	f.SetCellValue("NI", "I9", "")
	f.SetCellValue("NI", "A10", "")
	f.SetCellValue("NI", "F10", "GHOST")
	f.SetCellValue("NI", "G10", "GHOST-SEC")

	reader := &EBOMReader{
		db:     database,
		logger: logger.NewLogger(100),
	}
	if err := reader.Import(wb); err != nil {
		t.Fatalf("匯入失敗: %v", err)
	}

	// 1. 驗證 U4 共建立 4 筆獨立 PartLocation：1 筆 SMD(I) + 3 筆 NI(X)
	var u4Locs []db.PartLocation
	if err := database.Where("location = ?", "U4").Find(&u4Locs).Error; err != nil {
		t.Fatalf("查詢 U4 失敗: %v", err)
	}
	if len(u4Locs) != 4 {
		t.Fatalf("預期 U4 共 4 筆 PartLocation（1 SMD + 3 NI），實際得到 %d 筆", len(u4Locs))
	}

	// 2. 驗證 FHNVPSSKUDTWSL[VER.A0,Q9LE] 恰好只有 1 筆 bom_status='X' 的 U4 紀錄
	matTarget, err := db.GetMaterialBySupplierPN(database, "INTEL", "FHNVPSSKUDTWSL[VER.A0,Q9LE]")
	if err != nil {
		t.Fatalf("找不到 FHNVPSSKUDTWSL Material: %v", err)
	}
	var compTarget db.RevisionComponent
	if err := database.Where("revision_id = ? AND material_id = ? AND role = ?", reader.revisionID, matTarget.ID, "M").First(&compTarget).Error; err != nil {
		t.Fatalf("找不到 FHNVPSSKUDTWSL RevisionComponent: %v", err)
	}
	var targetLocs []db.PartLocation
	if err := database.Where("component_id = ?", compTarget.ID).Find(&targetLocs).Error; err != nil {
		t.Fatalf("查詢 FHNVPSSKUDTWSL PartLocation 失敗: %v", err)
	}
	if len(targetLocs) != 1 || targetLocs[0].Location != "U4" || targetLocs[0].BomStatus != "X" {
		t.Errorf("預期 FHNVPSSKUDTWSL 有 1 筆 (U4, X)，實際: %+v", targetLocs)
	}

	// 3. 驗證 0 點位主料與其替代料未寫入 revision_components
	var allComps []db.RevisionComponent
	if err := database.Where("revision_id = ?", reader.revisionID).Find(&allComps).Error; err != nil {
		t.Fatalf("查詢 RevisionComponents 失敗: %v", err)
	}
	if len(allComps) != 4 {
		t.Errorf("預期僅寫入 4 筆具備點位的主料（1 SMD + 3 NI），實際寫入 %d 筆", len(allComps))
	}
}

// TestEBOM_AutoImportSkipsPartChangedToNI 測試跨版本情境：
// 前一版為 SMD 上件並已勾選 Model A/B/C，新版移至 NI (X) 且與其他 NI 共用點位；
// 匯入新版並自動繼承 Matrix 後，不得繼承該純 NI 物料之勾選。
func TestEBOM_AutoImportSkipsPartChangedToNI(t *testing.T) {
	database := setupEBOMTestDB(t)
	series, err := db.CreateSeries(database, "TEST_SERIES", "Test Series")
	if err != nil {
		t.Fatalf("CreateSeries failed: %v", err)
	}
	_, err = db.GetOrCreateProject(database, series.ID, "TARIS", "Test Project")
	if err != nil {
		t.Fatalf("GetOrCreateProject failed: %v", err)
	}

	// 1. 匯入舊版 PV1 0.3：PART-OLD 位於 SMD U4
	fOld := excelize.NewFile()
	fOld.NewSheet("SMD")
	fOld.SetCellValue("SMD", "B3", "Product Code: TARIS")
	fOld.SetCellValue("SMD", "J3", "Phase: PV1")
	fOld.SetCellValue("SMD", "H3", "BOM Version: 0.3")
	fOld.SetCellValue("SMD", "A6", "1")
	fOld.SetCellValue("SMD", "F6", "INTEL")
	fOld.SetCellValue("SMD", "G6", "PART-OLD")
	fOld.SetCellValue("SMD", "I6", "U4")
	fOld.SetCellValue("SMD", "J6", "Y")

	readerOld := &EBOMReader{db: database, logger: logger.NewLogger(100)}
	if err := readerOld.Import(&ExcelizeWorkbook{f: fOld}); err != nil {
		fOld.Close()
		t.Fatalf("匯入舊版失敗: %v", err)
	}
	fOld.Close()

	// 在舊版建立 Model A 並勾選 PART-OLD
	matOld, _ := db.GetMaterialBySupplierPN(database, "INTEL", "PART-OLD")
	if err := db.UpsertMatrixModelSelection(database, readerOld.revisionID, 0, matOld.ID, matOld.ID); err != nil {
		t.Fatalf("建立舊版勾選失敗: %v", err)
	}

	// 2. 匯入新版 PV1 0.4：SMD 改用 PART-NEW @ U4，NI 同時列出 PART-NI-1 與 PART-OLD @ U4
	fNew := excelize.NewFile()
	fNew.NewSheet("SMD")
	fNew.SetCellValue("SMD", "B3", "Product Code: TARIS")
	fNew.SetCellValue("SMD", "J3", "Phase: PV1")
	fNew.SetCellValue("SMD", "H3", "BOM Version: 0.4")
	fNew.SetCellValue("SMD", "A6", "1")
	fNew.SetCellValue("SMD", "F6", "INTEL")
	fNew.SetCellValue("SMD", "G6", "PART-NEW")
	fNew.SetCellValue("SMD", "I6", "U4")
	fNew.SetCellValue("SMD", "J6", "Y")

	fNew.NewSheet("NI")
	fNew.SetCellValue("NI", "A6", "2")
	fNew.SetCellValue("NI", "F6", "INTEL")
	fNew.SetCellValue("NI", "G6", "PART-NI-1")
	fNew.SetCellValue("NI", "I6", "U4")
	fNew.SetCellValue("NI", "J6", "Y")
	fNew.SetCellValue("NI", "A7", "3")
	fNew.SetCellValue("NI", "F7", "INTEL")
	fNew.SetCellValue("NI", "G7", "PART-OLD")
	fNew.SetCellValue("NI", "I7", "U4,U4")
	fNew.SetCellValue("NI", "J7", "Y")

	readerNew := &EBOMReader{db: database, logger: logger.NewLogger(100)}
	if err := readerNew.Import(&ExcelizeWorkbook{f: fNew}); err != nil {
		fNew.Close()
		t.Fatalf("匯入新版失敗: %v", err)
	}
	fNew.Close()

	// 驗證新版不應有任何 MatrixSelection 指向 PART-OLD
	sels, err := db.GetMatrixSelectionsByRevision(database, readerNew.revisionID)
	if err != nil {
		t.Fatalf("查詢新版 MatrixSelection 失敗: %v", err)
	}
	if len(sels) != 0 {
		t.Errorf("新版 PART-OLD 已改為純 NI，預期繼承勾選數為 0，實際得到 %d: %+v", len(sels), sels)
	}
}

