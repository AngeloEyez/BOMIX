package backend

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"

	"bomix-app/backend/config"
	"bomix-app/backend/db"
	"bomix-app/backend/excel"
	"bomix-app/backend/logger"
	"bomix-app/backend/types"
)

// TestGetRecentSeries_MissingAndCorruptedFiles 測試最近開啟檔案的過濾與損毀標記邏輯
func TestGetRecentSeries_MissingAndCorruptedFiles(t *testing.T) {
	tempDir := t.TempDir()

	// 1. 建立一個正常的 BOMIX 資料庫檔案
	validPath := filepath.Join(tempDir, "valid.bomx")
	validDB, err := db.Open(validPath)
	if err != nil {
		t.Fatalf("無法建立測試資料庫: %v", err)
	}
	if err := db.AutoMigrate(validDB); err != nil {
		db.Close(validDB)
		t.Fatalf("無法初始化資料庫結構: %v", err)
	}
	_, err = db.CreateSeries(validDB, "測試系列 A", "描述 A")
	if err != nil {
		db.Close(validDB)
		t.Fatalf("無法建立系列資訊: %v", err)
	}
	db.Close(validDB)

	// 2. 建立一個損毀/無效的檔案 (純文字檔，非 SQLite 資料庫)
	corruptedPath := filepath.Join(tempDir, "corrupted.bomx")
	if err := os.WriteFile(corruptedPath, []byte("this is not a sqlite db"), 0644); err != nil {
		t.Fatalf("無法建立損毀測試檔: %v", err)
	}

	// 3. 設定一個不存在的檔案路徑
	missingPath := filepath.Join(tempDir, "non_existent_file.bomx")

	// 初始化測試 App 與 Config
	log := logger.NewLogger(100)
	cfg := &config.Config{
		RecentFiles: config.RecentFilesConfig{
			MaxRecentFiles: 10,
			RecentFiles:    []string{missingPath, corruptedPath, validPath},
		},
	}
	app := NewApp(nil, log, cfg)

	// 執行 GetRecentSeries
	recentFiles, err := app.GetRecentSeries()
	if err != nil {
		t.Fatalf("GetRecentSeries 傳回非預期錯誤: %v", err)
	}

	// 檢查 1：不存在的檔案路徑是否已被排除在 TOML/Config 的 RecentFiles 清單中
	if len(cfg.RecentFiles.RecentFiles) != 2 {
		t.Errorf("記憶體設定中的 RecentFiles 長度 = %d，預期為 2 (應該只保留存在的兩個檔案)", len(cfg.RecentFiles.RecentFiles))
	}

	// 檢查 2：絕對不能在 missingPath 上自動建立空檔案！
	if _, err := os.Stat(missingPath); !os.IsNotExist(err) {
		t.Errorf("GetRecentSeries() 建立了空檔案: %s，預期該檔案不應被建立", missingPath)
	}

	// 檢查 3：回傳給 UI 的 RecentFile 列表應為 2 筆
	if len(recentFiles) != 2 {
		t.Fatalf("GetRecentSeries() 回傳筆數 = %d，預期為 2", len(recentFiles))
	}

	// 驗證損毀檔案項目
	corruptedItem := recentFiles[0]
	if corruptedItem.Path != corruptedPath {
		t.Errorf("第 1 筆檔案路徑 = %q, 預期 %q", corruptedItem.Path, corruptedPath)
	}
	if !corruptedItem.IsCorrupted {
		t.Errorf("損毀檔案的 IsCorrupted 應為 true，實際為 false")
	}

	// 驗證正常檔案項目
	validItem := recentFiles[1]
	if validItem.Path != validPath {
		t.Errorf("第 2 筆檔案路徑 = %q, 預期 %q", validItem.Path, validPath)
	}
	if validItem.IsCorrupted {
		t.Errorf("正常檔案的 IsCorrupted 應為 false，實際為 true")
	}
	if validItem.Name != "測試系列 A" {
		t.Errorf("正常檔案的 Name = %q, 預期 %q", validItem.Name, "測試系列 A")
	}
}

