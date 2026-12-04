package excel

import (
	"fmt"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"bomix-app/backend/db"
	"bomix-app/backend/task"
	"bomix-app/backend/types"
	"bomix-app/backend/view"
)

// TestParseHeader_BigMatrix tests BigMatrix header parsing
func TestParseHeader_BigMatrix(t *testing.T) {
	f := excelize.NewFile()
	wb := &ExcelizeWorkbook{f: f}
	_ = wb
	defer f.Close()

	f.NewSheet("BigMatrix")

	// Set header values according to product-spec 7.2.2
	f.SetCellValue("BigMatrix", "B3", "BOMs: 4")
	f.SetCellValue("BigMatrix", "B4", "Description: MBD,Tangled,Multi-Board")
	f.SetCellValue("BigMatrix", "E4", "Date: 2026-01-15")

	reader := &BigMatrixReader{}
	description, bomCount, date := reader.parseHeader(wb, "BigMatrix")

	if bomCount != 4 {
		t.Errorf("Expected BOM count 4, got %d", bomCount)
	}
	if description != "MBD,Tangled,Multi-Board" {
		t.Errorf("Expected description 'MBD,Tangled,Multi-Board', got '%s'", description)
	}
	if date != "2026-01-15" {
		t.Errorf("Expected date '2026-01-15', got '%s'", date)
	}
}

// TestParseBOMConfigs tests horizontal multi-BOM configuration parsing
// See product-spec section 7.2.2.1
func TestParseBOMConfigs(t *testing.T) {
	f := excelize.NewFile()
	wb := &ExcelizeWorkbook{f: f}
	_ = wb
	defer f.Close()

	f.NewSheet("BigMatrix")

	// Create 2 BOMs with different Model counts
	// BOM 1: 3 Models (A, B, C) - columns H, I, J
	// BOM 2: 2 Models (A, B) - columns K, L

	// BOM 1 header
	f.SetCellValue("BigMatrix", "H2", "PROJECT_A")
	f.SetCellValue("BigMatrix", "H3", "PV-0.1")
	f.SetCellValue("BigMatrix", "H4", "A")
	f.SetCellValue("BigMatrix", "H5", "1")
	f.SetCellValue("BigMatrix", "I4", "B")
	f.SetCellValue("BigMatrix", "I5", "2")
	f.SetCellValue("BigMatrix", "J4", "C")
	f.SetCellValue("BigMatrix", "J5", "3")

	// BOM 2 header (starts at column K)
	f.SetCellValue("BigMatrix", "K2", "PROJECT_B")
	f.SetCellValue("BigMatrix", "K3", "PV-0.2")
	f.SetCellValue("BigMatrix", "K4", "A")
	f.SetCellValue("BigMatrix", "K5", "2")
	f.SetCellValue("BigMatrix", "L4", "B")
	f.SetCellValue("BigMatrix", "L5", "1")

	reader := &BigMatrixReader{}
	configs, err := reader.parseBOMConfigs(wb, "BigMatrix")

	if err != nil {
		t.Fatalf("parseBOMConfigs failed: %v", err)
	}

	if len(configs) != 2 {
		t.Fatalf("Expected 2 BOM configs, got %d", len(configs))
	}

	// Check BOM 1
	if configs[0].ProjectCode != "PROJECT_A" {
		t.Errorf("Expected BOM 1 project 'PROJECT_A', got '%s'", configs[0].ProjectCode)
	}
	if configs[0].Phase != "PV" {
		t.Errorf("Expected BOM 1 phase 'PV', got '%s'", configs[0].Phase)
	}
	if configs[0].Version != "0.1" {
		t.Errorf("Expected BOM 1 version '0.1', got '%s'", configs[0].Version)
	}
	if configs[0].ModelCount != 3 {
		t.Errorf("Expected BOM 1 model count 3, got %d", configs[0].ModelCount)
	}
	if configs[0].Models[0].ModelName != "A" || configs[0].Models[0].Qty != 1 {
		t.Error("Expected BOM 1 Model A with qty 1")
	}
	if configs[0].Models[1].ModelName != "B" || configs[0].Models[1].Qty != 2 {
		t.Error("Expected BOM 1 Model B with qty 2")
	}
	if configs[0].Models[2].ModelName != "C" || configs[0].Models[2].Qty != 3 {
		t.Error("Expected BOM 1 Model C with qty 3")
	}

	// Check BOM 2
	if configs[1].ProjectCode != "PROJECT_B" {
		t.Errorf("Expected BOM 2 project 'PROJECT_B', got '%s'", configs[1].ProjectCode)
	}
	if configs[1].Phase != "PV" {
		t.Errorf("Expected BOM 2 phase 'PV', got '%s'", configs[1].Phase)
	}
	if configs[1].Version != "0.2" {
		t.Errorf("Expected BOM 2 version '0.2', got '%s'", configs[1].Version)
	}
	if configs[1].ModelCount != 2 {
		t.Errorf("Expected BOM 2 model count 2, got %d", configs[1].ModelCount)
	}
}

// TestParsePartDataRow tests part data row parsing
func TestParsePartDataRow(t *testing.T) {
	reader := &BigMatrixReader{}

	row := []string{
		"1",              // A: Item
		"HHPN-001",       // B: HHPN
		"CAPACITOR 10uF", // C: Description
		"Samsung",        // D: Supplier
		"CL10A106MQ8NNNC", // E: Supplier PN
		"3",              // F: Qty
		"C1,C2,C3",      // G: Location
	}

	data := reader.parsePartDataRow(row)

	if data == nil {
		t.Fatal("Expected non-nil part data")
	}

	if data.item != "1" {
		t.Errorf("Expected item '1', got '%s'", data.item)
	}
	if data.hhpn != "HHPN-001" {
		t.Errorf("Expected hhpn 'HHPN-001', got '%s'", data.hhpn)
	}
	if data.description != "CAPACITOR 10uF" {
		t.Errorf("Expected description 'CAPACITOR 10uF', got '%s'", data.description)
	}
	if data.supplier != "Samsung" {
		t.Errorf("Expected supplier 'Samsung', got '%s'", data.supplier)
	}
	if data.supplierPN != "CL10A106MQ8NNNC" {
		t.Errorf("Expected supplierPN 'CL10A106MQ8NNNC', got '%s'", data.supplierPN)
	}
	if data.qty != 3 {
		t.Errorf("Expected qty 3, got %d", data.qty)
	}
	if data.location != "C1,C2,C3" {
		t.Errorf("Expected location 'C1,C2,C3', got '%s'", data.location)
	}
}

