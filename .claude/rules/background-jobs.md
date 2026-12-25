# 背景作業（Background Jobs）

## 配置規則

- 背景 job 集中放一個 job 目錄（本專案：`internal/job/`），**一個 job 一個檔案**、`Job` 後綴
  （例：`worktree_garbage_collection_job.go` 的 `WorktreeGarbageCollectionJob`）。
- 每個 job 實作同一個 `IBackgroundJob` 介面。
- 排程器（本專案：`JobScheduler`）**只依賴 `IBackgroundJob` 的集合**，統一啟動、統一等待結束；不認識任何具體 job。
  不叫 `XxxManager`（見 [code-style.md](code-style.md)）。
- job 的註冊與組裝放**組裝根**（本專案：`cmd/cajex/daemon.go`），入口只負責呼叫「全部啟動」。
- job 需要別的 feature 的能力時，在 job 目錄的 `repository.go` 定義消費端介面
  （例：`IWorktreeGarbageCollector`），命名規則見 [naming.md](naming.md) 的「跨 feature 的消費端介面」。
- 每個 job 的執行間隔由**設定 / 環境變數**控制（例：`--worktree-cleanup-interval` / `CAJEX_WORKTREE_CLEANUP_INTERVAL`）；
  設 `0` 或負值即停用該 job。
- 提供**全域總開關**（例：`--background-jobs off` / `CAJEX_BACKGROUND_JOBS=off`），關閉時所有背景 job 都不啟動。
- 間隔與總開關的解析、預設值與驗證放在 Domain Model（本專案：`BackgroundJobSettingsDomain`），不散在入口。
- 一個 job 失敗只記錄錯誤，不中斷其他 job，也不讓 daemon 結束；daemon 停止時先停 job，再關資料庫。