// TestExportExcel_MultipleMatrixRevisionsTasks 測試當選取多個 BOM Revision 匯出 Matrix 時，
// App.ExportExcel 應會為每一個 selected Revision 依序建立獨立的 Task 任務與檔案
func TestExportExcel_MultipleMatrixRevisionsTasks(t *testing.T) {
	tempDir := t.TempDir()

	validPath := filepath.Join(tempDir, "test_matrix_multi.bomx")
	validDB, err := db.Open(validPath)
	if err != nil {
		t.Fatalf("無法建立測試資料庫: %v", err)
	}
	if err := db.AutoMigrate(validDB); err != nil {
		db.Close(validDB)
		t.Fatalf("無法初始化資料庫結構: %v", err)
	}

	series, err := db.CreateSeries(validDB, "Matrix Multi Test Series", "Series Desc")
	if err != nil {
		db.Close(validDB)
		t.Fatalf("無法建立 Series: %v", err)
	}
	proj := &db.Project{SeriesID: series.ID, Code: "PROJ_MULT", Description: "Proj Desc"}
	if err := validDB.Create(proj).Error; err != nil {
		db.Close(validDB)
		t.Fatalf("無法建立 Project: %v", err)
	}
	rev1, err := db.CreateRevision(validDB, proj.ID, "EVT", "0.1", "Rev 1 Desc")
	if err != nil {
		db.Close(validDB)
		t.Fatalf("無法建立 Rev 1: %v", err)
	}
	rev2, err := db.CreateRevision(validDB, proj.ID, "DVT", "0.2", "Rev 2 Desc")
	if err != nil {
		db.Close(validDB)
		t.Fatalf("無法建立 Rev 2: %v", err)
	}

	log := logger.NewLogger(100)
	cfg := &config.Config{}
	app := NewApp(nil, log, cfg)
	app.db = validDB
	defer db.Close(validDB)

	exportOpts := &ExportOptions{
		Format:      "Matrix",
		RevisionIDs: []int64{rev1.ID, rev2.ID},
		OutputDir:   tempDir,
	}

	taskIDs, err := app.ExportExcel(exportOpts)
	if err != nil {
		t.Fatalf("ExportExcel 失敗: %v", err)
	}

	if len(taskIDs) != 2 {
		t.Fatalf("多 Revision 匯出 Matrix 預期回傳 2 個 Task ID，實際得到 %d 個: %v", len(taskIDs), taskIDs)
	}

	tasks, err := app.ListTasks()
	if err != nil {
		t.Fatalf("ListTasks 失敗: %v", err)
	}

	if len(tasks) < 2 {
		t.Fatalf("Task Manager 中預期至少有 2 個任務，實際有 %d 個", len(tasks))
	}

	foundTask1 := false
	foundTask2 := false
	for _, tk := range tasks {
		if tk.ID == taskIDs[0] {
			foundTask1 = true
		}
		if tk.ID == taskIDs[1] {
			foundTask2 = true
		}
	}

	if !foundTask1 || !foundTask2 {
		t.Errorf("Task Manager 中未正確註冊多個 Matrix 匯出 Task ID: %v vs %v", taskIDs, tasks)
	}

	// 等待非同步任務執行完成
	for i := 0; i < 50; i++ {
		allDone := true
		for _, tk := range app.taskMgr.ListTasks() {
			if tk.Status == "Running" || tk.Status == "Queued" {
				allDone = false
				break
			}
		}
		if allDone {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// TestSaveProjectExportOrder 驗證 Project 匯出排序紀錄之即時儲存與 GetSeriesInfo 讀取
func TestSaveProjectExportOrder(t *testing.T) {
	tempDir := t.TempDir()
	dbPath := filepath.Join(tempDir, "test_order.bomx")

	testDB, err := db.Open(dbPath)
	if err != nil {
		t.Fatalf("無法建立測試資料庫: %v", err)
	}
	defer db.Close(testDB)

	if err := db.AutoMigrate(testDB); err != nil {
		t.Fatalf("無法初始化資料庫結構: %v", err)
	}
	if _, err := db.CreateSeries(testDB, "Test Series", "Desc"); err != nil {
		t.Fatalf("無法建立 Series: %v", err)
	}

	app := &App{
		db:     testDB,
		logger: logger.NewLogger(100),
		cfg:    &config.Config{},
	}

	// 1. 初始狀態 ProjectExportOrder 應為空陣列
	info, err := app.GetSeriesInfo()
	if err != nil {
		t.Fatalf("GetSeriesInfo 失敗: %v", err)
	}
	if len(info.ProjectExportOrder) != 0 {
		t.Errorf("初始 ProjectExportOrder 應為空，實際 got %v", info.ProjectExportOrder)
	}

	// 2. 儲存 Project 匯出排序與 Model 數量紀錄
	expectedSettings := []ProjectExportSetting{
		{
			ProjectCode: "PROJ_B",
			ModelCount:  4,
			RevisionModelCounts: map[string]int{
				"101": 3,
				"102": 4,
			},
		},
		{ProjectCode: "PROJ_A", ModelCount: 2},
		{ProjectCode: "PROJ_C", ModelCount: 5},
	}
	if err := app.SaveProjectExportOrder(expectedSettings); err != nil {
		t.Fatalf("SaveProjectExportOrder 失敗: %v", err)
	}

	// 3. 再次讀取並驗證 Project 順序、ModelCounts 與 RevisionModelCounts
	info2, err := app.GetSeriesInfo()
	if err != nil {
		t.Fatalf("GetSeriesInfo 失敗: %v", err)
	}
	if len(info2.ProjectExportOrder) != 3 {
		t.Fatalf("期望 ProjectExportOrder 元素數為 3，實際 got %d", len(info2.ProjectExportOrder))
	}
	expectedOrder := []string{"PROJ_B", "PROJ_A", "PROJ_C"}
	for i, code := range expectedOrder {
		if info2.ProjectExportOrder[i] != code {
			t.Errorf("Index %d 期望 %s，實際 got %s", i, code, info2.ProjectExportOrder[i])
		}
	}
	if info2.ProjectModelCounts["PROJ_B"] != 4 {
		t.Errorf("期望 PROJ_B ModelCount=4，實際 got %d", info2.ProjectModelCounts["PROJ_B"])
	}
	if info2.ProjectModelCounts["PROJ_A"] != 2 {
		t.Errorf("期望 PROJ_A ModelCount=2，實際 got %d", info2.ProjectModelCounts["PROJ_A"])
	}
	if info2.RevisionModelCounts["101"] != 3 {
		t.Errorf("期望 Revision 101 ModelCount=3，實際 got %d", info2.RevisionModelCounts["101"])
	}
	if info2.RevisionModelCounts["102"] != 4 {
		t.Errorf("期望 Revision 102 ModelCount=4，實際 got %d", info2.RevisionModelCounts["102"])
	}
}

// TestUpdateRevisionMatrixModels 驗證透過 App.UpdateRevisionMatrixModels 進行 Revision Models 的批次更新與資料庫同步
func TestUpdateRevisionMatrixModels(t *testing.T) {
	tempDir := t.TempDir()
	dbPath := filepath.Join(tempDir, "test_app_matrix_models.bomx")

	testDB, err := db.Open(dbPath)
	if err != nil {
		t.Fatalf("無法建立測試資料庫: %v", err)
	}
	defer db.Close(testDB)

	if err := db.AutoMigrate(testDB); err != nil {
		t.Fatalf("無法初始化資料庫結構: %v", err)
	}
	if _, err := db.CreateSeries(testDB, "Test Series", "Desc"); err != nil {
		t.Fatalf("無法建立 Series: %v", err)
	}
	project, err := db.GetOrCreateProject(testDB, 1, "PROJ001", "Test Project")
	if err != nil {
		t.Fatalf("無法建立 Project: %v", err)
	}
	rev, err := db.CreateRevision(testDB, project.ID, "EVT", "1.0", "Initial")
	if err != nil {
		t.Fatalf("無法建立 Revision: %v", err)
	}

	app := &App{
		db:     testDB,
		logger: logger.NewLogger(100),
		cfg:    &config.Config{},
	}

	// 1. 建立 2 個 Model
	inputs := []db.MatrixModelInput{
		{SortOrder: 0, ModelName: "Model A", Qty: 8},
		{SortOrder: 1, ModelName: "Model B", Qty: 12},
	}
	if err := app.UpdateRevisionMatrixModels(rev.ID, inputs); err != nil {
		t.Fatalf("UpdateRevisionMatrixModels 失敗: %v", err)
	}

	// 2. 驗證寫入成功
	models, err := db.GetMatrixModels(testDB, rev.ID)
	if err != nil {
		t.Fatalf("GetMatrixModels 失敗: %v", err)
	}
	if len(models) != 2 {
		t.Fatalf("期望 models 數量為 2，實際 got %d", len(models))
	}
	if models[0].Qty != 8 || models[1].Qty != 12 {
		t.Errorf("Qty 不相符: got (%d, %d), want (8, 12)", models[0].Qty, models[1].Qty)
	}
}

// TestCopyMatrixSelections_Validation 測試 App.CopyMatrixSelections 的防呆驗證與成功建立任務流程
func TestCopyMatrixSelections_Validation(t *testing.T) {
	tempDir := t.TempDir()
	dbPath := filepath.Join(tempDir, "test_app_copy_matrix.bomx")
	testDB, err := db.Open(dbPath)
	if err != nil {
		t.Fatalf("無法建立測試資料庫: %v", err)
	}
	defer db.Close(testDB)

	if err := db.AutoMigrate(testDB); err != nil {
		t.Fatalf("無法初始化資料庫結構: %v", err)
	}

	l := logger.NewLogger(100)
	cfg := &config.Config{}
	app := NewApp(nil, l, cfg)

	// 1. 未開啟系列時應報錯
	_, err = app.CopyMatrixSelections(1, 2)
	if err == nil {
		t.Fatalf("期望未開啟系列時報錯，但成功回傳")
	}

	app.db = testDB

	// 2. 無效 ID 應報錯
	_, err = app.CopyMatrixSelections(0, 2)
	if err == nil {
		t.Fatalf("期望無效 ID 時報錯，但成功回傳")
	}

	// 3. 來源與目標相同應報錯
	_, err = app.CopyMatrixSelections(1, 1)
	if err == nil {
		t.Fatalf("期望相同 Revision ID 時報錯，但成功回傳")
	}

	// 建立系列與專案
	series, _ := db.CreateSeries(testDB, "Test App Copy Series", "")
	proj, _ := db.GetOrCreateProject(testDB, series.ID, "PROJ-APP", "Test App")
	revSource, _ := db.CreateRevision(testDB, proj.ID, "PV", "0.1", "")
	revTarget, _ := db.CreateRevision(testDB, proj.ID, "PV", "0.2", "")

	// 4. 來源無機種 (0 Models) 時應報錯
	_, err = app.CopyMatrixSelections(revSource.ID, revTarget.ID)
	if err == nil {
		t.Fatalf("期望來源無機種時報錯，但成功回傳")
	}

	// 5. 來源有機種時應成功建立 Task 並回傳 taskID
	model := db.MatrixModel{RevisionID: revSource.ID, SortOrder: 0, ModelName: "Model 1", Qty: 1}
	testDB.Create(&model)

	taskID, err := app.CopyMatrixSelections(revSource.ID, revTarget.ID)
	if err != nil {
		t.Fatalf("期望複製成功提交任務，但發生錯誤: %v", err)
	}
	if taskID == "" {
		t.Fatalf("期望回傳非空 taskID，實際為空字串")
	}

	// 6. 等待非同步任務在背景執行完畢
	for i := 0; i < 50; i++ {
		tObj, err := app.GetTask(taskID)
		if err == nil && (tObj.Status == "completed" || tObj.Status == "error") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// TestIsMatrixFile 測試檔案名稱之 Matrix 判定邏輯（不區分大小寫，且僅以檔名為主）
func TestIsMatrixFile(t *testing.T) {
	tests := []struct {
		name     string
		filePath string
		expected bool
	}{
		{"純小寫 matrix", "test_matrix.xlsx", true},
		{"純大寫 MATRIX", "PROJ_MATRIX_BOM.XLSX", true},
		{"大小寫混雜 Matrix", "Project_Matrix_V1.xlsx", true},
		{"BigMatrix", "system_bigmatrix_2026.xlsx", true},
		{"一般 EBOM 檔名", "PROJ_M_EZBOM_EVT_0.1.xlsx", false},
		{"一般純英文檔名", "sample_parts_list.xls", false},
		{"路徑目錄含 matrix 但檔名不含", "C:\\matrix_dir\\normal_ebom.xlsx", false},
		{"Unix 風格路徑包含 Matrix 檔名", "/home/user/docs/EVT_Matrix.xlsx", true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			actual := isMatrixFile(tc.filePath)
			if actual != tc.expected {
				t.Errorf("isMatrixFile(%q) = %v, want %v", tc.filePath, actual, tc.expected)
			}
		})
	}
}

// TestImportExcel_TwoPhaseGrouping 測試 ImportExcel 之分組與分階段背景任務機制
func TestImportExcel_TwoPhaseGrouping(t *testing.T) {
	tempDir := t.TempDir()
	dbPath := filepath.Join(tempDir, "test_import_grouping.bomx")

	testDB, err := db.Open(dbPath)
	if err != nil {
		t.Fatalf("無法建立測試資料庫: %v", err)
	}
	defer db.Close(testDB)

	if err := db.AutoMigrate(testDB); err != nil {
		t.Fatalf("無法初始化資料庫結構: %v", err)
	}
	if _, err := db.CreateSeries(testDB, "Import Grouping Test Series", "Desc"); err != nil {
		t.Fatalf("無法建立 Series: %v", err)
	}

	log := logger.NewLogger(100)
	cfg := &config.Config{}
	app := NewApp(nil, log, cfg)
	app.db = testDB

	// 建立臨時假檔案 (一個非 matrix，一個 matrix)
	fileEBOM := filepath.Join(tempDir, "PROJ_EZBOM_EVT.xlsx")
	fileMatrix := filepath.Join(tempDir, "PROJ_Matrix_EVT.xlsx")
	_ = os.WriteFile(fileEBOM, []byte("fake ebom content"), 0644)
	_ = os.WriteFile(fileMatrix, []byte("fake matrix content"), 0644)

	inputFiles := []string{fileMatrix, fileEBOM}

	// 呼叫 ImportExcel
	results, err := app.ImportExcel(inputFiles, false)
	if err != nil {
		t.Fatalf("ImportExcel 執行失敗: %v", err)
	}

	// 驗證回傳結果筆數
	if len(results) != 2 {
		t.Fatalf("預期回傳 2 筆結果，實際得到 %d 筆", len(results))
	}

	// 驗證 Task 是否皆已成功註冊至 TaskManager
	for _, res := range results {
		if res.TaskID == "" {
			t.Errorf("檔案 %s 的 TaskID 不應為空", res.FileName)
		}
		status := app.taskMgr.GetStatus(res.TaskID)
		if status == nil {
			t.Errorf("Task %s 未在 TaskManager 中找到", res.TaskID)
		}
	}

	// 等待背景任務執行結束
	for i := 0; i < 50; i++ {
		allDone := true
		for _, res := range results {
			st := app.taskMgr.GetStatus(res.TaskID)
			if st != nil && (st.Status == "Running" || st.Status == "Queued" || st.Status == "Created") {
				allDone = false
				break
			}
		}
		if allDone {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// TestAppImportExcel_TarisPCM_RealFiles 測試使用真實 TARIS-PCM EBOM (.xls) 與 Matrix (.xlsx) 檔案進行兩階段批次匯入
func TestAppImportExcel_TarisPCM_RealFiles(t *testing.T) {
	ebomPath := filepath.Join("excel", "testdata", "TARIS-PCM_EZBOM_SI1_0.3_BOM_20260817_1000.WP(compared).xls")
	matrixPath := filepath.Join("excel", "testdata", "TARIS-PCM_EZBOM_SI1_0.3_MatrixBOM_20260817_1000.WP.xlsx")

	absEBOM, err := filepath.Abs(ebomPath)
	if err != nil {
		t.Fatalf("路徑錯誤: %v", err)
	}
	absMatrix, err := filepath.Abs(matrixPath)
	if err != nil {
		t.Fatalf("路徑錯誤: %v", err)
	}

	l := logger.NewLogger(100)
	tempDBPath := filepath.Join(t.TempDir(), "test_app_taris_real.bomx")
	testDB, err := db.Open(tempDBPath)
	if err != nil {
		t.Fatalf("建立測試 DB 失敗: %v", err)
	}
	defer db.Close(testDB)
	if err := db.AutoMigrate(testDB); err != nil {
		t.Fatalf("AutoMigrate 失敗: %v", err)
	}
	_, err = db.CreateSeries(testDB, "abc", "Desc")
	if err != nil {
		t.Fatalf("CreateSeries 失敗: %v", err)
	}

	app := NewApp(nil, l, &config.Config{})
	app.db = testDB

	// 同時傳入兩個檔案進行兩階段排程匯入
	results, err := app.ImportExcel([]string{absEBOM, absMatrix}, false)
	if err != nil {
		t.Fatalf("App.ImportExcel 失敗: %v", err)
	}

	if len(results) != 2 {
		t.Fatalf("預期提交 2 個任務，實際為 %d", len(results))
	}

	// 等待所有任務完成
	for i := 0; i < 200; i++ {
		allDone := true
		for _, r := range results {
			st := app.taskMgr.GetStatus(r.TaskID)
			if st != nil && (st.Status == "Running" || st.Status == "Queued" || st.Status == "Created") {
				allDone = false
				break
			}
		}
		if allDone {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}

	// 驗證兩個任務皆順利 Completed（MP sheet 已於 Phase 1 建立，故 EBOM 任務無警告，兩者皆為 Completed）
	for _, r := range results {
		st := app.taskMgr.GetStatus(r.TaskID)
		if st == nil {
			t.Fatalf("未找到任務 %s", r.TaskID)
		}
		if st.Status != string(types.TaskCompleted) {
			t.Errorf("任務 %s (%s) 狀態應為 Completed，實際為 %s，錯誤: %s", st.ID, st.Name, st.Status, st.Error)
		}
	}
}

// TestAppImportExcel_ConfirmOverwrite 測試當開啟 confirmOverwrite 且發現既有版本時的暫停與確認流程
func TestAppImportExcel_ConfirmOverwrite(t *testing.T) {
	ebomPath := filepath.Join("excel", "testdata", "TARIS-PCM_EZBOM_SI1_0.3_BOM_20260817_1000.WP(compared).xls")
	absEBOM, err := filepath.Abs(ebomPath)
	if err != nil {
		t.Fatalf("路徑錯誤: %v", err)
	}

	l := logger.NewLogger(100)
	tempDBPath := filepath.Join(t.TempDir(), "test_app_confirm_overwrite.bomx")
	testDB, err := db.Open(tempDBPath)
	if err != nil {
		t.Fatalf("建立測試 DB 失敗: %v", err)
	}
	defer db.Close(testDB)
	if err := db.AutoMigrate(testDB); err != nil {
		t.Fatalf("AutoMigrate 失敗: %v", err)
	}
	_, err = db.CreateSeries(testDB, "abc", "Desc")
	if err != nil {
		t.Fatalf("CreateSeries 失敗: %v", err)
	}

	app := NewApp(nil, l, &config.Config{})
	app.db = testDB

	// 第一次匯入：建立版本
	results1, err := app.ImportExcel([]string{absEBOM}, false)
	if err != nil {
		t.Fatalf("第一次匯入失敗: %v", err)
	}
	for i := 0; i < 100; i++ {
		st := app.taskMgr.GetStatus(results1[0].TaskID)
		if st != nil && (st.Status == "Completed" || st.Status == "Warning") {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}

	// 第二次匯入：開啟 confirmOverwrite = true，預期任務會暫停進入 WaitingConfirm 狀態
	results2, err := app.ImportExcel([]string{absEBOM}, true)
	if err != nil {
		t.Fatalf("第二次匯入失敗: %v", err)
	}
	taskID := results2[0].TaskID

	// 等待任務進入 WaitingConfirm 狀態
	isWaiting := false
	for i := 0; i < 100; i++ {
		st := app.taskMgr.GetStatus(taskID)
		if st != nil && st.Status == string(types.TaskWaitingConfirm) {
			isWaiting = true
			break
		}
		time.Sleep(50 * time.Millisecond)
	}

	if !isWaiting {
		t.Fatalf("任務未如預期進入 WaitingConfirm 狀態")
	}

	// 呼叫 ConfirmTaskOverwrite 解除阻塞確認覆蓋
	if err := app.ConfirmTaskOverwrite(taskID, true); err != nil {
		t.Fatalf("ConfirmTaskOverwrite 失敗: %v", err)
	}

	// 等待任務順利完成
	isCompleted := false
	for i := 0; i < 100; i++ {
		st := app.taskMgr.GetStatus(taskID)
		if st != nil && (st.Status == "Completed" || st.Status == "Warning") {
			isCompleted = true
			break
		}
		time.Sleep(50 * time.Millisecond)
	}

	if !isCompleted {
		t.Fatalf("確認覆蓋後任務未順利完成")
	}
}

// TestAppImportExcel_PartialWaitingConfirm_OthersContinue 測試當 Phase 1 多個檔案中僅有部分需要確認時，不需要確認的任務能獨立執行完成，不會被設定為 WaitingConfirm
func TestAppImportExcel_PartialWaitingConfirm_OthersContinue(t *testing.T) {
	ebomPath := filepath.Join("excel", "testdata", "TARIS-PCM_EZBOM_SI1_0.3_BOM_20260817_1000.WP(compared).xls")
	absEBOM, err := filepath.Abs(ebomPath)
	if err != nil {
		t.Fatalf("路徑錯誤: %v", err)
	}

	l := logger.NewLogger(100)
	tempDBPath := filepath.Join(t.TempDir(), "test_app_partial_confirm.bomx")
	testDB, err := db.Open(tempDBPath)
	if err != nil {
		t.Fatalf("建立測試 DB 失敗: %v", err)
	}
	defer db.Close(testDB)
	if err := db.AutoMigrate(testDB); err != nil {
		t.Fatalf("AutoMigrate 失敗: %v", err)
	}
	series, err := db.CreateSeries(testDB, "abc", "Desc")
	if err != nil {
		t.Fatalf("CreateSeries 失敗: %v", err)
	}

	// 預先在資料庫建立 TARIS-PCM SI1 0.3 版本，模擬該版本已存在
	project, err := db.GetOrCreateProject(testDB, series.ID, "TARIS-PCM", "Description")
	if err != nil {
		t.Fatalf("建立 Project 失敗: %v", err)
	}
	rev := db.BomRevision{
		ProjectID: project.ID,
		Phase:     "SI1",
		Version:   "0.3",
	}
	if err := testDB.Create(&rev).Error; err != nil {
		t.Fatalf("建立 Revision 失敗: %v", err)
	}

	app := NewApp(nil, l, &config.Config{})
	app.db = testDB

	// 同時提交兩個檔案：
	// 檔案 1: TARIS-PCM SI1 0.3（已存在，預期進入 WaitingConfirm）
	// 檔案 2: 虛構或不同檔案（假設也是非 Matrix 檔案，但若格式錯誤或不同，預期不會進入 WaitingConfirm，而是繼續執行至 Completed 或 Warning）
	tempDir := t.TempDir()
	fileNonExisting := filepath.Join(tempDir, "NEW_PROJ_EZBOM_EVT.xlsx")
	_ = os.WriteFile(fileNonExisting, []byte("fake content"), 0644)

	results, err := app.ImportExcel([]string{absEBOM, fileNonExisting}, true)
	if err != nil {
		t.Fatalf("ImportExcel 失敗: %v", err)
	}
	if len(results) != 2 {
		t.Fatalf("預期提交 2 個任務，實際為 %d", len(results))
	}

	taskEBOM_ID := results[0].TaskID
	taskOther_ID := results[1].TaskID

	// 等待一段時間，驗證：
	// 1. taskEBOM_ID 應進入 WaitingConfirm 狀態
	// 2. taskOther_ID 絕不可被設為 WaitingConfirm，而應正常執行結束（Warning 或 Failed，因為 fake content）
	for i := 0; i < 50; i++ {
		stEBOM := app.taskMgr.GetStatus(taskEBOM_ID)
		stOther := app.taskMgr.GetStatus(taskOther_ID)

		if stOther != nil && stOther.Status == string(types.TaskWaitingConfirm) {
			t.Fatalf("錯誤：不需要確認的任務 %s 被錯誤設定為 WaitingConfirm", taskOther_ID)
		}

		if stEBOM != nil && stEBOM.Status == string(types.TaskWaitingConfirm) {
			// EBOM 順利進入 WaitingConfirm
			break
		}
		time.Sleep(50 * time.Millisecond)
	}

	// 再次確認 stOther 狀態絕不是 WaitingConfirm
	stOther := app.taskMgr.GetStatus(taskOther_ID)
	if stOther != nil && stOther.Status == string(types.TaskWaitingConfirm) {
		t.Errorf("taskOther_ID 狀態不應為 WaitingConfirm")
	}

	// 確認 EBOM 任務
	if err := app.ConfirmTaskOverwrite(taskEBOM_ID, true); err != nil {
		t.Fatalf("ConfirmTaskOverwrite 失敗: %v", err)
	}

	// 等待 EBOM 任務完成
	for i := 0; i < 100; i++ {
		stEBOM := app.taskMgr.GetStatus(taskEBOM_ID)
		if stEBOM != nil && (stEBOM.Status == "Completed" || stEBOM.Status == "Warning") {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}

	finalEBOM := app.taskMgr.GetStatus(taskEBOM_ID)
	if finalEBOM.Status != "Completed" && finalEBOM.Status != "Warning" {
		t.Errorf("EBOM 任務預期 Completed 或 Warning，實際為 %s", finalEBOM.Status)
	}
}

// TestAppImportExcel_DuplicateLocationFailsTask 測試當匯入含有重複 Location 的 EBOM 時，任務狀態會被設定為 Failed
func TestAppImportExcel_DuplicateLocationFailsTask(t *testing.T) {
	tempDBPath := filepath.Join(t.TempDir(), "test_app_dup_loc.bomx")
	testDB, err := db.Open(tempDBPath)
	if err != nil {
		t.Fatalf("建立測試 DB 失敗: %v", err)
	}
	defer db.Close(testDB)
	if err := db.AutoMigrate(testDB); err != nil {
		t.Fatalf("AutoMigrate 失敗: %v", err)
	}
	l := logger.NewLogger(100)

	series, err := db.CreateSeries(testDB, "TEST_SERIES", "Test Series")
	if err != nil {
		t.Fatalf("建立 Series 失敗: %v", err)
	}
	_, err = db.GetOrCreateProject(testDB, series.ID, "TANGLED", "Test Project")
	if err != nil {
		t.Fatalf("建立 Project 失敗: %v", err)
	}

	app := NewApp(nil, l, &config.Config{})
	app.db = testDB

	// 產生含有重複 Location 的臨時 Excel 檔案
	tempDir := t.TempDir()
	dupExcelPath := filepath.Join(tempDir, "TANGLED_DUP_LOC.xlsx")

	f := excelize.NewFile()
	f.NewSheet("SMD")
	f.SetCellValue("SMD", "B3", "Product Code: TANGLED")
	f.SetCellValue("SMD", "J3", "Phase: PV")
	f.SetCellValue("SMD", "H3", "BOM Version: 0.1")
	f.SetCellValue("SMD", "H5", "Qty")
	f.SetCellValue("SMD", "J5", "CCL")

	// SMD 含有 R1
	f.SetCellValue("SMD", "A6", "1")
	f.SetCellValue("SMD", "F6", "Yageo")
	f.SetCellValue("SMD", "G6", "RC0402")
	f.SetCellValue("SMD", "I6", "R1")

	// PTH 亦含有 R1 (跨表重複)
	f.NewSheet("PTH")
	f.SetCellValue("PTH", "A6", "1")
	f.SetCellValue("PTH", "F6", "Yageo")
	f.SetCellValue("PTH", "G6", "CFR-25")
	f.SetCellValue("PTH", "I6", "R1")

	if err := f.SaveAs(dupExcelPath); err != nil {
		t.Fatalf("儲存測試 Excel 失敗: %v", err)
	}
	_ = f.Close()

	// 執行匯入
	results, err := app.ImportExcel([]string{dupExcelPath}, false)
	if err != nil {
		t.Fatalf("ImportExcel 呼叫失敗: %v", err)
	}
	if len(results) != 1 {
		t.Fatalf("預期提交 1 個任務，實際為 %d", len(results))
	}

	taskID := results[0].TaskID

	// 等待背景任務執行完畢
	for i := 0; i < 50; i++ {
		st := app.taskMgr.GetStatus(taskID)
		if st != nil && (st.Status == string(types.TaskFailed) || st.Status == string(types.TaskCompleted) || st.Status == string(types.TaskWarning)) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}

	finalStatus := app.taskMgr.GetStatus(taskID)
	if finalStatus == nil {
		t.Fatalf("無法取得任務狀態")
	}

	if finalStatus.Status != string(types.TaskFailed) {
		t.Errorf("預期任務狀態為 Failed，但實際為: %s, 訊息: %s, 錯誤: %s", finalStatus.Status, finalStatus.Message, finalStatus.Error)
	}

	if !strings.Contains(finalStatus.Error, "duplicate location detected") {
		t.Errorf("預期任務錯誤包含 duplicate location detected，實際為: %s", finalStatus.Error)
	}
}

// TestAIChatSend_Disabled 測試當 AI 未啟用時，AIChatSend 必然回傳尚未啟用的錯誤
func TestAIChatSend_Disabled(t *testing.T) {
	log := logger.NewLogger(100)
	cfg := &config.Config{
		AI: config.AIConfig{
			Enabled: false,
		},
	}
	app := &App{
		cfg:    cfg,
		logger: log,
	}

	err := app.AIChatSend(nil)
	if err == nil {
		t.Fatal("預期 AIChatSend 回傳未啟用錯誤，但成功回傳 nil")
	}

	if !strings.Contains(err.Error(), "尚未啟用") {
		t.Errorf("錯誤訊息應包含「尚未啟用」，實際為: %v", err)
	}

	// 測試啟用但資料庫未開啟的情境
	cfg.AI.Enabled = true
	err = app.AIChatSend(nil)
	if err == nil {
		t.Fatal("預期 AIChatSend 回傳資料庫未開啟錯誤，但成功回傳 nil")
	}
	if !strings.Contains(err.Error(), "請先開啟系列資料庫") {
		t.Errorf("錯誤訊息應包含「請先開啟系列資料庫」，實際為: %v", err)
	}
}

// TestGetDefaultSettings 測試 GetDefaultSettings API 是否如期回傳 defaults.go 定義的預設值
func TestGetDefaultSettings(t *testing.T) {
	app := &App{}
	defaults, err := app.GetDefaultSettings()
	if err != nil {
		t.Fatalf("GetDefaultSettings 執行失敗: %v", err)
	}
	if defaults == nil {
		t.Fatal("GetDefaultSettings 回傳 nil")
	}

	if defaults.Theme != config.DefaultConfig.Theme {
		t.Errorf("Theme = %q, want %q", defaults.Theme, config.DefaultConfig.Theme)
	}
	if defaults.Import.ConfirmOverwrite != config.DefaultConfig.Import.ConfirmOverwrite {
		t.Errorf("Import.ConfirmOverwrite = %v, want %v", defaults.Import.ConfirmOverwrite, config.DefaultConfig.Import.ConfirmOverwrite)
	}
	if defaults.Import.AutoImportPreviousMatrix != config.DefaultConfig.Import.AutoImportPreviousMatrix {
		t.Errorf("Import.AutoImportPreviousMatrix = %v, want %v", defaults.Import.AutoImportPreviousMatrix, config.DefaultConfig.Import.AutoImportPreviousMatrix)
	}
	if defaults.AI.Enabled != config.DefaultConfig.AI.Enabled {
		t.Errorf("AI.Enabled = %v, want %v", defaults.AI.Enabled, config.DefaultConfig.AI.Enabled)
	}
	if defaults.AI.BaseURL != config.DefaultConfig.AI.BaseURL {
		t.Errorf("AI.BaseURL = %q, want %q", defaults.AI.BaseURL, config.DefaultConfig.AI.BaseURL)
	}
}

// TestCloseSeries_StopsAIChat 測試當關閉系列時，若有進行中的 AI 生成任務會被及時中斷
func TestCloseSeries_StopsAIChat(t *testing.T) {
	log := logger.NewLogger(100)
	app := &App{
		logger: log,
	}

	wasCancelled := false
	app.aiCancelFunc = func() {
		wasCancelled = true
	}

	err := app.CloseSeries()
	if err != nil {
		t.Fatalf("CloseSeries 回傳錯誤: %v", err)
	}

	if !wasCancelled {
		t.Error("預期 CloseSeries 會呼叫 aiCancelFunc 中斷任務，但未被呼叫")
	}

	if app.aiCancelFunc != nil {
		t.Error("預期 CloseSeries 之後 aiCancelFunc 會被重置為 nil")
	}
}

// TestBigMatrixExport_ExcludesNIPartsFromSourceRevisionIDs 回歸測試：
// 驗證 BigMatrix 匯出時（CCL 視圖 + 二階整併），不上件零件（bom_status == 'X'）嚴格被排除，
// 不會將不上件位置（如 J42）併入上件位置，亦不會將僅有不上件位置的 BOM Revision（如 SERENNO）誤計入 SourceRevisionIDs。
func TestBigMatrixExport_ExcludesNIPartsFromSourceRevisionIDs(t *testing.T) {
	dbPath := "excel/testdata/FY27-D6.bomx"
	if _, err := os.Stat(dbPath); os.IsNotExist(err) {
		t.Skip("跳過測試：找不到測試資料庫檔案 " + dbPath)
	}

	gdb, err := db.Open(dbPath)
	if err != nil {
		t.Fatalf("無法開啟測試資料庫: %v", err)
	}
	defer db.Close(gdb)

	log := logger.NewLogger(100)

	// 匯出 TARIS PV1-0.1 (ID=7) 與 SERENNO PV1-0.1 (ID=6)
	targetRevIDs := []int64{7, 6}
	_, parts, err := loadExportData(log, gdb, targetRevIDs, true)
	if err != nil {
		t.Fatalf("loadExportData 失敗: %v", err)
	}

	var targetPart *excel.PartData
	for i := range parts {
		if strings.Contains(parts[i].HHPN, "340310Y00-600-H") || strings.Contains(parts[i].SupplierPn, "2EG01817-7ADR-DH") {
			targetPart = &parts[i]
			break
		}
	}

	if targetPart == nil {
		t.Fatalf("未在匯出清單中找到物料 340310Y00-600-H")
	}

	// 1. 驗證打件數量 Qty 僅計算上件位置 (J31, J32 共 2 個)，不上件之 J42 必須被排除
	if targetPart.Qty != 2 {
		t.Errorf("物料打件數量 Qty 期望為 2 (僅上件 J31,J32)，實際得到: %d", targetPart.Qty)
	}

	// 2. 驗證打件位置 Location 僅包含 J31,J32
	if targetPart.Location != "J31,J32" {
		t.Errorf("物料打件位置 Location 期望為 'J31,J32'，實際得到: %q", targetPart.Location)
	}

	// 3. 驗證 SourceRevisionIDs 僅包含 TARIS (7)，絕不能包含 SERENNO (6)
	if len(targetPart.SourceRevisionIDs) != 1 || targetPart.SourceRevisionIDs[0] != 7 {
		t.Errorf("物料來源 SourceRevisionIDs 期望僅包含 [7]，實際得到: %v", targetPart.SourceRevisionIDs)
	}

	// 4. 驗證 2nd Source 替代料的 SourceRevisionIDs 亦僅包含 TARIS (7)
	for idx, ss := range targetPart.SecondSources {
		if len(ss.SourceRevisionIDs) != 1 || ss.SourceRevisionIDs[0] != 7 {
			t.Errorf("替代料 [%d] (%s) 之 SourceRevisionIDs 期望僅為 [7]，實際得到: %v",
				idx+1, ss.SupplierPn, ss.SourceRevisionIDs)
		}
	}
}

// TestGetRevisionMatrixModels 測試 App.GetRevisionMatrixModels 的防呆檢查與機種摘要回傳
func TestGetRevisionMatrixModels(t *testing.T) {
	tempDir := t.TempDir()
	dbPath := filepath.Join(tempDir, "test_app_get_rev_models.bomx")
	testDB, err := db.Open(dbPath)
	if err != nil {
		t.Fatalf("無法建立測試資料庫: %v", err)
	}
	defer db.Close(testDB)

	if err := db.AutoMigrate(testDB); err != nil {
		t.Fatalf("無法初始化資料庫結構: %v", err)
	}

	l := logger.NewLogger(100)
	app := NewApp(nil, l, &config.Config{})

	// 1. 未開啟系列應報錯
	if _, err := app.GetRevisionMatrixModels(1); err == nil {
		t.Fatalf("期望未開啟系列時報錯，但成功回傳")
	}

	app.db = testDB

	// 2. 無效 RevisionID 應報錯
	if _, err := app.GetRevisionMatrixModels(0); err == nil {
		t.Fatalf("期望無效 RevisionID 時報錯，但成功回傳")
	}

	// 3. 建立測試資料並驗證回傳 DTO 欄位
	series, _ := db.CreateSeries(testDB, "GetModels Series", "")
	proj, _ := db.GetOrCreateProject(testDB, series.ID, "PROJ-GM", "GM")
	rev, _ := db.CreateRevision(testDB, proj.ID, "EVT", "1.0", "")

	db.UpsertMaterials(testDB, []db.Material{{Supplier: "V", SupplierPN: "P1"}}, nil)
	mat, _ := db.GetMaterialBySupplierPN(testDB, "V", "P1")
	comp := db.RevisionComponent{RevisionID: rev.ID, MaterialID: mat.ID, Role: "M"}
	testDB.Create(&comp)

	m0 := db.MatrixModel{RevisionID: rev.ID, SortOrder: 0, ModelName: "A", Qty: 15, IsHidden: false}
	m2 := db.MatrixModel{RevisionID: rev.ID, SortOrder: 2, ModelName: "C", Qty: 30, IsHidden: true}
	testDB.Create(&m0)
	testDB.Create(&m2)
	testDB.Create(&db.MatrixSelection{
		RevisionID: rev.ID, ModelID: m0.ID, ComponentID: comp.ID, MainMaterialID: mat.ID, SelectedMaterialID: mat.ID,
	})

	infos, err := app.GetRevisionMatrixModels(rev.ID)
	if err != nil {
		t.Fatalf("GetRevisionMatrixModels 失敗: %v", err)
	}
	if len(infos) != 2 {
		t.Fatalf("期望取得 2 個機種，實際 got %d", len(infos))
	}
	if infos[0].ModelAlias != "A" || infos[0].Qty != 15 || infos[0].SelectionCount != 1 || infos[0].IsHidden {
		t.Errorf("第 0 筆 DTO 不相符: %+v", infos[0])
	}
	if infos[1].ModelAlias != "C" || infos[1].Qty != 30 || infos[1].SelectionCount != 0 || !infos[1].IsHidden {
		t.Errorf("第 1 筆 DTO 不相符: %+v", infos[1])
	}
}

// TestCopyMatrixModelSelections_ValidationAndExecution 測試 App.CopyMatrixModelSelections 的防呆驗證、隱藏拒收與跨/同版本任務執行
func TestCopyMatrixModelSelections_ValidationAndExecution(t *testing.T) {
	tempDir := t.TempDir()
	dbPath := filepath.Join(tempDir, "test_app_copy_m2m.bomx")
	testDB, err := db.Open(dbPath)
	if err != nil {
		t.Fatalf("無法建立測試資料庫: %v", err)
	}
	defer db.Close(testDB)

	if err := db.AutoMigrate(testDB); err != nil {
		t.Fatalf("無法初始化資料庫結構: %v", err)
	}

	l := logger.NewLogger(100)
	app := NewApp(nil, l, &config.Config{})

	// 1. 未開啟系列應報錯
	if _, err := app.CopyMatrixModelSelections(CopyMatrixModelsRequest{
		SourceRevisionID: 1, TargetRevisionID: 2,
		Mappings: []MatrixModelCopyMappingDTO{{SourceModelID: 1, TargetModelID: 2}},
	}); err == nil {
		t.Fatalf("期望未開啟系列時報錯，但成功回傳")
	}

	app.db = testDB

	// 建立測試系列、版本、零件與機種
	series, _ := db.CreateSeries(testDB, "M2M App Series", "")
	proj, _ := db.GetOrCreateProject(testDB, series.ID, "PROJ-M2M-APP", "M2M App")
	revSrc, _ := db.CreateRevision(testDB, proj.ID, "PV", "0.1", "")
	revTgt, _ := db.CreateRevision(testDB, proj.ID, "PV", "0.2", "")

	db.UpsertMaterials(testDB, []db.Material{
		{Supplier: "V", SupplierPN: "P1"},
		{Supplier: "V", SupplierPN: "P2"},
	}, nil)
	mat1, _ := db.GetMaterialBySupplierPN(testDB, "V", "P1")
	mat2, _ := db.GetMaterialBySupplierPN(testDB, "V", "P2")

	srcComp1 := db.RevisionComponent{RevisionID: revSrc.ID, MaterialID: mat1.ID, Role: "M"}
	srcComp2 := db.RevisionComponent{RevisionID: revSrc.ID, MaterialID: mat2.ID, Role: "M"}
	tgtComp1 := db.RevisionComponent{RevisionID: revTgt.ID, MaterialID: mat1.ID, Role: "M"}
	tgtComp2 := db.RevisionComponent{RevisionID: revTgt.ID, MaterialID: mat2.ID, Role: "M"}
	testDB.Create(&srcComp1)
	testDB.Create(&srcComp2)
	testDB.Create(&tgtComp1)
	testDB.Create(&tgtComp2)
	testDB.Create(&db.PartLocation{ComponentID: srcComp1.ID, Location: "R1", Type: "SMD", BomStatus: "I"})
	testDB.Create(&db.PartLocation{ComponentID: srcComp2.ID, Location: "R2", Type: "SMD", BomStatus: "I"})
	testDB.Create(&db.PartLocation{ComponentID: tgtComp1.ID, Location: "R1", Type: "SMD", BomStatus: "I"})
	testDB.Create(&db.PartLocation{ComponentID: tgtComp2.ID, Location: "R2", Type: "SMD", BomStatus: "I"})

	srcA := db.MatrixModel{RevisionID: revSrc.ID, SortOrder: 0, ModelName: "Src A", Qty: 88}
	srcB := db.MatrixModel{RevisionID: revSrc.ID, SortOrder: 1, ModelName: "Src B", Qty: 12}
	srcHidden := db.MatrixModel{RevisionID: revSrc.ID, SortOrder: 2, ModelName: "Src Hidden", Qty: 5, IsHidden: true}
	tgtA := db.MatrixModel{RevisionID: revTgt.ID, SortOrder: 0, ModelName: "Tgt A", Qty: 10}
	tgtB := db.MatrixModel{RevisionID: revTgt.ID, SortOrder: 1, ModelName: "Tgt B", Qty: 20}
	tgtHidden := db.MatrixModel{RevisionID: revTgt.ID, SortOrder: 2, ModelName: "Tgt Hidden", Qty: 5, IsHidden: true}
	testDB.Create(&srcA)
	testDB.Create(&srcB)
	testDB.Create(&srcHidden)
	testDB.Create(&tgtA)
	testDB.Create(&tgtB)
	testDB.Create(&tgtHidden)

	// 來源 srcA 選 mat1；目標 tgtB 預先選 mat2 驗證不被覆蓋
	testDB.Create(&db.MatrixSelection{
		RevisionID: revSrc.ID, ModelID: srcA.ID, ComponentID: srcComp1.ID, MainMaterialID: mat1.ID, SelectedMaterialID: mat1.ID,
	})
	testDB.Create(&db.MatrixSelection{
		RevisionID: revTgt.ID, ModelID: tgtB.ID, ComponentID: tgtComp2.ID, MainMaterialID: mat2.ID, SelectedMaterialID: mat2.ID,
	})

	// 2. 防呆與隱藏機種拒收測試
	invalidReqs := []CopyMatrixModelsRequest{
		{SourceRevisionID: 0, TargetRevisionID: revTgt.ID, Mappings: []MatrixModelCopyMappingDTO{{SourceModelID: srcA.ID, TargetModelID: tgtA.ID}}},
		{SourceRevisionID: revSrc.ID, TargetRevisionID: revTgt.ID, Mappings: nil},
		{SourceRevisionID: revSrc.ID, TargetRevisionID: revSrc.ID, Mappings: []MatrixModelCopyMappingDTO{{SourceModelID: srcA.ID, TargetModelID: srcA.ID}}},
		{SourceRevisionID: revSrc.ID, TargetRevisionID: revTgt.ID, Mappings: []MatrixModelCopyMappingDTO{
			{SourceModelID: srcA.ID, TargetModelID: tgtA.ID},
			{SourceModelID: srcB.ID, TargetModelID: tgtA.ID},
		}},
		{SourceRevisionID: revSrc.ID, TargetRevisionID: revTgt.ID, Mappings: []MatrixModelCopyMappingDTO{{SourceModelID: srcHidden.ID, TargetModelID: tgtA.ID}}},
		{SourceRevisionID: revSrc.ID, TargetRevisionID: revTgt.ID, Mappings: []MatrixModelCopyMappingDTO{{SourceModelID: srcA.ID, TargetModelID: tgtHidden.ID}}},
	}
	for idx, r := range invalidReqs {
		if _, err := app.CopyMatrixModelSelections(r); err == nil {
			t.Fatalf("第 %d 個無效請求預期應報錯，但成功回傳", idx+1)
		}
	}

	waitTaskDone := func(taskID string) {
		t.Helper()
		for i := 0; i < 80; i++ {
			tObj, err := app.GetTask(taskID)
			if err == nil {
				statusLower := strings.ToLower(tObj.Status)
				if statusLower == "completed" || statusLower == "failed" || statusLower == "cancelled" || statusLower == "warning" {
					if statusLower != "completed" {
						t.Fatalf("背景任務 %s 未正常完成: status=%s, err=%s", taskID, tObj.Status, tObj.Error)
					}
					return
				}
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("等待背景任務 %s 完成逾時", taskID)
	}

	// 3. 跨版本複製 (CopyQty=false)，驗證任務完成後 tgtA 取得 mat1 且保留 Qty=10，tgtB 保留原勾選
	taskID1, err := app.CopyMatrixModelSelections(CopyMatrixModelsRequest{
		SourceRevisionID: revSrc.ID,
		TargetRevisionID: revTgt.ID,
		Mappings:         []MatrixModelCopyMappingDTO{{SourceModelID: srcA.ID, TargetModelID: tgtA.ID}},
		CopyQty:          false,
	})
	if err != nil {
		t.Fatalf("跨版本 CopyMatrixModelSelections 提交失敗: %v", err)
	}
	waitTaskDone(taskID1)

	gotTgtA, _ := db.GetMatrixModel(testDB, tgtA.ID)
	if gotTgtA.Qty != 10 {
		t.Errorf("CopyQty=false 時目標 Qty 應維持 10，實際 got %d", gotTgtA.Qty)
	}
	selsTgtA, _ := db.GetMatrixSelections(testDB, revTgt.ID, tgtA.ID)
	selsTgtB, _ := db.GetMatrixSelections(testDB, revTgt.ID, tgtB.ID)
	if len(selsTgtA) != 1 || selsTgtA[0].SelectedMaterialID != mat1.ID {
		t.Errorf("目標 Model A 複製結果不符: %+v", selsTgtA)
	}
	if len(selsTgtB) != 1 || selsTgtB[0].SelectedMaterialID != mat2.ID {
		t.Errorf("未指定之目標 Model B 不應被影響: %+v", selsTgtB)
	}

	// 4. 同版本內複製 (srcA -> srcB, CopyQty=true)
	taskID2, err := app.CopyMatrixModelSelections(CopyMatrixModelsRequest{
		SourceRevisionID: revSrc.ID,
		TargetRevisionID: revSrc.ID,
		Mappings:         []MatrixModelCopyMappingDTO{{SourceModelID: srcA.ID, TargetModelID: srcB.ID}},
		CopyQty:          true,
	})
	if err != nil {
		t.Fatalf("同版本 CopyMatrixModelSelections 提交失敗: %v", err)
	}
	waitTaskDone(taskID2)

	gotSrcB, _ := db.GetMatrixModel(testDB, srcB.ID)
	selsSrcB, _ := db.GetMatrixSelections(testDB, revSrc.ID, srcB.ID)
	if gotSrcB.Qty != 88 {
		t.Errorf("CopyQty=true 時同版本 Model B Qty 應更新為 88，實際 got %d", gotSrcB.Qty)
	}
	if len(selsSrcB) != 1 || selsSrcB[0].SelectedMaterialID != mat1.ID {
		t.Errorf("同版本 Model B 複製勾選結果不符: %+v", selsSrcB)
	}
}