// TestParsePartDataRow_SecondSource tests 2nd Source row parsing
func TestParsePartDataRow_SecondSource(t *testing.T) {
	reader := &BigMatrixReader{}

	// 2nd Source row (empty item)
	row := []string{
		"",               // A: Item (empty for 2nd source)
		"HHPN-001",       // B: HHPN
		"CAPACITOR Alt",  // C: Description
		"Murata",         // D: Supplier
		"GRM188R61A106KE15D", // E: Supplier PN
		"",              // F: Qty
		"",              // G: Location
	}

	data := reader.parsePartDataRow(row)

	if data == nil {
		t.Fatal("Expected non-nil part data")
	}

	if data.item != "" {
		t.Errorf("Expected empty item for 2nd source, got '%s'", data.item)
	}
	if data.supplier != "Murata" {
		t.Errorf("Expected supplier 'Murata', got '%s'", data.supplier)
	}
}

// TestColToCell tests column index to Excel cell conversion
func TestColToCell(t *testing.T) {
	tests := []struct {
		col    int
		row    int
		expect string
	}{
		{7, 2, "H2"},
		{8, 4, "I4"},
		{9, 5, "J5"},
		{10, 6, "K6"},
		{25, 1, "Z1"},
		{26, 1, "AA1"},
	}

	for _, test := range tests {
		result := colToCell(test.col, test.row)
		if result != test.expect {
			t.Errorf("colToCell(%d, %d) = %s, expected %s", test.col, test.row, result, test.expect)
		}
	}
}

// TestImport_BigMatrix_Integration tests full BigMatrix import flow
func TestImport_BigMatrix_Integration(t *testing.T) {
	// Create in-memory database
	database, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("Failed to connect database: %v", err)
	}

	// Auto migrate
	if err := db.AutoMigrate(database); err != nil {
		t.Fatalf("Failed to auto migrate: %v", err)
	}

	// Create series, project, and revision
	series := db.Series{Name: "Test Series"}
	if err := database.Create(&series).Error; err != nil {
		t.Fatalf("Failed to create series: %v", err)
	}

	project := db.Project{
		SeriesID:    series.ID,
		Code:        "TEST_PROJECT",
		Description: "Test Project",
	}
	if err := database.Create(&project).Error; err != nil {
		t.Fatalf("Failed to create project: %v", err)
	}

	revision := db.BomRevision{
		ProjectID: project.ID,
		Phase:     "PV",
		Version:   "0.1",
	}
	if err := database.Create(&revision).Error; err != nil {
		t.Fatalf("Failed to create revision: %v", err)
	}

	// 預先建立 Material 與 RevisionComponent（因為 BigMatrix 匯入不建立/更新 Material）
	mat := db.Material{
		Supplier:   "Samsung",
		SupplierPN: "CL10A106MQ8NNNC",
	}
	if err := database.Create(&mat).Error; err != nil {
		t.Fatalf("Failed to create test material: %v", err)
	}

	comp := db.RevisionComponent{
		RevisionID: revision.ID,
		MaterialID: mat.ID,
		Role:       "M",
	}
	if err := database.Create(&comp).Error; err != nil {
		t.Fatalf("Failed to create test component: %v", err)
	}
	if err := database.Create(&db.PartLocation{
		ComponentID: comp.ID,
		Location:    "C1",
		Type:        "SMD",
		BomStatus:   "I",
	}).Error; err != nil {
		t.Fatalf("Failed to create test location: %v", err)
	}

	// Create test Excel file
	f := excelize.NewFile()
	wb := &ExcelizeWorkbook{f: f}
	_ = wb
	defer f.Close()

	f.NewSheet("BigMatrix")

	// Set header
	f.SetCellValue("BigMatrix", "B3", "BOMs: 1")
	f.SetCellValue("BigMatrix", "B4", "Description: Test BigMatrix")
	f.SetCellValue("BigMatrix", "E4", "Date: 2026-01-15")

	// Create BOM config with 2 Models
	f.SetCellValue("BigMatrix", "H2", "TEST_PROJECT")
	f.SetCellValue("BigMatrix", "H3", "PV-0.1")
	f.SetCellValue("BigMatrix", "H4", "A")
	f.SetCellValue("BigMatrix", "H5", "1")
	f.SetCellValue("BigMatrix", "I4", "B")
	f.SetCellValue("BigMatrix", "I5", "2")

	// Add a part with Matrix selection
	f.SetCellValue("BigMatrix", "A6", "1")
	f.SetCellValue("BigMatrix", "B6", "HHPN-001")
	f.SetCellValue("BigMatrix", "C6", "CAPACITOR 10uF")
	f.SetCellValue("BigMatrix", "D6", "Samsung")
	f.SetCellValue("BigMatrix", "E6", "CL10A106MQ8NNNC")
	f.SetCellValue("BigMatrix", "F6", "3")
	f.SetCellValue("BigMatrix", "G6", "C1,C2,C3")
	f.SetCellValue("BigMatrix", "H6", "V") // Model A selected
	f.SetCellValue("BigMatrix", "I6", "")  // Model B not selected

	// Import
	reader := &BigMatrixReader{
		db: database,
	}

	err = reader.Import(wb)
	if err != nil {
		t.Fatalf("Import failed: %v", err)
	}

	// Verify project was created
	if err := database.Where("code = ?", "TEST_PROJECT").First(&project).Error; err != nil {
		t.Fatalf("Project not found: %v", err)
	}

	// Verify revision was created
	if err := database.Where("project_id = ? AND phase = ? AND version = ?",
		project.ID, "PV", "0.1").First(&revision).Error; err != nil {
		t.Fatalf("Revision not found: %v", err)
	}

	// Verify MatrixModel was created
	var models []db.MatrixModel
	if err := database.Where("revision_id = ?", revision.ID).Find(&models).Error; err != nil {
		t.Fatalf("Failed to query models: %v", err)
	}

	if len(models) != 2 {
		t.Errorf("Expected 2 models, got %d", len(models))
	}

	// Verify MatrixSelection was created
	var selections []db.MatrixSelection
	if err := database.Where("revision_id = ?", revision.ID).Find(&selections).Error; err != nil {
		t.Fatalf("Failed to query selections: %v", err)
	}

	// Should have 1 selection (Model A selected)
	if len(selections) != 1 {
		t.Errorf("Expected 1 selection, got %d", len(selections))
	}
}

// TestImport_BigMatrix_ClearsOldSelections tests that BigMatrix import clears old selections
// See product-spec section 7.0.2
func TestImport_BigMatrix_ClearsOldSelections(t *testing.T) {
	// Create in-memory database
	database, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("Failed to connect database: %v", err)
	}

	// Auto migrate
	if err := db.AutoMigrate(database); err != nil {
		t.Fatalf("Failed to auto migrate: %v", err)
	}

	series := db.Series{Name: "Test Series"}
	_ = database.Create(&series).Error

	// Create project and revision
	project := db.Project{
		SeriesID:    series.ID,
		Code:        "TEST_PROJECT",
		Description: "Test Project",
	}
	if err := database.Create(&project).Error; err != nil {
		t.Fatalf("Failed to create project: %v", err)
	}

	revision := db.BomRevision{
		ProjectID: project.ID,
		Phase:     "PV",
		Version:   "0.1",
	}
	if err := database.Create(&revision).Error; err != nil {
		t.Fatalf("Failed to create revision: %v", err)
	}

	// 預先建立物料與元件
	newMat := db.Material{
		Supplier:   "NewSupplier",
		SupplierPN: "NEW-PN",
	}
	_ = database.Create(&newMat).Error

	newComp := db.RevisionComponent{
		RevisionID: revision.ID,
		MaterialID: newMat.ID,
		Role:       "M",
	}
	_ = database.Create(&newComp).Error
	_ = database.Create(&db.PartLocation{
		ComponentID: newComp.ID,
		Location:    "R1",
		Type:        "SMD",
		BomStatus:   "I",
	}).Error

	// Create existing MatrixModel and Selections
	modelA := db.MatrixModel{
		RevisionID: revision.ID,
		ModelName:  "A",
		Qty:        1,
	}
	if err := database.Create(&modelA).Error; err != nil {
		t.Fatalf("Failed to create model A: %v", err)
	}

	// Create an old selection that should be cleared
	oldSelection := db.MatrixSelection{
		RevisionID:         revision.ID,
		ModelID:            modelA.ID,
		ComponentID:        999,
		MainMaterialID:     999,
		SelectedMaterialID: 999,
	}
	if err := database.Create(&oldSelection).Error; err != nil {
		t.Fatalf("Failed to create old selection: %v", err)
	}

	// Create test Excel file with new selections
	f := excelize.NewFile()
	wb := &ExcelizeWorkbook{f: f}
	_ = wb
	defer f.Close()
	f.NewSheet("BigMatrix")

	f.SetCellValue("BigMatrix", "B3", "BOMs: 1")
	f.SetCellValue("BigMatrix", "H2", "TEST_PROJECT")
	f.SetCellValue("BigMatrix", "H3", "PV-0.1")
	f.SetCellValue("BigMatrix", "H4", "A")
	f.SetCellValue("BigMatrix", "H5", "1")

	// Add a new part with selection
	f.SetCellValue("BigMatrix", "A6", "1")
	f.SetCellValue("BigMatrix", "B6", "HHPN-NEW")
	f.SetCellValue("BigMatrix", "D6", "NewSupplier")
	f.SetCellValue("BigMatrix", "E6", "NEW-PN")
	f.SetCellValue("BigMatrix", "H6", "V")

	// Import
	reader := &BigMatrixReader{
		db: database,
	}

	err = reader.Import(wb)
	if err != nil {
		t.Fatalf("Import failed: %v", err)
	}

	// Verify old selection was deleted
	var remainingSelections []db.MatrixSelection
	if err := database.Where("revision_id = ?", revision.ID).Find(&remainingSelections).Error; err != nil {
		t.Fatalf("Failed to query selections: %v", err)
	}

	for _, sel := range remainingSelections {
		if sel.ComponentID == 999 {
			t.Error("Expected old selection to be deleted")
		}
	}
}

// TestImport_BigMatrix_MultipleModelsQtyAndSelections tests that multiple models in a revision
// maintain distinct Qtys (A:10, B:20, C:30) and their respective selections are properly populated.
func TestImport_BigMatrix_MultipleModelsQtyAndSelections(t *testing.T) {
	database, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("Failed to connect database: %v", err)
	}
	if err := db.AutoMigrate(database); err != nil {
		t.Fatalf("Failed to auto migrate: %v", err)
	}

	series := db.Series{Name: "Test Series"}
	_ = database.Create(&series).Error

	project := db.Project{
		SeriesID: series.ID,
		Code:     "MULTI_MODEL_PROJ",
	}
	if err := database.Create(&project).Error; err != nil {
		t.Fatalf("Failed to create project: %v", err)
	}

	revision := db.BomRevision{
		ProjectID: project.ID,
		Phase:     "PV",
		Version:   "0.1",
	}
	if err := database.Create(&revision).Error; err != nil {
		t.Fatalf("Failed to create revision: %v", err)
	}

	// 預先建立 Material 與 RevisionComponent
	mat1 := db.Material{Supplier: "SupA", SupplierPN: "PN1"}
	mat2 := db.Material{Supplier: "SupB", SupplierPN: "PN2"}
	_ = database.Create(&mat1).Error
	_ = database.Create(&mat2).Error

	comp1 := db.RevisionComponent{RevisionID: revision.ID, MaterialID: mat1.ID, Role: "M"}
	comp2 := db.RevisionComponent{RevisionID: revision.ID, MaterialID: mat2.ID, Role: "M"}
	_ = database.Create(&comp1).Error
	_ = database.Create(&comp2).Error
	_ = database.Create(&db.PartLocation{ComponentID: comp1.ID, Location: "R1", Type: "SMD", BomStatus: "I"}).Error
	_ = database.Create(&db.PartLocation{ComponentID: comp2.ID, Location: "R2", Type: "SMD", BomStatus: "I"}).Error

	// 建立 Excel 檔，其中 Row 2 (H2, I2, J2) 橫向皆被填寫為專案代碼 (模擬併欄/填滿狀況)
	f := excelize.NewFile()
	wb := &ExcelizeWorkbook{f: f}
	defer f.Close()

	f.NewSheet("BigMatrix")
	f.SetCellValue("BigMatrix", "B3", "BOMs: 1")
	f.SetCellValue("BigMatrix", "H2", "MULTI_MODEL_PROJ")
	f.SetCellValue("BigMatrix", "I2", "MULTI_MODEL_PROJ")
	f.SetCellValue("BigMatrix", "J2", "MULTI_MODEL_PROJ")

	f.SetCellValue("BigMatrix", "H3", "PV-0.1")
	f.SetCellValue("BigMatrix", "I3", "PV-0.1")
	f.SetCellValue("BigMatrix", "J3", "PV-0.1")

	// 3 個 Model (A:10, B:20, C:30)
	f.SetCellValue("BigMatrix", "H4", "A")
	f.SetCellValue("BigMatrix", "H5", "10")
	f.SetCellValue("BigMatrix", "I4", "B")
	f.SetCellValue("BigMatrix", "I5", "20")
	f.SetCellValue("BigMatrix", "J4", "C")
	f.SetCellValue("BigMatrix", "J5", "30")

	// Part 1: Model A & Model C 勾選 V
	f.SetCellValue("BigMatrix", "A6", "1")
	f.SetCellValue("BigMatrix", "D6", "SupA")
	f.SetCellValue("BigMatrix", "E6", "PN1")
	f.SetCellValue("BigMatrix", "H6", "V") // Model A
	f.SetCellValue("BigMatrix", "I6", "")  // Model B
	f.SetCellValue("BigMatrix", "J6", "V") // Model C

	// Part 2: Model B 勾選 V
	f.SetCellValue("BigMatrix", "A7", "2")
	f.SetCellValue("BigMatrix", "D7", "SupB")
	f.SetCellValue("BigMatrix", "E7", "PN2")
	f.SetCellValue("BigMatrix", "H7", "")  // Model A
	f.SetCellValue("BigMatrix", "I7", "V") // Model B
	f.SetCellValue("BigMatrix", "J7", "")  // Model C

	reader := &BigMatrixReader{db: database}
	if err := reader.Import(wb); err != nil {
		t.Fatalf("Import failed: %v", err)
	}

	// 1. 驗證 MatrixModel
	var models []db.MatrixModel
	if err := database.Where("revision_id = ?", revision.ID).Order("sort_order ASC").Find(&models).Error; err != nil {
		t.Fatalf("Failed to query models: %v", err)
	}
	if len(models) != 3 {
		t.Fatalf("Expected 3 models, got %d", len(models))
	}

	if models[0].ModelName != "A" || models[0].Qty != 10 {
		t.Errorf("Model A mismatch: name=%s, qty=%d (expected A, 10)", models[0].ModelName, models[0].Qty)
	}
	if models[1].ModelName != "B" || models[1].Qty != 20 {
		t.Errorf("Model B mismatch: name=%s, qty=%d (expected B, 20)", models[1].ModelName, models[1].Qty)
	}
	if models[2].ModelName != "C" || models[2].Qty != 30 {
		t.Errorf("Model C mismatch: name=%s, qty=%d (expected C, 30)", models[2].ModelName, models[2].Qty)
	}

	// 2. 驗證 MatrixSelections 數量 (應有 3 筆: Part1在Model A與C, Part2在Model B)
	var selections []db.MatrixSelection
	if err := database.Where("revision_id = ?", revision.ID).Find(&selections).Error; err != nil {
		t.Fatalf("Failed to query selections: %v", err)
	}
	if len(selections) != 3 {
		t.Errorf("Expected 3 selections, got %d", len(selections))
	}
}

// TestDDDBomx_ImportExportCycle tests the exact roundtrip scenario with testdata/ddd.bomx
func TestDDDBomx_ImportExportCycle(t *testing.T) {
	t.Skip("跳過舊版 ddd.bomx 快照測試（舊 schema 已廢棄）")
	// 檢查 testdata/ddd.bomx 是否存在
	dbPath := "testdata/ddd.bomx"
	database, err := gorm.Open(sqlite.Open(dbPath), &gorm.Config{})
	if err != nil {
		t.Skipf("Skipping test: testdata/ddd.bomx not accessible: %v", err)
	}

	// 統計匯入前原始 DB 各 Revision 的 MatrixSelection 筆數
	var revisions []db.BomRevision
	database.Find(&revisions)
	for _, rev := range revisions {
		var cnt int64
		database.Model(&db.MatrixSelection{}).Where("revision_id = ?", rev.ID).Count(&cnt)
		t.Logf("Original DB Revision ID=%d (Phase=%s, Version=%s) Selections: %d", rev.ID, rev.Phase, rev.Version, cnt)
	}

	// 讀取既有 BigMatrix xlsx (若有)
	f, err := excelize.OpenFile("testdata/ddd_BigMatrix_SI1_0.1_20260807.xlsx")
	if err != nil {
		t.Skipf("Skipping import test: testdata/ddd_BigMatrix_SI1_0.1_20260807.xlsx not found: %v", err)
	}
	defer f.Close()

	wb := &ExcelizeWorkbook{f: f}
	reader := &BigMatrixReader{db: database}

	// 執行匯入
	if err := reader.Import(wb); err != nil && !task.IsWarningError(err) {
		t.Fatalf("Import failed: %v", err)
	}

	// 統計匯入後 DB 各 Revision 的 MatrixSelection 筆數
	for _, rev := range revisions {
		var cnt int64
		database.Model(&db.MatrixSelection{}).Where("revision_id = ?", rev.ID).Count(&cnt)
		t.Logf("After Import DB Revision ID=%d (Phase=%s, Version=%s) Selections: %d", rev.ID, rev.Phase, rev.Version, cnt)
	}
}

// TestInspect_AZ5125 inspects AMAZING_AZ5125-01H.R7G in testdata/ddd.bomx
func TestInspect_AZ5125(t *testing.T) {
	t.Skip("跳過舊版 DB 快照除錯測試")
}

// TestInspect_AZ5125_ExportedMatrix inspects how AZ5125 is converted for export in app.go logic
func TestInspect_AZ5125_ExportedMatrix(t *testing.T) {
	t.Skip("跳過舊版 ddd.bomx 快照測試（舊 schema 已廢棄）")
	dbPath := "testdata/ddd.bomx"
	database, err := gorm.Open(sqlite.Open(dbPath), &gorm.Config{})
	if err != nil {
		t.Skipf("Skipping test: testdata/ddd.bomx not accessible: %v", err)
	}

	viewSvc := view.NewService(database)
	res, err := viewSvc.Query(view.ViewQuery{
		RevisionIDs: []int64{1},
		ViewType:    "ALL",
	})
	if err != nil {
		t.Fatalf("View query failed: %v", err)
	}

	// 模擬 app.go 轉換 PartData 過程
	partDataList := make([]PartData, 0, len(res.PartGroups))
	for idx, pg := range res.PartGroups {
		ssData := make([]SecondSourceData, 0, len(pg.SecondSources))
		for _, ss := range pg.SecondSources {
			ssData = append(ssData, SecondSourceData{
				HHPN:              ss.HHPN,
				Supplier:          ss.Supplier,
				SupplierPn:        ss.SupplierPN,
				Description:       ss.Description,
				Remark:            ss.Remark,
				SourceRevisionIDs: ss.SourceRevisionIDs,
			})
		}
		partDataList = append(partDataList, PartData{
			Item:          fmt.Sprintf("%d", idx+1),
			HHPN:          pg.HHPN,
			Description:   pg.Description,
			Supplier:      pg.MainSupplier,
			SupplierPn:    pg.MainSupplierPN,
			Qty:           pg.Qty,
			Location:      pg.Locations,
			Type:          pg.Type,
			BOMStatus:     pg.BOMStatus,
			CCL:           pg.CCL,
			Remark:        pg.Remark,
			SecondSources: ssData,
		})
	}

	// 印出 AZ5125 的 PartData
	for _, pd := range partDataList {
		if strings.Contains(pd.SupplierPn, "AZ5125") {
			t.Logf("PartData: Supplier=%s, SupplierPN=%s, Type=%s, SS Count=%d", pd.Supplier, pd.SupplierPn, pd.Type, len(pd.SecondSources))
			for _, ss := range pd.SecondSources {
				t.Logf("   PartData SS: Supplier=%s, SupplierPN=%s", ss.Supplier, ss.SupplierPn)
			}
		}
	}

	// 呼叫 exportBigMatrixDetailed
	writer, _ := NewWriter(nil)
	revDataList := []RevisionData{
		{
			ID:          "1",
			ProjectCode: "TEST_PROJ",
			Phase:       "SI1",
			Version:     "0.1",
		},
	}
	outPaths, err := writer.exportBigMatrixDetailed(ExportOptions{
		OutputPath: t.TempDir() + "/test_bm.xlsx",
	}, revDataList, partDataList)
	if err != nil {
		t.Fatalf("exportBigMatrixDetailed failed: %v", err)
	}

	fBM, err := excelize.OpenFile(outPaths[0])
	if err != nil {
		t.Fatalf("OpenFile failed: %v", err)
	}
	defer fBM.Close()

	bmRows, _ := fBM.GetRows("BigMatrix")
	t.Logf("BigMatrix Sheet total rows: %d", len(bmRows))
	for rIdx, r := range bmRows {
		if len(r) > 4 {
			supplierPN := r[4]
			if strings.Contains(supplierPN, "AZ5125") || strings.Contains(supplierPN, "SYT21M05ANO") || strings.Contains(supplierPN, "AU0521D5-F") {
				t.Logf("BigMatrix Row %d: Item='%s', Supplier='%s', SupplierPN='%s'", rIdx+1, safeGetCol(r, 0), safeGetCol(r, 3), safeGetCol(r, 4))
			}
		}
	}

	// 呼叫 exportMatrixDetailed
	matrixPaths, err := writer.exportMatrixDetailed(ExportOptions{
		OutputDir: t.TempDir(),
	}, revDataList[0], partDataList)
	if err != nil {
		t.Fatalf("exportMatrixDetailed failed: %v", err)
	}

	fMat, err := excelize.OpenFile(matrixPaths[0])
	if err != nil {
		t.Fatalf("OpenFile Matrix failed: %v", err)
	}
	defer fMat.Close()

	smdRows, _ := fMat.GetRows("SMD")
	t.Logf("SMD Sheet total rows: %d", len(smdRows))
	for rIdx, r := range smdRows {
		if len(r) > 5 {
			supplierPN := r[5]
			if strings.Contains(supplierPN, "AZ5125") || strings.Contains(supplierPN, "SYT21M05ANO") || strings.Contains(supplierPN, "AU0521D5-F") {
				t.Logf("Matrix SMD Row %d: Item='%s', Supplier='%s', SupplierPN='%s'", rIdx+1, safeGetCol(r, 0), safeGetCol(r, 4), safeGetCol(r, 5))
			}
		}
	}
}

// TestAZ5125_FullRoundtripVerify tests export -> import -> export roundtrip for AZ5125 second sources
func TestAZ5125_FullRoundtripVerify(t *testing.T) {
	t.Skip("跳過舊版 ddd.bomx 快照測試（舊 schema 已廢棄）")
	dbPath := "testdata/ddd.bomx"
	database, err := gorm.Open(sqlite.Open(dbPath), &gorm.Config{})
	if err != nil {
		t.Skipf("Skipping test: testdata/ddd.bomx not accessible: %v", err)
	}

	// 1. 第一次匯出 BigMatrix
	viewSvc := view.NewService(database)
	res1, err := viewSvc.Query(view.ViewQuery{RevisionIDs: []int64{1}, ViewType: "ALL"})
	if err != nil {
		t.Fatalf("View query 1 failed: %v", err)
	}

	partDataList1 := convertToPartDataList(res1.PartGroups)
	writer, _ := NewWriter(nil)
	revData1 := RevisionData{ID: "1", ProjectCode: "TEST", Phase: "SI1", Version: "0.1"}

	tmpDir := t.TempDir()
	bmPath1, err := writer.exportBigMatrixDetailed(ExportOptions{OutputPath: tmpDir + "/BM1.xlsx"}, []RevisionData{revData1}, partDataList1)
	if err != nil {
		t.Fatalf("Export BM1 failed: %v", err)
	}

	// 2. 執行匯入 BM1 到 DB
	fBM1, _ := excelize.OpenFile(bmPath1[0])
	wb1 := &ExcelizeWorkbook{f: fBM1}
	reader := &BigMatrixReader{db: database}
	if err := reader.Import(wb1); err != nil {
		t.Fatalf("Import BM1 failed: %v", err)
	}
	fBM1.Close()

	// 3. 第二次從 DB 匯出 BigMatrix 與 Matrix
	res2, err := viewSvc.Query(view.ViewQuery{RevisionIDs: []int64{1}, ViewType: "ALL"})
	if err != nil {
		t.Fatalf("View query 2 failed: %v", err)
	}

	partDataList2 := convertToPartDataList(res2.PartGroups)
	for _, p := range partDataList2 {
		if strings.Contains(p.SupplierPn, "AZ5125") {
			t.Logf("partDataList2 AZ5125: Item=%s, Supp=%s, SuppPN=%s, Type=%q, 2ndSourcesCount=%d",
				p.Item, p.Supplier, p.SupplierPn, p.Type, len(p.SecondSources))
		}
	}
	bmPath2, err := writer.exportBigMatrixDetailed(ExportOptions{OutputPath: tmpDir + "/BM2.xlsx"}, []RevisionData{revData1}, partDataList2)
	if err != nil {
		t.Fatalf("Export BM2 failed: %v", err)
	}

	matPath2, err := writer.exportMatrixDetailed(ExportOptions{OutputDir: tmpDir}, revData1, partDataList2)
	if err != nil {
		t.Fatalf("Export Matrix2 failed: %v", err)
	}

	// 4. 檢驗 BM2 中 AZ5125 的 2nd sources 數量
	fBM2, _ := excelize.OpenFile(bmPath2[0])
	defer fBM2.Close()
	bm2Rows, _ := fBM2.GetRows("BigMatrix")

	az2ndSourceCountBM2 := 0
	for _, r := range bm2Rows {
		if len(r) > 4 {
			supplierPN := r[4]
			item := safeGetCol(r, 0)
			if item == "" && (strings.Contains(supplierPN, "SYT21M05ANO") || strings.Contains(supplierPN, "AU0521D5-F") || strings.Contains(supplierPN, "LESD5Z5") || strings.Contains(supplierPN, "WE1119K95") || strings.Contains(supplierPN, "ESD5471S")) {
				az2ndSourceCountBM2++
			}
		}
	}
	t.Logf("BM2 AZ5125 2nd source rows count: %d", az2ndSourceCountBM2)

	t.Logf("matPath2: %v", matPath2)
	fMat2, err := excelize.OpenFile(matPath2[0])
	if err != nil {
		t.Fatalf("Open matPath2 failed: %v", err)
	}
	defer fMat2.Close()
	az2ndSourceCountMat2 := 0
	for _, sName := range []string{"SMD", "PTH", "BOTTOM"} {
		mat2Rows, _ := fMat2.GetRows(sName)
		for _, r := range mat2Rows {
			item := safeGetCol(r, 0)
			supplierPN := safeGetCol(r, 5)
			if item == "" && (strings.Contains(supplierPN, "SYT21M05ANO") || strings.Contains(supplierPN, "AU0521D5-F") || strings.Contains(supplierPN, "LESD5Z5") || strings.Contains(supplierPN, "WE1119K95") || strings.Contains(supplierPN, "ESD5471S")) {
				az2ndSourceCountMat2++
			}
		}
	}
	t.Logf("Matrix2 AZ5125 2nd source rows count: %d", az2ndSourceCountMat2)

	if az2ndSourceCountBM2 == 0 || az2ndSourceCountMat2 == 0 {
		t.Errorf("AZ5125 2nd sources lost after roundtrip! BM2 count=%d, Matrix2 count=%d", az2ndSourceCountBM2, az2ndSourceCountMat2)
	}
}

// convertToPartDataList 輔助函數
func convertToPartDataList(groups []view.ViewPartGroup) []PartData {
	list := make([]PartData, 0, len(groups))
	for idx, pg := range groups {
		ssData := make([]SecondSourceData, 0, len(pg.SecondSources))
		for _, ss := range pg.SecondSources {
			ssData = append(ssData, SecondSourceData{
				HHPN:              ss.HHPN,
				Supplier:          ss.Supplier,
				SupplierPn:        ss.SupplierPN,
				Description:       ss.Description,
				Remark:            ss.Remark,
				SourceRevisionIDs: ss.SourceRevisionIDs,
			})
		}
		list = append(list, PartData{
			Item:          fmt.Sprintf("%d", idx+1),
			HHPN:          pg.HHPN,
			Description:   pg.Description,
			Supplier:      pg.MainSupplier,
			SupplierPn:    pg.MainSupplierPN,
			Qty:           pg.Qty,
			Location:      pg.Locations,
			Type:          pg.Type,
			BOMStatus:     pg.BOMStatus,
			CCL:           pg.CCL,
			Remark:        pg.Remark,
			SecondSources: ssData,
		})
	}
	return list
}

// TestBigMatrix_SparseModelC_ExportAndRoundtripImport 驗證完整端對端情境：
// 1. 資料庫存在「已隱藏 Model A（含歷史勾選）」與「啟用中 Model C (SortOrder=2, Qty=15)」；
// 2. BigMatrix 匯出僅輸出 1 欄 Model C（H4="C", H5="15", H7="V"），隱藏 A/B 且不洩漏 A 的勾選；
// 3. 將該 BigMatrix Excel 修改後重新匯入同一資料庫，驗證 Model C 準確對應回 SortOrder=2，
//    且資料庫中原本已隱藏的 Model A 與其歷史勾選紀錄依然完整保留並維持 IsHidden=true。
func TestBigMatrix_SparseModelC_ExportAndRoundtripImport(t *testing.T) {
	tmpDir := t.TempDir()
	dbPath := tmpDir + "/sparse_roundtrip.db"
	dbConn, err := db.Open(dbPath)
	if err != nil {
		t.Fatalf("db.Open failed: %v", err)
	}
	defer db.Close(dbConn)
	if err := db.AutoMigrate(dbConn); err != nil {
		t.Fatalf("AutoMigrate failed: %v", err)
	}

	// 建立 Series / Project / Revision
	series, err := db.CreateSeries(dbConn, "S_SPARSE", "Sparse Series")
	if err != nil {
		t.Fatalf("CreateSeries failed: %v", err)
	}
	proj, err := db.GetOrCreateProject(dbConn, series.ID, "P_SPARSE", "Sparse Proj")
	if err != nil {
		t.Fatalf("GetOrCreateProject failed: %v", err)
	}
	rev, err := db.CreateRevision(dbConn, proj.ID, "SI", "0.1", "Sparse Rev")
	if err != nil {
		t.Fatalf("CreateRevision failed: %v", err)
	}

	// 建立主料與 2nd Source 替代料
	_, _, err = db.UpsertMaterials(dbConn, []db.Material{
		{Supplier: "YAGEO", SupplierPN: "R100K-MAIN", HHPN: "HH-MAIN", Description: "Res 100K"},
		{Supplier: "UNIROYAL", SupplierPN: "R100K-ALT", HHPN: "HH-ALT", Description: "Res 100K Alt"},
	}, nil)
	if err != nil {
		t.Fatalf("UpsertMaterials failed: %v", err)
	}
	matMain, _ := db.GetMaterialBySupplierPN(dbConn, "YAGEO", "R100K-MAIN")
	matAlt, _ := db.GetMaterialBySupplierPN(dbConn, "UNIROYAL", "R100K-ALT")

	mainComp := db.RevisionComponent{RevisionID: rev.ID, MaterialID: matMain.ID, Role: "M", Item: "1"}
	if err := dbConn.Create(&mainComp).Error; err != nil {
		t.Fatalf("Create mainComp failed: %v", err)
	}
	altComp := db.RevisionComponent{RevisionID: rev.ID, MaterialID: matAlt.ID, Role: "S", ParentComponentID: mainComp.ID}
	if err := dbConn.Create(&altComp).Error; err != nil {
		t.Fatalf("Create altComp failed: %v", err)
	}
	if err := dbConn.Create(&db.PartLocation{ComponentID: mainComp.ID, Location: "R1", Type: "SMD", BomStatus: "I", CCL: true}).Error; err != nil {
		t.Fatalf("Create PartLocation failed: %v", err)
	}

	// 建立：已隱藏 Model A (SortOrder=0, Qty=10, 選中主料) 與 啟用中 Model C (SortOrder=2, Qty=15, 選中替代料)
	modelA := db.MatrixModel{RevisionID: rev.ID, SortOrder: 0, ModelName: "Model A", Qty: 10, IsHidden: true}
	modelC := db.MatrixModel{RevisionID: rev.ID, SortOrder: 2, ModelName: "Model C", Qty: 15, IsHidden: false}
	if err := dbConn.Create(&modelA).Error; err != nil {
		t.Fatalf("Create modelA failed: %v", err)
	}
	if err := dbConn.Create(&modelC).Error; err != nil {
		t.Fatalf("Create modelC failed: %v", err)
	}
	if err := db.UpsertMatrixSelection(dbConn, rev.ID, modelA.ID, matMain.ID, matMain.ID); err != nil {
		t.Fatalf("UpsertMatrixSelection A failed: %v", err)
	}
	if err := db.UpsertMatrixSelection(dbConn, rev.ID, modelC.ID, matMain.ID, matAlt.ID); err != nil {
		t.Fatalf("UpsertMatrixSelection C failed: %v", err)
	}

	// 1. 透過 ViewService 查詢並匯出 BigMatrix
	viewSvc := view.NewService(dbConn, nil)
	vr, err := viewSvc.Query(view.ViewQuery{RevisionIDs: []int64{rev.ID}, ViewType: view.ViewCCL})
	if err != nil {
		t.Fatalf("ViewService.Query failed: %v", err)
	}
	if len(vr.Revisions) != 1 || len(vr.Revisions[0].ActiveModelOrders) != 1 || vr.Revisions[0].ActiveModelOrders[0] != 2 {
		t.Fatalf("期望 ActiveModelOrders=[2]，實際得到 %+v", vr.Revisions)
	}

	revData := RevisionData{
		ID:                fmt.Sprintf("%d", vr.Revisions[0].ID),
		ProjectCode:       vr.Revisions[0].ProjectCode,
		Phase:             vr.Revisions[0].Phase,
		Version:           vr.Revisions[0].Version,
		ModelNames:        vr.Revisions[0].ModelNames,
		ModelQty:          vr.Revisions[0].ModelQty,
		ModelQtyByOrder:   vr.Revisions[0].ModelQtyByOrder,
		ActiveModelOrders: vr.Revisions[0].ActiveModelOrders,
	}

	// 將 ViewPartGroup 轉為 PartData（比照 loadExportData 排除 IsHidden 勾選）
	parts := make([]PartData, 0, len(vr.PartGroups))
	for idx, pg := range vr.PartGroups {
		selRevOrder := make(map[string]map[int]string)
		selRevMat := make(map[string]map[int]string)
		for _, sel := range pg.Selections {
			if sel.IsHidden || sel.SelectedPN == "" {
				continue
			}
			revKey := fmt.Sprintf("%d", sel.RevisionID)
			if selRevOrder[revKey] == nil {
				selRevOrder[revKey] = make(map[int]string)
			}
			if selRevMat[revKey] == nil {
				selRevMat[revKey] = make(map[int]string)
			}
			selRevOrder[revKey][sel.SortOrder] = sel.SelectedPN
			selRevMat[revKey][sel.SortOrder] = sel.SelectedMaterial
		}
		ssList := make([]SecondSourceData, 0, len(pg.SecondSources))
		for _, ss := range pg.SecondSources {
			ssList = append(ssList, SecondSourceData{
				HHPN:              ss.HHPN,
				Supplier:          ss.Supplier,
				SupplierPn:        ss.SupplierPN,
				Description:       ss.Description,
				SourceRevisionIDs: ss.SourceRevisionIDs,
				SelectionsByOrder: ss.SelectionsByOrder,
			})
		}
		parts = append(parts, PartData{
			Item:                       fmt.Sprintf("%d", idx+1),
			HHPN:                       pg.HHPN,
			Description:                pg.Description,
			Supplier:                   pg.MainSupplier,
			SupplierPn:                 pg.MainSupplierPN,
			Qty:                        pg.Qty,
			Location:                   pg.Locations,
			Type:                       pg.Type,
			BOMStatus:                  pg.BOMStatus,
			CCL:                        pg.CCL,
			SecondSources:              ssList,
			SelectionsByRevAndOrder:    selRevOrder,
			SelectionsByRevAndMaterial: selRevMat,
			MainSelectionsByOrder:      pg.MainSelectionsByOrder,
			SourceRevisionIDs:          pg.SourceRevisionIDs,
		})
	}

	writer, err := NewWriter(nil)
	if err != nil {
		t.Fatalf("NewWriter failed: %v", err)
	}
	bmPath := tmpDir + "/sparse_bigmatrix.xlsx"
	exportedPaths, err := writer.ExportExcel(ExportOptions{
		Format:     types.FormatBigMatrix,
		OutputPath: bmPath,
		Revisions:  []RevisionData{revData},
		PartData:   parts,
	})
	if err != nil {
		t.Fatalf("ExportExcel BigMatrix failed: %v", err)
	}

	// 2. 驗證匯出的 BigMatrix Excel：H 欄必須是 Model C (Qty=15)，主料列 H6 為空、替代料列 H7 為 "V"，I2 為 "Notes"
	fOut, err := excelize.OpenFile(exportedPaths[0])
	if err != nil {
		t.Fatalf("OpenFile exported BigMatrix failed: %v", err)
	}
	h4, _ := fOut.GetCellValue("BigMatrix", "H4")
	h5, _ := fOut.GetCellValue("BigMatrix", "H5")
	h6, _ := fOut.GetCellValue("BigMatrix", "H6")
	h7, _ := fOut.GetCellValue("BigMatrix", "H7")
	i2, _ := fOut.GetCellValue("BigMatrix", "I2")
	fOut.Close()

	if h4 != "C" {
		t.Errorf("BigMatrix H4 應為 'C'，實際得到 %q", h4)
	}
	if h5 != "15" {
		t.Errorf("BigMatrix H5 應為 '15'，實際得到 %q", h5)
	}
	if h6 != "" {
		t.Errorf("BigMatrix H6 (主料列) 應為空，實際得到 %q", h6)
	}
	if h7 != "V" {
		t.Errorf("BigMatrix H7 (替代料列) 應為 'V'，實際得到 %q", h7)
	}
	if i2 != "Notes" {
		t.Errorf("BigMatrix 僅 1 欄有效 Model 時，I2 應緊接 'Notes'，實際得到 %q", i2)
	}

	// 3. 將匯出的 BigMatrix Excel 修改 Model C 的 Qty=20 並把勾選從替代料改回主料，再重新匯入 DB
	fEdit, err := excelize.OpenFile(exportedPaths[0])
	if err != nil {
		t.Fatalf("OpenFile for edit failed: %v", err)
	}
	_ = fEdit.SetCellValue("BigMatrix", "H5", 20)
	_ = fEdit.SetCellValue("BigMatrix", "H6", "V")
	_ = fEdit.SetCellValue("BigMatrix", "H7", nil)
	if err := fEdit.Save(); err != nil {
		t.Fatalf("Save edited BigMatrix failed: %v", err)
	}
	fEdit.Close()

	fReimport, err := excelize.OpenFile(exportedPaths[0])
	if err != nil {
		t.Fatalf("OpenFile for reimport failed: %v", err)
	}
	defer fReimport.Close()

	bmReader := &BigMatrixReader{db: dbConn, result: &types.ImportResult{}}
	if err := bmReader.Import(&ExcelizeWorkbook{f: fReimport}); err != nil {
		t.Fatalf("BigMatrixReader.Import failed: %v", err)
	}

	// 4. 驗證資料庫狀態：
	//    - Model A (SortOrder=0) 仍存在、維持 IsHidden=true、原本勾選主料紀錄完整保留
	//    - Model C 依然對應 SortOrder=2 (未錯位成 0)、Qty 更新為 20、勾選更新為主料
	afterModels, err := db.GetMatrixModels(dbConn, rev.ID)
	if err != nil {
		t.Fatalf("GetMatrixModels after import failed: %v", err)
	}
	if len(afterModels) != 2 {
		t.Fatalf("期望資料庫保留 Model A(隱藏) 與 Model C(啟用) 共 2 筆，實際得到 %d 筆: %+v", len(afterModels), afterModels)
	}
	if afterModels[0].SortOrder != 0 || !afterModels[0].IsHidden || afterModels[0].Qty != 10 {
		t.Errorf("Model A 應維持 SortOrder=0, IsHidden=true, Qty=10，實際得到 %+v", afterModels[0])
	}
	if len(afterModels[0].Selections) != 1 || afterModels[0].Selections[0].SelectedMaterialID != matMain.ID {
		t.Errorf("隱藏的 Model A 應完整保留歷史勾選紀錄，實際得到 %+v", afterModels[0].Selections)
	}
	if afterModels[1].SortOrder != 2 || afterModels[1].IsHidden || afterModels[1].Qty != 20 {
		t.Errorf("Model C 應對應 SortOrder=2, IsHidden=false, Qty=20，實際得到 %+v", afterModels[1])
	}
	if len(afterModels[1].Selections) != 1 || afterModels[1].Selections[0].SelectedMaterialID != matMain.ID {
		t.Errorf("Model C 匯入後應更新勾選為主料 (ID=%d)，實際得到 %+v", matMain.ID, afterModels[1].Selections)
	}
}

// TestImport_BigMatrix_SkipsPureNIAndZeroLocMain 驗證匯入 BigMatrix Excel 時，
// 若某主料在目標 Revision 為純 NI ('X') 或 0 點位主料，即使該欄有 "V"，也不應寫入 MatrixSelection。
func TestImport_BigMatrix_SkipsPureNIAndZeroLocMain(t *testing.T) {
	database, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("Failed to connect database: %v", err)
	}
	if err := db.AutoMigrate(database); err != nil {
		t.Fatalf("Failed to auto migrate: %v", err)
	}

	series := db.Series{Name: "Test Series"}
	_ = database.Create(&series).Error
	project := db.Project{SeriesID: series.ID, Code: "BM_NI_PROJ"}
	_ = database.Create(&project).Error
	revision := db.BomRevision{ProjectID: project.ID, Phase: "PV1", Version: "0.4"}
	_ = database.Create(&revision).Error

	matValid := db.Material{Supplier: "INTEL", SupplierPN: "BM-VALID"}
	matNI := db.Material{Supplier: "INTEL", SupplierPN: "BM-PURE-NI"}
	matZero := db.Material{Supplier: "INTEL", SupplierPN: "BM-ZERO-LOC"}
	_ = database.Create(&matValid).Error
	_ = database.Create(&matNI).Error
	_ = database.Create(&matZero).Error

	compValid := db.RevisionComponent{RevisionID: revision.ID, MaterialID: matValid.ID, Role: "M", Item: "1"}
	compNI := db.RevisionComponent{RevisionID: revision.ID, MaterialID: matNI.ID, Role: "M", Item: "2"}
	compZero := db.RevisionComponent{RevisionID: revision.ID, MaterialID: matZero.ID, Role: "M", Item: "3"}
	_ = database.Create(&compValid).Error
	_ = database.Create(&compNI).Error
	_ = database.Create(&compZero).Error
	_ = database.Create(&db.PartLocation{ComponentID: compValid.ID, Location: "U4", Type: "SMD", BomStatus: "I"}).Error
	_ = database.Create(&db.PartLocation{ComponentID: compNI.ID, Location: "U4", Type: "", BomStatus: "X"}).Error

	f := excelize.NewFile()
	defer f.Close()
	f.NewSheet("BigMatrix")
	f.SetCellValue("BigMatrix", "B3", "BOMs: 1")
	f.SetCellValue("BigMatrix", "H2", "BM_NI_PROJ")
	f.SetCellValue("BigMatrix", "H3", "PV1-0.4")
	f.SetCellValue("BigMatrix", "H4", "A")
	f.SetCellValue("BigMatrix", "H5", "10")

	f.SetCellValue("BigMatrix", "A6", "1")
	f.SetCellValue("BigMatrix", "D6", "INTEL")
	f.SetCellValue("BigMatrix", "E6", "BM-VALID")
	f.SetCellValue("BigMatrix", "H6", "V")

	f.SetCellValue("BigMatrix", "A7", "2")
	f.SetCellValue("BigMatrix", "D7", "INTEL")
	f.SetCellValue("BigMatrix", "E7", "BM-PURE-NI")
	f.SetCellValue("BigMatrix", "H7", "V")

	f.SetCellValue("BigMatrix", "A8", "3")
	f.SetCellValue("BigMatrix", "D8", "INTEL")
	f.SetCellValue("BigMatrix", "E8", "BM-ZERO-LOC")
	f.SetCellValue("BigMatrix", "H8", "V")

	reader := &BigMatrixReader{db: database}
	if err := reader.Import(&ExcelizeWorkbook{f: f}); err != nil {
		t.Fatalf("BigMatrix Import failed: %v", err)
	}

	var sels []db.MatrixSelection
	_ = database.Where("revision_id = ?", revision.ID).Find(&sels).Error
	if len(sels) != 1 || sels[0].MainMaterialID != matValid.ID {
		t.Errorf("預期僅建立 1 筆有效上件主料 BM-VALID 的勾選，實際得到: %+v", sels)
	}
}











