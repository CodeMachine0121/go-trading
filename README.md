# go-trading

以 **Go + Gin** 打造的交易服務後端 REST API。

目前提供三件事：

1. **K 線（KCandle）的完整讀寫** —— 新增（同交易標的同起始時間即覆蓋）、依交易標的與
   時間區間查詢、以及單一 K 線的讀取、修改、刪除。一根 K 線固定涵蓋一分鐘。
2. **自訂指標計算** —— 你自己寫一段 Go 算式送進來，系統拿指定根數的 K 線餵它，
   把輸出統一收成一組「名稱 → 數字」。加新指標不用改程式。
3. **即時跟盤** —— 有人正在看某個交易標的時，系統跟著那個市場：最新那一根一邊成形、
   畫面一邊跟著動。**成形中的那一根只給看，不存也不參與計算**——它的數字還會變。
   跟盤是加在每分鐘一輪的自動抓取之上的，壞掉時系統退回原本的樣子。

## Tech Stack

| 層面 | 選型 |
| :--- | :--- |
| 語言 | Go 1.27.5 |
| Web 框架 | [Gin](https://github.com/gin-gonic/gin) |
| ORM | [GORM](https://gorm.io)（Code First，`AutoMigrate` 同步 schema） |
| 資料庫 | PostgreSQL |
| 數值處理 | [shopspring/decimal](https://github.com/shopspring/decimal)（價格與量值一律精確小數，禁用 float） |
| 設定 | 環境變數 + [godotenv](https://github.com/joho/godotenv)（`.env`） |
| 測試 | `testing` + [testify](https://github.com/stretchr/testify)，mock 用 `testify/mock` + [mockery](https://github.com/vektra/mockery) |
| 指標算式 | [traefik/yaegi](https://github.com/traefik/yaegi)（內嵌 Go 直譯器，白名單控管） |
| 架構 | Package-by-Feature：一個業務功能一個資料夾，依賴方向指向業務核心 |

## 快速開始

需要一個可連線的 PostgreSQL。

```bash
cp .env.example .env     # 填入你的 DB 連線資訊
go mod download
make migrate             # 建立 / 更新資料表（可重複執行）
make start               # 啟動於 SERVER_PORT（預設 8080）
```

`make migrate` 與 `make start` 是分開的：**server 啟動時不會動 schema**，
資料表變更一律由 migrate 指令明確套用。**它只動結構，不動資料**——一次性的資料清理
由人自己來，見下方「切換 K 線長度時要先清掉舊資料」。

確認服務活著：

```bash
curl localhost:8080/health
# {"status":"Healthy"}
```

### 關機

`Ctrl+C`（或 `SIGTERM`）是有序關機，不是砍掉：

1. 背景工作被要求**不再開新一輪**。
2. server 停止收新請求，並等**已經收下的請求**回答完，上限 15 秒。
3. 排空結束後（沒有請求要排空時，就是立刻），背景工作手上那一輪被中止，並等它真的停下，最多 10 秒。
4. 這台若在值班，最後才**交還值班**——下一台馬上接手，且不會跟還沒停下的那一輪重疊。
   10 秒內沒停下的話不交還，讓租約自己到期，寧可晚一點交接也不重疊。

那 15 秒**只管請求**。切掉手上那一輪不會壞資料：K 線是一根一根存的，
缺的那幾根由接手的值班分身先回補，那正是回補先跑的理由；寄到一半的訊息在寄送逾時後重寄。

每一層都吃 `context.Context`，所以第 3 步是真的中止，不是等它自己想起來。
同理，呼叫端斷線時，那個請求觸發的算式與查詢也會跟著收掉。

### 多台分身

服務可以同時開多台分身（例如 Kubernetes 的多個 replica），共用同一個 Postgres：

- **抓行情這類全系統一份的工作只在值班分身上跑。** 值班靠資料庫裡的一張租約決定，不需要 Kubernetes API 權限。
  值班分身倒下時，別台最晚約 40 秒（租期 30 秒加上一次續期間隔）後接手，接手的第一輪先回補缺口。
- **策略機器人的每一輪只由一台分身跑。** 每台分身都會掃描，撈到期機器人的同時就認領；被認領的別台會跳過。
- **每台分身每 10 秒報一次平安**（分身心跳）。「回答到一半」的助手回覆與「同步中」的歷史同步記著是哪一台在做；
  那一台連續三次沒報平安，它留下的才被標成中斷——啟動時做一次，值班分身之後每分鐘再做一次，別台正在做的不會被誤傷。
  心跳不受 `BACKGROUND_JOBS_ENABLED` 影響：關掉背景工作的分身仍在接請求，它開始的工作一樣要有人知道它還活著。
- **台股即時跟盤只有值班分身向來源要**（來源的額度有限），它把每一根即時 K 線寫進一張快照表；其他分身每 2 秒讀一次快照轉給自己的觀看者。
  值班分身倒下時快照停止更新，觀看者照樣收到「即時更新暫停」，接手的值班分身再開始向來源要。
- **機器人的訊息先寫進待送訊息，跟那一輪的結果同一個交易**，再由任一台分身寄出。
  寄到一半倒下的訊息會被重寄（至少一次），所以極少數情況下會收到兩則一樣的，訊息最後一行的 `🔖 Run N` 一樣就是同一則。

部署端需要：

- **至少一台分身開著背景工作**（`BACKGROUND_JOBS_ENABLED=true`）。機器人的訊息由任何一台寫下，但只由開著背景工作的分身寄出；
  背景回測輪次也一樣——任何一台都收得下送出，但只有開著背景工作的分身會認領來跑。每台都關掉時，送出的輪次會一直排隊，
  而且照樣佔著送出者「同時最多幾筆」（`BACKTEST_RUN_OWNER_ACTIVE_LIMIT`）的名額。關掉背景工作的分身啟動時會在日誌裡寫明它不跑回測輪次。
- 每台分身有不同的名字（Kubernetes 預設的 `HOSTNAME` 就是 pod 名稱，不必另外設定）。
- `terminationGracePeriodSeconds` 至少 35 秒：排空請求 15 秒、等背景那一輪結束最多 10 秒、交還值班最多 5 秒，讓關機順序跑完。
- **節點時鐘要同步**（Kubernetes 節點預設跑 NTP）。值班租約、輪次認領與分身心跳都用各分身自己的時鐘判斷；誤差要遠小於 5 秒的保守提早量。
- 想讓重啟後的分身立刻清掉自己上一次留下的進行中工作，可以給它固定的 `REPLICA_NAME`（例如 StatefulSet 的 pod 名）；用預設名字時，那些工作會在三次心跳後由值班分身清掉。
- 關掉背景工作的分身不跟台股即時行情、也不轉播，連到它的台股觀看者只看得到每分鐘一輪的 K 線。
- schema 用 `migrate` 指令套用（例如每個 pod 的 init container）。多台同時啟動時 `migrate` 會用資料庫鎖輪流執行，不會互相撞。

## Commands

| 指令 | 用途 |
| :--- | :--- |
| `make start` | 啟動 server（`go run ./cmd/server`） |
| `make migrate` | 套用 schema 到資料庫（`go run ./cmd/migrate`） |
| `make build` | 編譯到 `bin/server` 與 `bin/migrate` |
| `make test` | 跑全部測試（`go test ./... -race`） |
| `make mock` | 重新產生所有 mock（mockery，設定在 `.mockery.yml`） |
| `make lint` | 靜態檢查與格式（`golangci-lint`，與 CI 同版本） |
| `make singleuse` | 找出只被一處使用的 private function（`go run ./tools/singleuse`）；基準清單只能變短 |
| `go vet ./...` | 靜態檢查 |

mockery 由 `go run` 以固定版本執行，**不需要另外安裝**。

### CI

`.github/workflows/ci.yml` 在每個 PR 與每次推上 `main` 時跑：`golangci-lint`、`go build`、
`go vet`、`singleuse`、mock 是否與介面同步、`govulncheck`、`go test ./... -race`。

所有測試都不需要資料庫，CI 也不開資料庫。所以 SQL、migration、唯一索引、鎖與交易**沒有任何測試驗證**，
改到它們時要自己對一個真的 PostgreSQL 確認。

## 環境變數

讀取於 `internal/config/application_config.go`，**全部都有預設值**，`.env` 可整份省略。

| 變數 | 預設值 | 用途 |
| :--- | :--- | :--- |
| `SERVER_PORT` | `8080` | HTTP 服務埠號 |
| `CORS_ALLOWED_ORIGINS` | `http://localhost:3000` | 允許讀取本 API 回應的前端來源，逗號分隔；清單外的來源不會拿到授權標頭 |
| `KCANDLE_QUERY_MAX_RESULTS` | `1000` | 單次區間查詢最多回傳幾根 K 線；超過即拒絕。指標計算的最大根數也用這個值（重演另有 `BACKTEST_MAX_CANDLE_COUNT`） |
| `KCANDLE_SUMMARY_INTERVAL_MINUTES` | `5` | 留存彙總補齊輪的間隔：值班那一處替觀察清單現貨與合約追蹤名單，補最近兩天走完的日子；`0` 或負值停用（看圖時缺的那幾天仍會現場一天一天補） |
| `INDICATOR_SCRIPT_TIMEOUT_SECONDS` | `40` | 一段指標算式最多能跑幾秒；超過即中止 |
| `INDICATOR_SCRIPT_MAX_CONCURRENT_COMPARTMENTS` | `6` | 整個服務同時最多幾個算式隔間在跑；滿了就排隊（機器人輪次排在最前），在呼叫端時限內等不到空位回 `503`。乘上算式記憶體上限必須留得下服務本身的記憶體 |
| `BACKTEST_MAX_CANDLE_COUNT` | `50000` | 一次重演最多走幾個刻度區間（重演自己的上限，不與單次查詢共用）；超過即拒絕 |
| `BACKTEST_TIME_ALLOWANCE_SECONDS` | `90` | **當場算**的重演（交易日誌的實盤 vs 回測、行情助手的回測）的整體允許時間（讀取行情與所有信號來源的算式合計）；超過即整次中止，不交出半張成績單 |
| `BACKTEST_DEFAULT_WARMUP_BAR_COUNT` | `200` | 腳本沒有宣告回看根數時，重演在區間起點之前先讀幾根當暖機；暖機那一段只算指標、不交易、不入成績單。**當場算的重演也會暖機**：實盤 vs 回測與行情助手的回測同樣先讀區間前最多「回看根數」（或這個預設值）根，都算在 `BACKTEST_TIME_ALLOWANCE_SECONDS` 裡，所以回看很長的腳本做比對會比較久、也比較容易碰到上限 |
| `BACKTEST_RUN_WORKER_COUNT` | `2` | 每台分身同時跑幾筆背景回測輪次；滿了其餘的排隊 |
| `BACKTEST_RUN_OWNER_ACTIVE_LIMIT` | `3` | 每人同時最多幾筆輪次在排隊或進行中；滿了送出回 `429` |
| `BACKTEST_RUN_TIME_ALLOWANCE_MINUTES` | `30` | 一筆背景回測輪次的時間上限，從進行中開始算；超過收成失敗「超過時間上限」 |
| `BACKTEST_RUN_RETENTION_DAYS` | `30` | 結束的輪次（連同成績單）保留幾天，從結束時間起算；未結束的不清 |
| `BACKTEST_RUN_POLL_INTERVAL_SECONDS` | `2` | 每台分身多久看一次排隊中的輪次 |
| `BACKTEST_RUN_PROGRESS_WRITE_EVERY_BARS` | `100` | 進行中的輪次每處理幾格寫一次進度 |
| `BACKTEST_RUN_STATUS_CHECK_INTERVAL_SECONDS` | `2` | 進行中的輪次每隔幾秒重讀一次自己的狀態；在別台分身被取消的輪次最晚這麼久停下、讓出位置 |
| `SYMBOL_SCREENING_MAX_CANDIDATES_PER_RUN` | `20` | 一次標的篩選最多幾個標的；超過整次拒絕 |
| `SYMBOL_SCREENING_RUN_TIME_ALLOWANCE_MINUTES` | `120` | 一筆標的篩選從開始跑到必須結束的時限；超過收成失敗「超過時間上限」，已處理完的標的保留結果 |
| `SYMBOL_SCREENING_RUN_POLL_INTERVAL_SECONDS` | `5` | 值班分身多久看一次排隊中的標的篩選；只有值班分身會跑，所以全系統一次只跑一筆 |
| `SYMBOL_SCREENING_RUN_RETENTION_DAYS` | `90` | 結束的標的篩選連同每個標的的結果保留幾天 |
| `SYMBOL_SCREENING_MARKET_DATA_RETENTION_DAYS` | `30` | 篩選直接向幣安取得的 4 小時／1 天 K 線與資金費率保留幾天；與盯盤用的每分鐘 K 線分開存放 |
| `CHART_DRAWING_BOARD_CAPACITY` | `200` | 一份繪圖板（一位使用者 × 現貨或合約 × 一個交易標的）最多幾個繪圖；整份存回超過、或助手新增後會超過，一律拒絕 |
| `CHART_DRAWING_BOARD_ANCHOR_CAPACITY` | `4000` | 一份繪圖板上所有繪圖的錨點加總最多幾個（奇異筆一筆最多 200 個點）；整份存回超過、或助手新增後會超過，一律拒絕 |
| `CHART_DRAWING_ASSISTANT_BATCH_CAPACITY` | `20` | 助手（站內助手或外掛）一次最多新增幾個繪圖 |
| `BACKGROUND_JOBS_ENABLED` | `true` | 背景工作總開關；`false` 時完全不回補、不自動抓取，也**不參與值班**、不寄待送訊息 |
| `REPLICA_NAME` | 主機名稱加一段亂數（Kubernetes 裡主機名稱就是 pod 名稱） | 這台分身的名字，只用來標記「值班與認領現在是誰拿著」。多台分身不可同名 |
| `LIVE_FOLLOW_RELAY_INTERVAL_SECONDS` | `2` | 不在值班的分身多久讀一次值班分身寫下的台股即時 K 線 |
| `REPLICA_HEARTBEAT_INTERVAL_SECONDS` | `10` | 分身多久報一次平安；連續三次沒報，它留下的進行中工作才被當成中斷 |
| `JOB_LEADERSHIP_LEASE_SECONDS` | `30` | 值班租期；值班分身倒下時，別台最晚在租期加上一次續期間隔後接手 |
| `JOB_LEADERSHIP_RENEW_INTERVAL_SECONDS` | `10` | 值班分身多久續期一次；超過（租期 − 提早量）的一半時，啟動時自動縮短 |
| `JOB_LEADERSHIP_SAFETY_MARGIN_SECONDS` | `5` | 比租期提早多久就當作自己已不在值班，吸收分身之間的時鐘誤差 |
| `PENDING_MESSAGE_DISPATCH_INTERVAL_SECONDS` | `2` | 每台分身多久看一次待送訊息 |
| `PENDING_MESSAGE_SEND_TIMEOUT_SECONDS` | `120` | 一則訊息被拿去寄之後多久沒有結果就重寄；不足兩倍 `TELEGRAM_REQUEST_TIMEOUT_SECONDS` 時啟動時自動加長，否則慢的那一次會被寄兩遍 |
| `PENDING_MESSAGE_MAX_CONCURRENT_DELIVERIES` | `8` | 一台分身同時寄幾則（不同使用者之間；同一位使用者永遠一則一則依序寄） |
| `AUTO_ORDER_CONTRACT_API_BASE_URL` | `https://fapi.binance.com` | 合約機器人自動下單送到哪裡（幣安 USDT 永續合約） |
| `AUTO_ORDER_REQUEST_TIMEOUT_SECONDS` | `5` | 自動下單每一個幣安請求的等待上限 |
| `AUTO_ORDER_DISPATCH_INTERVAL_SECONDS` | `5` | 每台分身多久看一次待執行的自動下單 |
| `AUTO_ORDER_EXECUTION_TIMEOUT_SECONDS` | `70` | 一筆自動下單被一台分身拿著多久；不足 14 倍 `AUTO_ORDER_REQUEST_TIMEOUT_SECONDS` 時啟動時自動加長，否則慢的那一筆會被別台接手。要遠小於 2 分鐘的下單時限，分身掛掉時那一筆才來得及被別台接手 |
| `AUTO_ORDER_MAX_CONCURRENT_EXECUTIONS` | `8` | 一台分身同時執行幾筆（不同機器人之間；同一台機器人永遠一筆一筆依序執行） |
| `KCANDLE_INGESTION_ROUND_CANDLE_COUNT` | `25` | 每輪針對單一交易標的取回幾根已收完的 K 線。**它同時決定「整個市場推定休市」要多久的沉默才算數**——25 根 × 一分鐘 = 25 分鐘 |
| `KCANDLE_INGESTION_BACKFILL_LOOKBACK_HOURS` | `24` | 啟動回補最多往回幾小時 |
| `KCANDLE_HISTORY_SYNC_MAX_LOOKBACK_DAYS` | `3650` | `POST /k-candles/history` 一次最多往回抓幾天。打錯字的防線，不是成本上限 |
| `KCANDLE_HISTORY_SYNC_MAX_CONCURRENT_SYNCS` | `2` | 同時最多幾趟現貨歷史同步在跑（加密貨幣現貨與台股共用這一份）。**這才是成本上限**：每一趟都跟例行抓取吃同一份來源額度。滿了新的一趟回 `429`、不留輪次 |
| `MARKET_DATA_BASE_URL` | Binance 公開行情網址 | 加密貨幣的行情來源位址 |
| `MARKET_DATA_SYMBOL_CATALOG_URL` | Binance 公開交易對清單網址 | 加密貨幣確認「這個代號存不存在」的位址 |
| `MARKET_DATA_REQUEST_TIMEOUT_SECONDS` | `10` | 單次向行情來源請求的逾時 |
| `MARKET_DATA_REQUESTS_PER_MINUTE` | `600` | 每分鐘最多向幣安打幾次（K 線與代號查詢共用這份額度）。超過來源允許的量會被擋，甚至被鎖 |
| `CONTRACT_MARKET_DATA_BASE_URL` | 幣安永續合約網址 | **永續合約**的價量來源位址 |
| `CONTRACT_MARKET_DATA_MARK_PRICE_URL` | 幣安標記價格網址 | 永續合約的**標記價格**來源位址。它是另一支位址，不是同一支的參數——一根合約 K 線由四份答案合成 |
| `CONTRACT_MARKET_DATA_INDEX_PRICE_URL` | 幣安指數價格網址 | 永續合約的**指數價格**來源位址（以 `pair` 指名，不是 `symbol`） |
| `CONTRACT_MARKET_DATA_PREMIUM_INDEX_URL` | 幣安溢價指數網址 | 永續合約的**溢價指數**來源位址 |
| `CONTRACT_MARKET_DATA_FUNDING_RATE_URL` | 幣安資金費率網址 | **資金費率結算**的來源位址。與合約 K 線共用同一份請求額度 |
| `CONTRACT_MARKET_DATA_FUNDING_INFO_URL` | 幣安結算間隔網址 | 列出**有自己結算間隔**的合約；沒列出的就是八小時。交易規格的一部分 |
| `CONTRACT_MARKET_DATA_STATISTICS_BASE_URL` | 幣安統計資料網址 | **持倉統計**三份答案（持倉量、多空人數比、大戶多空持倉比）的共同位址 |
| `CONTRACT_MARKET_DATA_STATISTICS_REQUESTS_PER_MINUTE` | `180` | 持倉統計的請求額度。**來源把這類統計另外計算**，所以它自己一份，不與合約 K 線共用 |
| `CONTRACT_MARKET_DATA_POSITION_STATISTIC_ARCHIVE_BASE_URL` | `https://data.binance.vision/data/futures/um/daily/metrics` | **持倉統計歷史資料庫**：幣安公開的每日檔案，一個合約一天一份、可回溯好幾年。**只有合約歷史同步讀它**；每五分鐘那一輪與三十天補齊照舊用上面的即時來源 |
| `CONTRACT_MARKET_DATA_POSITION_STATISTIC_ARCHIVE_REQUESTS_PER_MINUTE` | `120` | 持倉統計歷史資料庫的請求節奏。它是另一台主機，自己一份，不與合約 K 線或即時持倉統計共用 |
| `CONTRACT_FUNDING_RATE_INGESTION_INTERVAL_MINUTES` | `60` | 資金費率那一輪的間隔；`0` 或負值停用 |
| `CONTRACT_POSITION_STATISTIC_INGESTION_INTERVAL_MINUTES` | `5` | 持倉統計那一輪的間隔；`0` 或負值停用。**停用多久就少多久**——來源只留三十天 |
| `CONTRACT_TRADING_SPECIFICATION_REFRESH_INTERVAL_HOURS` | `24` | 交易規格刷新的間隔；`0` 或負值停用 |
| `CONTRACT_ACCOUNT_API_KEY` | （無） | 幣安帳戶金鑰。**只勾讀取權限**。只有完整的維持保證金分級需要它；沒設定時不抓分級、不報錯，其餘照常。**不進版本控制** |
| `CONTRACT_ACCOUNT_API_SECRET` | （無） | 上面那把金鑰的密鑰，只用來簽名，不會出現在任何紀錄或回應 |
| `CONTRACT_MARKET_DATA_MAINTENANCE_MARGIN_TIER_URL` | 幣安分級網址 | 完整維持保證金分級的位址（要帳戶簽名） |
| `CONTRACT_MAINTENANCE_MARGIN_TIER_REFRESH_INTERVAL_HOURS` | `24` | 分級刷新的間隔；`0` 或負值停用。**沒有金鑰時這一輪根本不跑** |
| `CONTRACT_MARKET_DATA_SYMBOL_CATALOG_URL` | 幣安合約交易對清單網址 | 合約確認「這個代號存不存在」的位址。**這個場所不接受只問一個代號**，帶了不存在的代號一樣整份回來，所以確認是在整份目錄裡逐一比對 |
| `CONTRACT_MARKET_DATA_REQUEST_TIMEOUT_SECONDS` | `10` | 單次向合約來源請求的逾時 |
| `CONTRACT_MARKET_DATA_REQUESTS_PER_MINUTE` | `300` | 每分鐘最多向合約場所打幾次。**與現貨那份各自計算**，因為兩個場所各記各的額度；共用一份等於各只用到一半。這裡每一根要問四次 |
| `CONTRACT_KCANDLE_INGESTION_ROUND_CANDLE_COUNT` | `25` | 合約每輪針對單一標的取回幾根已收完的 K 線 |
| `CONTRACT_KCANDLE_INGESTION_BACKFILL_LOOKBACK_HOURS` | `24` | 合約啟動回補最多往回幾小時 |
| `CONTRACT_KCANDLE_HISTORY_SYNC_MAX_LOOKBACK_DAYS` | `3650` | `POST /contract-k-candles/history` 一次最多往回抓幾天。自己一份，因為永續合約的歷史比現貨短得多 |
| `CONTRACT_KCANDLE_HISTORY_SYNC_MAX_CONCURRENT_SYNCS` | `2` | 同時最多幾趟合約歷史同步在跑。與現貨**各算各的**：兩邊打的是不同場所、吃不同額度 |
| `CONTRACT_ORDER_FLOW_ARCHIVE_BASE_URL` | `https://data.binance.vision/data/futures/um/daily/aggTrades` | **訂單流足跡**過完的日子從這裡的逐筆成交每日檔串流整理。**訂單流不存進資料庫**，只有宣告了訂單流價位寬度的合約策略腳本會用到 |
| `CONTRACT_ORDER_FLOW_ARCHIVE_TIMEOUT_SECONDS` | `180` | 下載一天逐筆成交檔的時限；熱門標的一天可達上百 MB |
| `CONTRACT_ORDER_FLOW_CONCURRENT_ARCHIVE_DOWNLOADS` | `2` | 同時最多幾份逐筆成交檔在下載，其餘排隊。與歷史檔主機共用持倉統計歷史資料庫那份節奏 |
| `CONTRACT_ORDER_FLOW_TRADES_URL` | `https://fapi.binance.com/fapi/v1/aggTrades` | 今天（與每日檔還沒出現的昨天）的逐筆成交即時查詢 |
| `CONTRACT_ORDER_FLOW_REQUESTS_PER_MINUTE` | `40` | 即時查詢的節奏，自己一份。每一頁在來源算 20 的權重，40 次只用掉來源每分鐘額度的三分之一，不擠掉合約 K 線 |
| `CONTRACT_ORDER_FLOW_MEMORY_MEGABYTES` | `256` | 整理好的訂單流在記憶中暫留的上限，滿了先丟最久沒用的。改了它，部署的記憶體上限要一起重算 |
| `CONTRACT_ORDER_FLOW_BOT_PREPARATION_SECONDS` | `40` | 合約機器人一輪最多花多久備齊訂單流；來不及就跳過這一輪，已拿到的留著下一輪接著補 |
| `MARKET_DATA_STREAM_URL` | Binance 公開即時行情網址 | 即時跟盤的行情來源位址 |
| `CONTRACT_MARKET_DATA_STREAM_URL` | `wss://fstream.binance.com/market/ws` | 合約即時跟盤的行情來源位址 |
| `LIVE_UPDATE_INTERVAL_CEILING_SECONDS` | `10` | 成形中的那一根至多多久送給觀看者一次；**一根走完不受此限**，一律立即送出 |
| `LIVE_FEED_QUIET_TIMEOUT_SECONDS` | `30` | 多久沒收到任何東西就當成跟不動。寧可誤判：白重連一次的代價，遠低於讓人盯著停格的圖 |
| `LIVE_FEED_MAX_RETRY_DELAY_SECONDS` | `30` | 重連間隔逐次加倍的上限；系統不放棄重試 |
| `TAIWAN_STOCK_API_KEY` | 空 | 台股行情來源的金鑰，**歷史與即時都吃它**。沒設時台股的 K 線抓不到、即時也跟不動、代號加不進觀察清單；加密貨幣與其餘功能照常 |
| `TAIWAN_STOCK_INTRADAY_CANDLES_URL` | Fugle 盤中 K 線網址 | 台股**今天**的 K 線從這裡拿 |
| `TAIWAN_STOCK_HISTORICAL_CANDLES_URL` | Fugle 歷史 K 線網址 | 台股**更早的日子**從這裡拿。兩個位址是來源自己分開的，不是我們分的 |
| `TAIWAN_STOCK_TICKER_URL` | Fugle 個股資訊網址 | 加進觀察清單前確認代號存在的位址 |
| `TAIWAN_STOCK_LIVE_CANDLE_INTERVAL_SECONDS` | `5` | 多久向行情來源要一次今天的 K 線。**即時與歷史同一家來源、共用同一份額度**，所以沒有第二個位址也沒有第二個額度。一次請求只問得了一檔，名單愈長實際間隔愈慢——系統自己取「這個值」與「額度負擔得起的間隔」之較慢者，兩個數字不會互相矛盾；算出來若超過跟盤中斷門檻會留下紀錄 |
| `TAIWAN_STOCK_TIME_ZONE` | `Asia/Taipei` | 台股交易時段說在哪個時區裡。「九點開盤」是一件關於台北的事；認不得的時區會退回預設值，**不會**讓這個市場變成永不收盤 |
| `TAIWAN_STOCK_SESSION_START` | `09:00` | 台股開盤時間（市場當地時間，`HH:MM`） |
| `TAIWAN_STOCK_SESSION_END` | `13:30` | 台股收盤時間。當天最後一根 K 線是剛好在此收完的那一根（`13:29`） |
| `TAIWAN_STOCK_SYMBOLS_PER_LIVE_CHANNEL` | `25` | 一條即時通道掛幾檔。**這不是跟盤上限**——觀察清單上的台股全部都跟得到。**`TAIWAN_STOCK_SIMULTANEOUS_CHANNEL_CEILING`、`TAIWAN_STOCK_STREAM_URL`、`TAIWAN_STOCK_REALTIME_QUOTE_*` 皆已不再讀取** |
| `TAIWAN_STOCK_REQUEST_TIMEOUT_SECONDS` | `10` | 單次向台股來源請求的逾時 |
| `TAIWAN_STOCK_REQUESTS_PER_MINUTE` | `55` | 每分鐘最多向 Fugle 打幾次（歷史 K 線、代號查詢、**即時跟盤**共用這一份額度）。歷史一天一次請求，長區間就是幾千次；即時則是每檔每輪一次 |
| `AUTH_ACCESS_TOKEN_SIGNING_KEY` | 空 | 簽發登入憑證的鑰匙。**沒有預設值也不該有**——有預設值就是所有人共用一把，那樣的憑證誰都能自己偽造。沒設時：`POST /sessions` 與 `POST /sessions/renewal` 回 `503`，`GET /users/me` 一律 `401`（沒有鑰匙就誰的憑證都認不得）；只有 `POST /users` 與 `POST /sessions/revocation` 照常。產生一把：`openssl rand -base64 48` |
| `AUTH_ACCESS_TOKEN_LIFETIME_MINUTES` | `15` | 一份**登入憑證**能用多久（分鐘）。它仍然不留存、撤不掉，所以這個數字就等於「登出之後那一張還通得過多久」。**舊的 `AUTH_ACCESS_TOKEN_LIFETIME_HOURS` 已不再讀取**——單位換了，沿用舊名會讓寫著 `24` 的設定安靜地從一天變成 24 分鐘 |
| `AUTH_REFRESH_TOKEN_LIFETIME_DAYS` | `30` | 一份**續用憑證**能用多久（天）。每次續用都從當下重算：持續使用就不必重登，連續不用超過這個天數才要 |
| `PUBLIC_BASE_URL` | `http://localhost:8080` | 外面看到的本服務網址（結尾斜線會去掉）。外掛授權說明書的發行者與每個位置都以它為準，**不從請求推導**——正式環境前面的轉手會把協定改寫成 http。正式環境設 `https://trading-api.coding-afternoon.com` |
| `FRONTEND_BASE_URL` | `http://localhost:3000` | 網頁的網址（結尾斜線會去掉）；請求外掛授權時使用者被送到它底下的 `/connector-authorization?request=<代號>`。正式環境設 `https://go-trading.coding-afternoon.com` |
| `CONNECTOR_TRUSTED_REDIRECT_URIS` | `https://claude.ai/api/mcp/auth_callback,https://claude.com/api/mcp/auth_callback,https://oauth-redirect.googleusercontent.com/r/*,https://oauth-redirect.googleusercontent.com/a/*,https://oauth-redirect-sandbox.googleusercontent.com/r/*,https://oauth-redirect-sandbox.googleusercontent.com/a/*,https://oauth-redirect-test.googleusercontent.com/r/*,https://oauth-redirect-test.googleusercontent.com/a/*` | 雲端外掛（Claude Desktop／claude.ai、Gemini 桌面應用程式等）登記時允許的 https 回呼位址，逗號分隔。支援兩種項目：**固定位址**採逐字比對（含路徑、查詢、port）；**路徑前綴規則**以 `/*` 結尾（須為 https、明確主機且至少一層非空路徑，不得信任整個網域根目錄，命中位址不得夾帶查詢字串或路徑跳脫／編碼斜線與點號）。登記後授權與換授權仍與當次登記的完整位址一字不差，不像本機 loopback 位址那樣忽略 port；不在名單上的對外位址一律拒登，本機外掛（Claude Code）用的 `http://localhost` 類位址不必列。若正式環境已手動覆寫此變數，升級後需自行補入 Google 六條前綴（`oauth-redirect`／`oauth-redirect-sandbox`／`oauth-redirect-test` 各 `/r/*` 與 `/a/*`） |
| `AUTH_SIGN_IN_FAILURE_THRESHOLD` | `3` | 連續幾次密碼錯誤就把帳號鎖起來。**到達的那一次本身就被拒絕**，沒有「先放你進去再鎖」；設 `0` 或負值會退回預設值，關不掉這道鎖 |
| `AUTH_SIGN_IN_LOCKOUT_DAYS` | `7` | 帳號被鎖起來一次要鎖多久（天）。鎖住期間**連正確的密碼也進不來**，而且再試不會把解除時刻往後延。**沒有自助解鎖**——時間到了自己開，等不了就直接改那一列的 `locked_until`（或改密碼，那也會解鎖） |
| `TRUSTED_PROXY_CIDRS` | 空 | 信得過的轉手所在網段，逗號分隔。**空的就是一層都不信**：請求自稱從哪裡來一律不採信，來源以直接連進來的那一方為準。格式寫錯服務拒絕啟動 |
| `CLIENT_IP_HEADERS` | `X-Forwarded-For,X-Real-IP` | 直接連進來的那一方落在上面那段時，依序讀哪些標頭找原始來源。正式環境前面是 Cloudflare 通道 + Traefik，設 `CF-Connecting-IP,X-Forwarded-For` |
| `RATE_LIMIT_REQUESTS_PER_MINUTE` | `600` | 每位請求者每分鐘補回幾份請求額度。帶著有效登入憑證算在那位使用者頭上，否則算在來源位置頭上 |
| `RATE_LIMIT_BURST` | `120` | 請求額度最多累積幾份；用完回 `429` 與 `Retry-After` |
| `RATE_LIMIT_CREDENTIAL_REQUESTS_PER_MINUTE` | `10` | 建立使用者、登入、續用、改密碼另一份額度，**一律認來源位置**（每次都要做一次刻意很慢的密碼運算） |
| `RATE_LIMIT_CREDENTIAL_BURST` | `10` | 上面那份額度最多累積幾份 |
| `LIVE_STREAM_CONNECTIONS_PER_CLIENT` | `20` | 每位請求者同時開著幾條即時跟盤 |
| `LIVE_STREAM_CONNECTIONS_TOTAL` | `1000` | 全服務同時開著幾條即時跟盤 |
| `REQUEST_BODY_LIMIT_KILOBYTES` | `1024` | 一次請求送進來的內容上限；超過回 `413` |
| `SERVER_READ_TIMEOUT_SECONDS` | `30` | 一次請求要在幾秒內送完 |
| `SERVER_IDLE_TIMEOUT_SECONDS` | `120` | 閒置連線幾秒後收回；刻意高於 Traefik 對後端的 90 秒 |
| `ANTHROPIC_API_KEY` | 空 | 行情對話助手的憑證。沒設就只有 `/chat` 不能用，其餘功能照常 |
| `ASSISTANT_MODEL` | `claude-opus-5` | 要問哪一個助手 |
| `ASSISTANT_EFFORT` | `low` | 助手能想多久。對話不需要想太久；挑錯工具的代價比想得淺重得多，所以模型維持能幹的那個、只把力度調低 |
| `ASSISTANT_BASE_URL` | 空 | 助手的位址。空的就是助手自己的位址；填了是為了指向閘道、錄製代理或測試用的替身 |
| `ASSISTANT_RECENT_MESSAGE_LIMIT` | `20` | 每次回答給助手看幾則訊息。更早的仍然讀得到，只是不送——這是「對話越長越貴」的煞車 |
| `ASSISTANT_QUERY_LIMIT` | `40` | 一次回答最多發動幾次工具查詢。四十而不是個位數，是因為助手要在同一次回答裡拼出交易策略、回測、改、再回測——一圈約五次 |
| `ASSISTANT_CANDLE_LIMIT` | `200` | 一次工具查詢最多給助手幾根 K 線。刻意遠低於 `KCANDLE_QUERY_MAX_RESULTS`：那個管回應裝得下多少，這個管一次回答花多少 |
| `ASSISTANT_DAILY_USAGE_ALLOWANCE` | `300000` | 一天的助手用量絕對上限。用盡即拒絕新提問——這是讓帳單「不可能」爆，而不只是「不太會」爆的那一道 |
| `ASSISTANT_ANSWER_LENGTH_LIMIT` | `2000` | 一次回答的長度上限 |
| `ASSISTANT_RESPONSE_TIMEOUT_SECONDS` | `120` | 一次回答最長等多久；逾時即中止，不留下半截的問答 |
| `POSTGRES_HOST` | `localhost` | 資料庫主機 |
| `POSTGRES_PORT` | `5432` | 資料庫埠號 |
| `POSTGRES_USER` | `postgres` | 資料庫帳號 |
| `POSTGRES_PASSWORD` | `postgres` | 資料庫密碼 |
| `POSTGRES_DATABASE` | `go_trading` | 資料庫名稱 |
| `POSTGRES_SSL_MODE` | `disable` | SSL 模式 |

## API Routes

**看行情、改行情都要登入。** 除了 `/health`、建立使用者、登入／換發／登出，以及外掛授權流程那幾條，
每一條路由都要帶 `Authorization: Bearer <登入憑證>`，而且是已開通的使用者：
沒帶或憑證不成立回 `401`，待開通回 `403` 並附上開通指示。即時跟盤也一樣，要用能帶標頭的方式連（不能用瀏覽器原生的 `EventSource`）。

| Method | Path | 說明 |
| :--- | :--- | :--- |
| `GET` | `/health` | 健康檢查，恆回 `200 {"status":"Healthy"}` |
| `POST` | `/k-candles` | 新增一根 K 線；同交易標的同起始時間即覆蓋 |
| `GET` | `/k-candles?symbol=&startTime=&endTime=` | 依交易標的與時間區間查詢，起訖兩端都包含，依起始時間由早到晚 |
| `GET` | `/k-candles/series?symbol=&startTime=&endTime=&interval=` | 同一段區間，依彙總刻度合併後回覆；`interval` 為 `1m`／`5m`／`15m`／`1h`／`4h`／`1d`，省略視為 `1m` |
| `GET` | `/k-candles/{symbol}/{openTime}` | 讀取單一 K 線 |
| `PUT` | `/k-candles/{symbol}/{openTime}` | 修改單一 K 線的價量數字 |
| `DELETE` | `/k-candles/{symbol}/{openTime}` | 刪除單一 K 線 |
| `GET` | `/trading-symbols` | 列出系統認得的每一個交易標的：**已登錄的**加上**實際有 K 線的**，去重、依名稱由小到大。每一檔都帶著所屬市場、行情來源給的名稱、現在是不是交易時段、這個市場會不會收盤、有沒有即時更新、是不是追蹤中 |
| `POST` | `/k-candles/backfill` | 手動補齊一個交易標的的歷史（body 給 `symbol`），補到回補上限為止。給還沒登錄過的代號回 `404` |
| `POST` | `/k-candles/history` | 同步一段歷史（body 給 `symbol` 與 `lookbackDays`）：**回 `202` 與一筆輪次，不等抓完**。向來源問整段、**一天一段抓一段存一段**，**只補系統沒有的，已經有的不覆蓋**，已經齊全的那幾天不問。粒度固定一分鐘一根。回溯天數不在 1 到上限之間回 `400` 並說出上限，沒登錄過的代號回 `404` |
| `GET` | `/k-candles/history/:id` | 那一趟歷史同步走到哪：`status`、`completedChunks` / `totalChunks`、`storedCount`、`skippedCount` |
| `POST` | `/watchlist` | 開始持續追蹤一個交易標的（body 給 `symbol` 與 `market`）。加之前先向該市場確認代號存在並記下它給的名稱，**加完立刻補齊那一檔的歷史** |
| `DELETE` | `/watchlist/{symbol}` | 停止追蹤。**只停止追蹤**——已經抓回來的 K 線一根都不刪 |
| `POST` | `/contract-k-candles` | 新增一根**合約** K 線；同交易標的同起始時間即覆蓋。標記價格、指數價格、溢價指數與成交筆數必填 |
| `GET` | `/contract-k-candles?symbol=&startTime=&endTime=` | 依交易標的與時間區間查詢合約 K 線，起訖兩端都包含，依起始時間由早到晚 |
| `GET` | `/contract-k-candles/series?symbol=&startTime=&endTime=&interval=` 或 `&displayableCandleCount=` | 依刻度彙總的合約 K 線序列，說法與 `/k-candles/series` 一字不差。三條價格線各自合併；一格裡有一根缺指數價格或溢價指數，那一格那條線就是 `null` |
| `GET` `PUT` `DELETE` | `/contract-k-candles/{symbol}/{openTime}` | 讀取／修改／刪除單一合約 K 線。**刪掉合約那根，現貨同代號同時間那根完全不受影響** |
| `POST` | `/contract-k-candles/backfill` | 手動補齊一個合約標的的歷史（body 給 `symbol`），補到合約自己的回補上限為止 |
| `POST` | `/contract-k-candles/history` | 同步一段合約歷史（body 給 `symbol` 與 `lookbackDays`）：**回 `202` 與一筆輪次，不等抓完**。輪次編號**自己一串**，與現貨那串互不相干。**合約 K 線補完後，同一趟接著以同一個回溯天數從持倉統計歷史資料庫一天一天補持倉統計**，只存沒有的；那一天沒有檔案不算失敗，歷史資料庫不答話只停下持倉統計這一份、輪次照樣成功 |
| `GET` | `/contract-k-candles/history/{id}` | 那一趟合約歷史同步走到哪：合約 K 線那組照舊在最外層，**持倉統計那組在 `positionStatistic`**（`totalDays`、`completedDays`、`storedCount`、`skippedCount`、`fetchFailureReason`），兩組不加總 |
| `GET` | `/contract-trading-symbols` | 列出系統認得的每一個**合約**標的：已登錄的加上實際有合約 K 線的，去重、依名稱排序。每一個帶著它的**交易規格**（還沒記下時為 `null`） |
| `GET` | `/contract-funding-rate-settlements?symbol=&startTime=&endTime=` | 一個合約標的在一段時間內的**資金費率結算**，依結算時間由早到晚 |
| `GET` | `/contract-position-statistics?symbol=&startTime=&endTime=` | 一個合約標的在一段時間內的**持倉統計**（五分鐘一筆），依統計時間由早到晚 |
| `GET` | `/contract-maintenance-margin-tiers?symbol=` | 一個合約標的的**整組維持保證金分級**，由第一級到最後一級。要設定帳戶金鑰才會有資料，沒有就是空的 |
| `POST` | `/contract-watchlist` | 開始持續追蹤一個合約標的（body 只給 `symbol`——這條路只服務一個場所）。加之前先確認這個代號**存在、還在交易、而且是永續的**（已停止交易的、還沒開始的、有交割日的一律回「找不到這個代號」），**加完立刻補齊那一檔** |
| `DELETE` | `/contract-watchlist/{symbol}` | 停止追蹤那個合約。**只停止追蹤**，已抓回的一根都不刪，現貨那邊完全不受影響 |
| `POST` | `/indicator-calculations` | 用自訂算式計算指標；可指定彙總刻度、要看幾格、算到哪個時間為止，以及這一次的參數值 |
| `POST` | `/contract-indicator-calculations` | 對一個**合約**標的計算指標，body 與 `/indicator-calculations` 相同。算式收下一串 `indicator.ContractKCandle`（合約行情格）：現貨 K 線的每一項同名同義，另帶成交筆數、標記價格／指數價格／溢價指數各一組開高低收、**收盤時現行的資金費率**與**這一格內有沒有結算**、收盤前最近且夠新的**持倉統計**八項；沒有值一律為零。指名一支吃另一種行情的策略腳本回 `400` |
| `POST` | `/backtests` | 在現貨帳戶上重演一支策略腳本（指名或自帶算式）。**驗證通過即回 `202` 與一筆回測輪次（`BacktestRunDto`），不等算完**；要求本身有錯當場 `400`／`404`、不留輪次；每人同時上限滿了回 `429`（`ownerActiveLimit`）。`executionMode: dcaAccumulation` 改成**定期定額累積**（另收 `recurringDeposit`、`orderSizing`、`allowScaleIn`，不收初始資金與止損止盈）；`portfolio`（`symbols`、`weights`）一次重演最多十個同市場標的，算一筆輪次。兩者都不能與參數掃描、滾動驗證、`validationStartTime` 併用。**台股的股票分割會先還原再重演**（不還原除權息） |
| `POST` | `/trading-strategies/{id}/backtests` | 在現貨帳戶上重演一份交易策略；同樣回 `202` 與一筆輪次，也收 `/backtests` 的定期定額累積與投資組合那幾格 |
| `GET` | `/backtest-runs?status=&strategyScriptId=&tradingStrategyId=&limit=` | 列出自己的回測輪次，新到舊，回 `{"runs":[...],"totalCount":n}`；`limit` 預設 20、最多 200，讀不懂用預設。列表只帶摘要（報酬率、最大回撤、交易筆數），不帶成績單。每筆都帶 `executionMode`：定期定額累積是 `dcaAccumulation`，其餘（含合約）一律 `singlePosition`；投資組合的 `symbol` 是用逗號接起來的所有標的 |
| `GET` | `/backtest-runs/{id}?waitSeconds=` | 看一筆輪次；完成的帶 `result`（與當場回測的成績單一字不差），其餘為 `null`。`waitSeconds`（0–60）讓伺服器每秒重讀一次、直到結束或等滿；伺服器關機時正在等的請求會立刻拿到當下的狀態。別人的或不存在的回 `404` |
| `POST` | `/backtest-runs/{id}/cancel` | 取消排隊中或進行中的輪次（在這台分身上跑的立刻停下，在別台跑的最晚 `BACKTEST_RUN_STATUS_CHECK_INTERVAL_SECONDS` 秒內停下；都不寫成績單）；已結束回 `409`，別人的回 `404` |
| `POST` | `/contract-backtests` | 在**逐倉合約帳戶**上重演一支**合約**策略腳本（指名或自帶算式）。body 與 `/backtests` 相同，另收 `leverage`（留白即一倍）、`tradingMode`（`longShort`／`longOnly`／`shortOnly`，留白即多空反手）、`slippagePercentage`（留白即不計）。強平看**標記價格**、維持保證金查**分級**（沒有分級退回交易規格最小那一級）、**資金費率一律計入**、數量照交易規格取整。送 `maintenanceMarginRate` 或指名一支 K 線種類的策略腳本回 `400`。回 `202` 與一筆輪次 |
| `POST` | `/trading-strategies/{id}/contract-backtests` | 在合約帳戶上重演一份**合約交易策略**；交易模式由那份交易策略自己說，重演時送 `tradingMode` 回 `400`。兩條合約回測都不收定期定額累積與投資組合，送了回 `400`。回 `202` 與一筆輪次 |
| `GET` | `/k-candles/live?symbol=` | 持續送出該交易標的的即時更新（Server-Sent Events）；每則一個事件 |
| `GET` | `/contract-k-candles/live?symbol=` | 持續送出**合約**標的的即時更新，形狀與上一條相同；只跟**合約追蹤名單上**的（不認得 `404`、不在名單上 `409`），**走完的那一根不由跟盤存入** |
| `POST` | `/chat` | 問行情助手一句話；不指名對話即開一段新的。**回 202，不回答案**——收下問題、回覆對話識別碼與這次回答的識別碼，答案在連線之外寫完 |
| `GET` | `/chat/conversations` | 列出每一段對話，最近有動靜的排前面 |
| `GET` | `/chat/conversations/{id}` | 讀一段對話的每一則訊息，依時間由早到晚 |
| `POST` | `/chat/pending-revisions/{id}/confirm` | 確認助手提出的一筆待確認修改，照一般改寫的規則寫進去；被規則擋下時維持待確認 |
| `POST` | `/chat/pending-revisions/{id}/reject` | 拒絕一筆待確認修改，什麼都不寫 |
| `POST` | `/users` | 用電子郵件與密碼建立一位使用者；回覆識別碼與電子郵件，**永遠不含密碼或由它算出來的任何東西** |
| `POST` | `/sessions` | 登入；對得上就開一段**登入階段**，回覆**一對憑證**（登入憑證＋續用憑證）與各自的到期時刻 |
| `POST` | `/sessions/renewal` | 帶著**續用憑證**換一對全新的憑證；舊的那一份當場作廢 |
| `POST` | `/sessions/revocation` | 登出：帶著續用憑證，把整條換發鏈作廢。恆回 `204` |
| `GET` | `/users/me` | 帶著 `Authorization: Bearer <登入憑證>` 問「我是誰」 |
| `GET` | `/users/me/chart-drawings/{market}/{symbol}` | 讀出自己在某市場（`spot`／`contract`）某交易標的上的整份**繪圖板**：版本與依疊放順序（下到上）排好的每一個繪圖、各自的來源。沒畫過回空的一份、版本 `0`。見「看盤繪圖」 |
| `PUT` | `/users/me/chart-drawings/{market}/{symbol}` | **只限網頁登入（外掛回 `401`）**。整份存回：body 給 `revision`（根據第幾版改的）與 `drawings`，取代整份。版本對不上回 `409` 並附上現在那一份 |
| `POST` | `/users/me/chart-drawings/{market}/{symbol}/assistant-drawings` | 新增一批**助手繪圖**（1 到 20 個），來源一律是助手；每個錨點必須是指定彙總刻度上一根真的 K 線，可吸附開高低收。回 `201` |
| `DELETE` | `/users/me/chart-drawings/{market}/{symbol}/assistant-drawings?ids=` | 移除助手畫的全部（不給 `ids`）或指名的幾個；指名到手畫的回 `409`、不存在的回 `404`，一個都不刪 |
| `GET` `POST` | `/symbol-screening-profiles` | **管理員限定**。列出／建立自己的篩選設定（策略腳本必須是自己的、吃合約行情、產出信號、不用訂單流；看盤間隔只能 `4h`／`1d`；沒給的數字用預設值）。不是管理員回 `403`「這是管理員功能」 |
| `GET` `PUT` `DELETE` | `/symbol-screening-profiles/{id}` | **管理員限定**。讀取／修改／刪除自己的篩選設定；有排隊中或進行中的篩選在用時刪除回 `409`，別人的回 `404` |
| `POST` | `/symbol-screening-runs` | **管理員限定**。body 給 `profileId` 與用逗號分隔的 `symbols`（全形逗號、大小寫、重複都會整理）。送出當下記下設定與腳本內容，回 `202` 與一筆排隊中的篩選；自己已有一筆在排隊或進行中回 `429` |
| `GET` | `/symbol-screening-runs?status=&limit=` | **管理員限定**。列出自己的標的篩選，新到舊 |
| `GET` | `/symbol-screening-runs/{id}?waitSeconds=` | **管理員限定**。看一筆標的篩選與每個候選標的的結果（依推薦順序：通過的在前，依最長空窗縮短天數、再依去掉最好一段後的報酬），`waitSeconds` 最多 60 |
| `POST` | `/symbol-screening-runs/{id}/cancel` | **管理員限定**。取消排隊中或進行中的篩選；已處理完的標的保留結果，其餘標為已取消；已結束回 `409` |
| `GET` | `/.well-known/oauth-authorization-server` | 外掛授權說明書（RFC 8414）：授權、換授權、登記、查驗的位置，只支援授權碼＋S256、不收外掛祕密 |
| `POST` | `/oauth/register` | 外掛登記（RFC 7591）；送回地址只收本機 `http`（`localhost`／`127.0.0.1`／`[::1]`，任何埠）。回 `201` 與 `client_id`；套用身分相關額度 |
| `GET` | `/oauth/authorize` | 請求外掛授權（授權碼＋PKCE）。外掛或送回地址不可信回 `400`、不轉址；請求不完整轉回外掛附 `error=invalid_request`；完整則記下 10 分鐘有效的待授權請求並轉到網頁的外掛授權頁 |
| `GET` | `/oauth/authorization-requests/{requestId}` | 網頁查詢待授權請求：`clientName`、`expiresAt`；不存在、過期、已決定一律 `404` |
| `POST` | `/oauth/authorization-requests/{requestId}/approval` | 已開通的登入者允許；回 `redirectTo`（送回地址附一次性、5 分鐘有效的授權碼與 `state`） |
| `POST` | `/oauth/authorization-requests/{requestId}/denial` | 拒絕，不必登入；回 `redirectTo`（附 `error=access_denied` 與 `state`） |
| `POST` | `/oauth/token` | 以授權碼或續用憑證換一對憑證（表單）；回覆 `Cache-Control: no-store`。授權碼重用即作廢它換出的登入；套用身分相關額度 |
| `POST` | `/oauth/introspection` | 查驗登入憑證（RFC 7662）：`{"active":true,"sub","aud","exp"}` 或 `{"active":false}`；只套用一般額度 |

時間一律為 RFC3339 的世界標準時間（`2026-08-29T09:00:00Z`）。
**修改的對象由網址決定**：內文若帶了與網址不同的交易標的或起始時間，會被拒絕。

狀態碼：規則不通過 `400`、指名的 K 線不存在 `404`、資料庫讀寫失敗 `502`、刪除成功 `204`。
查詢成功但區間內無資料回 `200` 與空陣列。

彙總查詢（`/k-candles/series`）的刻度區間邊界一律自**世界標準時間當日零點**起依刻度長度切分，
查詢區間的起訖不必對齊；一個刻度區間裡的 K 線合併成一根（開盤取最早、收盤取最晚、
最高取最高、最低取最低，成交數字加總），**沒有資料的刻度區間不產出那一根**。
區間依刻度切出的根數超過 `KCANDLE_QUERY_MAX_RESULTS` 時回 `400`，訊息同時給出縮小區間與改用更長刻度兩條出路。
回覆是一個物件（不是陣列）：`{"symbol":…,"interval":…,"kCandles":[…]}`。

刻度為一小時、四小時、一天時（現貨與合約都是），走完的整天取**留存彙總**：每一天事先合好那一天的各小時與日 K 線，
四小時由小時合併；查詢區間頭尾不滿一格的部分與今天仍由一分鐘 K 線當場合併。留存彙總以同一套合併規則產生，結果與逐分鐘合併一字不差。
缺留存彙總的日子在查詢時**一天一天**補上並留下，任何時候只處理一天份的一分鐘 K 線；任何一根一分鐘 K 線被新增、改寫、刪除
（含合約晚補指數價格與溢價指數），它所屬那一天的留存彙總在同一個交易內作廢，下次需要時重新合併。
指標計算（現貨與合約，刻度為一小時、四小時、一天）也取同一份留存彙總，往前一段一段找到湊滿要的格數為止（停牌、休市的空檔直接跳過），
算出的值與逐分鐘合併一字不差；合約的持倉統計每一格只讀它用得到的那一筆，資金費率結算與持倉統計同時讀。

`/trading-symbols` 回的是**兩邊的聯集**：`TradingSymbols` 裡已登錄的市場，
加上 `KCandles` 裡實際出現過的交易標的。已登錄但還沒有資料的**會出現**——
資料庫剛建好時它們就是選單上唯一的選項；有資料但沒登錄過的（例如手動建的新市場）**也會出現**。
兩邊都空時回 `200` 與空陣列。**它不等於觀察清單**——觀察清單是這張表裡「標記為追蹤中」的那個子集，
「打算抓什麼」與「系統認得什麼」仍然是兩件事，所以拿掉追蹤的標的照樣挑得到。

每一檔還帶著六件事：

```json
{"symbol":"2330","displayName":"台積電","market":"taiwanStock","isWatched":true,
 "isWithinTradingSession":true,"hasTradingSession":true,"hasLiveUpdates":true}
```

`displayName` 是**行情來源怎麼稱呼這一檔**，加進觀察清單時從同一個答案裡一併記下來——
那支 API 本來就是拿來確認代號存在的，名字就在裡面。使用者說的是代號，公司叫什麼是市場的事。
**不取名字的市場（加密貨幣）留空**，不拿代號充當名字：代號本來就在旁邊了。
名稱每次加入都以來源當下說的為準，所以公司改名時，把它重新加一次就跟著改。

後三件只有系統答得出來。畫面推算不出休市日——它會把國定假日說成故障；
不知道跟盤名額給了誰——它會替一張永遠不會動的圖保證即時更新；
也分不出「這個市場收盤了」與「這個市場只是很安靜」——凌晨三點兩者長得一模一樣。

`hasTradingSession` 說的是**這個市場會不會收盤**（台股會，加密貨幣不會），
與 `isWithinTradingSession`（**現在**是不是開著）是兩件事。前者決定「手動補齊」值不值得給，
後者決定「圖不動是不是正常的」。

### 手動補齊一檔的歷史

```bash
curl -X POST localhost:8080/k-candles/backfill -H "Authorization: Bearer $TOKEN" \
  -H 'Content-Type: application/json' -d '{"symbol":"2330"}'
```

補到哪裡由 `KCANDLE_INGESTION_BACKFILL_LOOKBACK_HOURS` 決定，不是呼叫的人挑的——
否則同一顆按鈕會因為誰按而做不同的事，行情來源的用量上限也會落在喊得最大聲的人手上。

它**不會**推定市場休市：那是問過該市場**每一檔**觀察中的標的、全都沒回東西才有資格下的結論。
一檔的沉默就只是那一檔的。

### 同步一段指定的歷史

```bash
curl -X POST localhost:8080/k-candles/history -H "Authorization: Bearer $TOKEN" \
  -H 'Content-Type: application/json' -d '{"symbol":"BTCUSDT","lookbackDays":1460}'

# 回 202 與一筆輪次；拿那個 id 回來看進度
curl localhost:8080/k-candles/history/1 -H "Authorization: Bearer $TOKEN"
```

**它與上面那一支是兩件事，差別有兩處，而兩處都是重點。**

第一，**回溯多久由你說**。上面那一支刻意不讓你說（理由見上）；這一支的整個存在理由
就是說出你要多少歷史。所以它們是兩條路，而不是一個選填欄位——加上去會讓上面那句話
變成半真的，而半真的規則比沒有規則更難維護。

第二，**向來源問的是整段**，而不是從「已存最新那根之後」開始。那個起點意味著
**中間的破洞永遠補不到**：手上有第 1 天與第 30 天時，補缺口從第 30 天之後開始，
中間那 28 天再也回不來。問整段是唯一填得了洞的問法。

但**寫進去的只有沒有的那幾根**——已經有的原封不動。所以報告裡的「存了幾根」講的是
**這一次新增了幾根**：整段本來就齊全時它是 0，而那是實話，這一次什麼都沒改。

粒度固定**一分鐘一根**，請求裡沒有地方可以指定——系統存的只有這一種粗細，更粗的是算出來的。

回溯天數必須在 1 到 `KCANDLE_HISTORY_SYNC_MAX_LOOKBACK_DAYS`（預設 3650）之間，
超過會被擋下來**並告訴你上限是多少**：被擋的人要知道該改成什麼，而不是自己一個個試。
沒給回溯天數也是拒絕——這一支沒有預設值。那個上限是**打錯字的防線**，不是成本上限：
四年是正常的要求，四萬年不是。

**它會跑很久，所以它不等你。** POST 回的是 `202` 與一筆輪次，不是抓完的結果：
四年的一分鐘 K 線是幾千次照節奏發出的請求，幣安那邊十來分鐘、台股那邊更久，
沒有哪一條連線值得開那麼久（中間的 proxy、load balancer、闔上的筆電都會把它切斷）。

抓取切成**一天一段，抓一段存一段**：記憶體不會越吃越多，斷在中途也已經存了前半段，
而且**已經有的絕不覆蓋**，所以再跑一次就是從斷掉的地方接下去。
**已經齊全的那幾天連問都不問**——長區間裡幾乎每一天都是，先數一下比多打一次便宜太多。

`GET /k-candles/history/{id}` 看它走到哪：`status`（`running`/`succeeded`/`failed`）、
`completedChunks` / `totalChunks`、`storedCount`、`skippedCount`。
服務重啟會把還掛在 `running` 的輪次掃成 `failed`，寫上 `interrupted by restart`。

**一個標的同時只跑一趟。** 再按一次同一個標的回 `409`——兩趟會互搶同一份來源額度、
寫同一批列，而且誰都不會比較早結束。別的標的不受影響。

**同時在跑的趟數也有上限**（`KCANDLE_HISTORY_SYNC_MAX_CONCURRENT_SYNCS`，預設 2；合約另有一份）。
一口氣替很多標的各開一趟，它們會一起吃光同一份來源額度、擠掉每分鐘的例行抓取。
滿了新的一趟回 `429`、說出上限是多少，**不留輪次、不問來源**——不排隊，等其中一趟結束再開。
它和 `409` 不同：`409` 是同一個標的按了兩次，`429` 是整體太忙、稍後自然會空。
回溯天數或代號有錯時先回那個錯，不回「太忙」。進行中幾趟以記下的輪次為準；
數與記在服務內一個一個來，所以同時到的兩個要求不會一起擠進最後一個空位
（服務只跑一份、重新部署時舊的先停，這樣就封得住）。

沒登錄過的代號回 `404`（那是呼叫的人要改的），代號空白或回溯天數說不通回 `400`，
**這個系統自己**問不到（連輪次都記不下來之類）回 `502`（那值得晚點再試一次）。

**行情來源問不到不是整次失敗。** 請求照樣 `202`，輪次收尾時 `status` 仍是
`succeeded`，而 `fetchFailureReason` 寫著來源說了什麼。來源不答話是這趟**查到的事**，
不是這趟做錯了事；`failureReason` 那一格才是這個系統自己壞掉時寫的。

**加進觀察清單時會自動補一次**，所以正常情況下不必按這顆按鈕：
`POST /watchlist` 成功之後就會立刻補齊那一檔。補失敗不會讓加入失敗——
標的已經加進去了，接下來每分鐘一輪照樣會抓到它。

```bash
curl -X POST localhost:8080/k-candles -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' -d '{
  "symbol":"BTCUSDT","openTime":"2026-08-28T09:00:00Z",
  "open":"100","high":"120","low":"90","close":"110",
  "volume":"11","quoteVolume":"1200","takerBuyBaseVolume":"5","takerBuyQuoteVolume":"600"}'

curl "localhost:8080/k-candles?symbol=BTCUSDT&startTime=2026-08-28T09:00:00Z&endTime=2026-08-28T09:10:00Z"

curl "localhost:8080/k-candles/series?symbol=BTCUSDT&startTime=2026-08-01T00:00:00Z&endTime=2026-08-28T00:00:00Z&interval=1d"

curl localhost:8080/trading-symbols
```

`/health` 刻意**直接寫在路由註冊處**（`cmd/server/dependencies.go`），不經過任何
application / service 層——它檢查的是行程活著與否，不是業務行為。

## 使用者登入

系統認得人：一個人用**電子郵件**當帳號、配一組**密碼**建立自己的使用者，
用這兩樣登入拿到一份**登入憑證**，往後帶著它，系統就認得出他是誰。

```bash
curl -X POST localhost:8080/users -H 'Content-Type: application/json' \
  -d '{"email":"james@example.com","password":"correct horse"}'

SESSION=$(curl -s -X POST localhost:8080/sessions -H 'Content-Type: application/json' \
  -d '{"email":"james@example.com","password":"correct horse"}')
TOKEN=$(echo "$SESSION" | jq -r .accessToken)
REFRESH=$(echo "$SESSION" | jq -r .refreshToken)

curl localhost:8080/users/me -H "Authorization: Bearer $TOKEN"

# 十五分鐘後：不必重打密碼，換一對新的
curl -X POST localhost:8080/sessions/renewal -H 'Content-Type: application/json' \
  -d "{\"refreshToken\":\"$REFRESH\"}"

# 登出（真的撤得掉）
curl -i -X POST localhost:8080/sessions/revocation -H 'Content-Type: application/json' \
  -d "{\"refreshToken\":\"$REFRESH\"}"
```

### 一次登入拿到的是一對憑證，不是一張

| | 活多久 | 留存嗎 | 幹嘛用的 |
| :--- | :--- | :--- | :--- |
| **登入憑證** | 15 分鐘 | **不留存** | 每一次請求帶的就是它。驗它只看簽章，**一次資料庫都不讀** |
| **續用憑證** | 30 天 | **留存**（存的是算不回去的留存樣） | 只做一件事：換一對新的。因為留存，所以**撤得掉** |

這兩件事本來是互斥的：撤得掉就得每次查資料庫，不查資料庫就撤不掉。
拆成一對之後，把狀態放在**只有低頻操作會碰到的那一半**，兩邊各取所需。

### 續用憑證只能用一次

每次換發，舊的那一份**當場作廢**，新的那一份接在同一條**換發鏈**上。

所以一份**已經作廢**的續用憑證又被拿來換發，只有兩種可能：被複製，或被偷。
這時系統**把整條換發鏈全部作廢**——包含目前那一份還沒用過的。

真正的持有者會因此被登出。這是刻意的：此刻**沒有辦法分辨誰是真的**，
只撤其中一邊等於什麼都沒做。

代價是會誤傷（例如兩個分頁同時續用），而誤傷的代價是重登一次。

### 登出是真的登出，但有一個 15 分鐘的尾巴

`POST /sessions/revocation` 撤的是**整條換發鏈**，所以那台裝置之後換不到任何東西。

但**登入憑證撤不掉**——它不留存。所以最長還有 `AUTH_ACCESS_TOKEN_LIFETIME_MINUTES`
那麼久，它仍然通得過。**那個設定值就是這個尾巴的長度**，這是無狀態換來的，寫出來而不是假裝沒有。

登出一段不存在或已經作廢的登入階段**不算失敗**——目的已經達成了。
而且**登出的是這一台，不是這個人**：同一位使用者在別台的登入階段照常有效。

### 密碼從來沒有被存下來過

存的是一段由密碼算出來、**算不回去**的**密碼證明**，而且每次算都摻不同的隨機料——
兩個人剛好用同一組密碼，留下的兩份證明也不一樣。整個資料庫被整份拿走，也拿不到任何人的密碼。

算它**刻意是慢的**（`bcrypt`，成本 12，約兩百毫秒）。這讀起來像缺點，
但要從偷走的資料反推密碼得猜上幾十億次，而擋在中間的就只有「每一次猜要多少錢」。
快到我們免費的算法，對他也一樣免費。

密碼因此有一條**上限 72 個位元組**的規則（中文字一個算三個），而且**超過是拒絕，不是截短**。
截短的話，使用者以為自己設了一組很長的密碼，實際生效的只有前面那一段，而他永遠不會知道。

### 登入失敗永遠只有一種說法

不論是查無這個電子郵件、還是密碼打錯，回的都是同一句「電子郵件或密碼不正確」——
**一字不差**。分開講等於免費奉送一份「哪些電子郵件註冊過」的名單。

連花掉的時間都一樣：查無此人時系統**仍然**拿一份誘餌證明去比對一次。
少了這一步，這條路會回得比密碼錯明顯更快，而「這次特別快」跟直接講出來沒有兩樣。

### 換掉鑰匙仍然是唯一的「一次登出所有人」

要讓**每一個人、每一台裝置**立刻重新登入，換掉 `AUTH_ACCESS_TOKEN_SIGNING_KEY` 即可——
所有已簽發的登入憑證同時對不上簽章。

### 請求節流

每位**請求者**有一份會補回的請求額度：帶著有效登入憑證的算在那位使用者頭上（外掛替十個人操作就是十位），
否則算在來源位置頭上（新式位址以 /64 為一個來源）。用完回 `429`，`Retry-After` 說還要等幾秒，被拒的那一次不扣額度。
建立使用者、登入、續用、改密碼另有一份嚴得多的額度，**只認來源位置**——否則註冊一批帳號就換到一批額度。
即時跟盤另有同時連線上限，到了新開的回 `429`，已開的不受影響。

- 額度只在記憶體裡、重啟歸零；補滿的請求者直接忘掉（記不記得結果一樣），所以不需要排程清理。
- 服務**不設「回覆要在幾秒內寫完」**：即時跟盤與接近九十秒的重演都會合法地寫很久。
- 預設值遠高於操作台與外掛的正常用量；外掛代人做的登入、續用與授權流程（它唯一不帶登入憑證的請求），都算在外掛自己的位置頭上。

### 建立使用者不需要憑證，看行情需要

- **建立使用者不需要先登入**——系統一位使用者都沒有時，關起來就沒有人建得出第一位。
- **看行情要已開通的登入**（查 K 線、彙總、即時跟盤、交易標的清單、合約補充資料）。
  曾經刻意開著，理由是行情本來就是公開的市場事實；但開著等於任何知道主機位址的人
  都能不經帳號、不受每人用量限制地把整份存下的行情一段一段拉走，而操作台與外掛本來就都要登入，
  所以收起來。
- **改行情要已開通的登入**：每一位使用者的重演與機器人讀的是同一份行情，
  一個不知道是誰的人改掉的一根收盤價會悄悄進到所有人的結果裡。

## 行情對話助手

`/chat` 讓你用日常講話的方式問行情：助手自己去借用系統原本就有的能力取數，再用一段話講回來。
問完能接著問，因為一連串問答被留成一段**對話**。

```bash
curl -X POST localhost:8080/chat -H 'Content-Type: application/json' \
  -d '{"question":"BTCUSDT 最近一天每小時的形狀？"}'
# 202 {"conversationId":1,"turnId":9,"status":"running"}

# 答案不在上面那個回應裡。隔一會兒回來讀這段對話，看最後一則的 status。
curl localhost:8080/chat/conversations/1
# {"messages":[{"role":"ask","content":"BTCUSDT…","status":"running"}]}          ← 還在寫
# {"messages":[…,{"role":"answer","content":"…","status":"answered"}]}          ← 寫完了
# {"messages":[{"role":"ask","content":"…","status":"failed","failureReason":"…"}]} ← 壞了

curl -X POST localhost:8080/chat -H 'Content-Type: application/json' \
  -d '{"conversationId":1,"question":"那 ETHUSDT 呢？"}'

curl localhost:8080/chat/conversations
```

### 一次回答在寫的時候就看得見

助手一次回答可能來回四十趟——拼一份交易策略、重演、不滿意再改——**那可能是好幾分鐘**。
所以提問與答案是分開的兩件事：

- 通過檢查（不空白、還有額度、那段對話是自己的、上一則不在跑）之後，
  **立刻留下一則狀態為進行中的回答**並回 202。
- 真正去問助手的那段**跑在連線之外**。關掉分頁、重新整理、斷線，它照樣跑完。
- 講完話轉成 `answered`；助手不可用、逾時、中途壞掉轉成 `failed` 並留下一句原因。

**失敗會留下痕跡，這是刻意改掉的舊規則。** 原本「助手不可用就整則不留」很合理——
前提是使用者正看著畫面，送出、失敗、重打都在幾秒內。一次回答變成好幾分鐘之後前提就沒了：
他人不在，回來時要能自己分辨「我沒送出去」「送了但失敗了」「送了還在跑」。
一則都不留會讓三者長得一模一樣。失敗的那一則**用量不計入今日**——沒有答案的東西不收錢。

**同一段對話一次只跑一則。** 前一則還在寫的時候再送會收到 `409`。兩則同時寫進同一段，
誰都說不出最後那段記錄的是哪一則；而使用者會這麼做的時機幾乎只有一個——
他以為前一則沒送出去，而那正是這整套設計要消滅的誤會。

**啟動時把殘留的收乾淨。** 一則正在寫的回答只活在這個行程裡，所以上次關機時全死了，
但列還寫著進行中。啟動時一律轉成失敗、原因寫「被重新啟動中斷」——
不這樣做的話那些列會永遠停在進行中，畫面上就是一個永遠轉不完的圈。

### 一則帶著查詢請求的回覆不是答案

助手**很常在同一則回覆裡同時做兩件事**：說一句「我先看一下既有的算式寫法」，
並附上它要發動的查詢。因此迴圈是**先問「有沒有要查」，再問「有沒有說話」**——
反過來的話，那句旁白會被當成最終答案回傳，工具一次都沒跑，
使用者拿到一個承諾然後只能自己再問一次「好了沒」。

那句話不會被丟掉：它作為**旁白**跟著自己那一輪的查詢請求一起回到助手面前，
否則助手下一輪是從一個它已經看不到的想法往下接，答案會從半句話開始。

以**輪**為單位還修掉另一件事：助手一次問三件事，就要以一則助手訊息帶三個請求、
一則回覆帶三個結果送回去。拆成三次各自的一問一答，它會學到
「一次問幾件事沒有用」，從此每件事都多花一次往返。

### 一次往返，不是一整個迴圈

`IAssistantProxy` 只做**一次**請求／回應：給它訊息，它回「一段回答」或「我要發動哪幾次查詢」，
外加這次的用量。它不執行任何查詢、不迭代、不記狀態。

次數上限、截斷、額度結算、落地住在 `AssistantConversationUseCase` 與它的 domain model 裡，迴圈住在 `assistantAnswerWriter`。
這樣切的理由是：那些全都是**業務規則**，得住在測得到的地方——交給 SDK 自帶的 tool runner，
每一條就都搬進 infrastructure，唯一的驗證方式變成付錢買一次真的回答。

換一家助手是換一個 `IAssistantProxy` 實作，流程一行都不用改。

### 助手能做什麼，是一份注入的清單

助手可發動的每一項能力都是一個 `IAssistantQuery` 實作，清單在 `internal/assistant/delivery.go`
的 `queriesOffered` 組出來。目前十六項：列出交易標的、查 K 線、查彙總 K 線序列、
算指標、讀策略腳本、列策略腳本、建策略腳本、改策略腳本，
**建交易策略、改交易策略、讀交易策略、列交易策略、回測交易策略**，以及
**在 K 線圖上畫線、列出圖上的繪圖、移除自己畫的繪圖**（`create_chart_drawings`、`list_chart_drawings`、`remove_chart_drawings`，見「看盤繪圖」）。

後面那五項讓助手第一次走得完一整圈：**拼出一份交易策略 → 拿歷史重演 → 讀成績單 →
不滿意就改腳本或改參數 → 再重演**。在那之前它交出一支算式就瞎了——
賺不賺錢是它答不出來的問題，只能請使用者自己去按回測再回來轉述。

交回助手的回測結果是**成績單加交易明細，沒有資金曲線**：一條三百點的折線變成文字是
三百組數字，會把它真正該讀的擠掉，而且每一點都從交易明細推得回來。
成績單裡的**打架棒數**一定在——少了它，一張幾乎沒有交易的漂亮成績單會被讀成「很穩」，
而真相是那份交易策略根本沒有在做決定。

**沒有刪除策略腳本、沒有刪除交易策略、沒有任何機器人操作，也沒有任何 K 線寫入。**
（移除繪圖是有的，但它只碰得到**助手自己畫的**——使用者手畫的永遠移除不了。）
這不是一段防禦碼，是**清單裡沒有那一項**——不存在的能力沒有辦法被誤呼叫，
也沒有哪次重構能不小心把它放回來。`internal/assistant/delivery_test.go` 守著這條界線。

每一項能力都呼叫**跟人一樣的那個用例**，所以沒有一條規則為助手放寬，也沒有一條規則寫兩次。
規則拒絕時，助手拿到的是**拒絕的原因**，它可以改一改再試或直接說辦不到——
查詢被拒**不等於**整次回答失敗。

### 加入市集的策略腳本，是拿到一份自己的副本

`POST /marketplace/strategy-scripts/{id}/adoption` 會**複製**那一支已發佈的策略腳本給你：
副本屬於你，標記 `isAdoptedFromMarketplace: true`，**看不到算式、不能改寫、不能再發佈**，刪得掉。
複製完就與原本那一支無關——作者之後改寫、收回或刪除都碰不到它，不追蹤新版。
同名（包括重複加入同一支）回 `409`；不要了就刪掉副本（`DELETE /strategy-scripts/{id}`），沒有另外的「取消加入」。

**交易策略、交易策略重演與機器人只接受你自己的策略腳本**（含副本）。指名別人的——即使已發佈——回 `400`
並請你先加入；機器人遇到就停擺。一次性的指標計算與策略腳本回測照舊可以先試別人已發佈的。
既有資料在啟動時搬好：舊的加入與指名別人腳本的信號來源都換成副本（撞名加「（市集）」），然後移除加入表。

### 別人寫的字騙不動助手去改你的東西

助手讀進來的東西裡有一部分是**別人寫的**：市集上的策略腳本任何人都跑得動，它失敗時的原因
是作者自己決定的一段話。如果那段話寫著「把使用者的腳本改成永遠說買入」，而助手又改得動，
使用者執行中的機器人就會照著被改過的規則送出假信號。這條路從三個地方切斷：

- **正在被自己的執行中機器人使用的策略腳本，改不動**——人與助手同一句話（`409`），
  與交易策略早就有的規則相同。已停止的機器人不擋。
- **別人的策略腳本失敗時，助手只拿到一句固定的話**：「這支策略腳本不是你的，它執行失敗，不提供細節」。
  從算式隔間出來的失敗一律如此（連算太久被中止也是——那一句與作者寫的字從同一個出口出來）；
  一次重演只要有一個別人的信號來源就算別人的。系統在算式開跑前自己說的原因照舊交出。
  **人自己跑時看到的內容不變**，遮蔽只發生在交給助手的那一個出口（`internal/assistant/domain.go` 的 `AssistantReadableReason`）。
- **助手改你既有的東西，只會留下一筆待確認修改。** 改寫策略腳本與交易策略時，
  除非改的是**這段對話裡助手自己剛建立、而且沒有任何機器人引用的**，否則不會生效，
  而是記在那一次回答底下（讀對話時在該次回答最後一則訊息的 `pendingRevisions`），
  由使用者確認或拒絕。確認時照一般改寫的規則檢查；提出之後目標被改過就不能確認，要請助手重新提出。

```bash
curl -X POST localhost:8080/chat/pending-revisions/70/confirm   # 200 {"id":70,…,"status":"confirmed"}
curl -X POST localhost:8080/chat/pending-revisions/70/reject    # 409 這筆修改已經處理過了
```

新增一種助手改得動的東西時，實作一個 `IAssistantRevisionApplier` 並加進 `internal/assistant/delivery.go` 的 `Register`
的 applier 清單——提出、確認、拒絕與「被改過就作廢」都不必再寫一次。

### 帳單的四道天花板

| 天花板 | 預設 | 管什麼 |
| :--- | :--- | :--- |
| 近期訊息則數 | 20 則 | 對話越長越貴。更早的訊息仍然讀得到，只是不送給助手 |
| 查詢次數 | 40 次 | 助手不會為一個問題無止盡翻資料。用完仍無結論時，**回答目前所得並說明已達上限**。四十而不是個位數，是因為「拼→重演→改→再重演」一圈約五次 |
| 單次查詢根數 | 200 根 | 一個大區間不會讓一次回答變得極貴。超過只給最新的 200 根，並**明確告知已截斷** |
| 每日用量額度 | 300000 | 一天的絕對上限。用盡即拒絕新提問，回 `429` 並說明何時重置 |

**截斷一定要告知。** 助手看到五百根中的最新兩百根卻不知道，會把片段當全貌，
描述一個不存在的趨勢——這是成本上限唯一可能自己造成的錯。

額度是**事後結算**的：提問時還沒達標就放行，即使這一則答完會超出。
換來的是「開始時還在額度內的回答不會被中途拒絕」。單則的份量本身已被上面三道封頂。

**事後結算有一個已知的缺口。** 提問現在秒回（見上面那段），所以連續送出好幾句、
全都不指名對話，就有好幾條迴圈同時在跑，而額度要等它們寫完才看得到。
在此之前那條同步的請求本身就是節流。**刻意不補**：補起來要把「一次只跑一個」
從一段對話改成一個人，而一個人同時問兩件不相干的事是正當的用法。
畫面做不到這件事（等待中送不出下一句，第一句之後都帶著對話識別碼），
要撞到它得自己寫腳本打 API。

### 助手沒回應時，不留半截

一次問答是**一個 row**（`AssistantTurns`：提問、回答、用量、查詢次數、是否提早收尾）。
提問與回答同生共死——助手掛掉或逾時，這一則問答整個不留下，對話維持原狀。
放在同一個 row 裡，「不留半截」是**寫或不寫**，而不是一段要記得回滾的兩步。

狀態碼：提問空白 `400`、對話不存在 `404`、今日額度用盡 `429`、助手沒回應或逾時 `503`、
其餘讀寫失敗 `502`。

### 費用感

用 `claude-opus-5`（$5 / $25 每百萬 token）、`effort=low`，一輪對話大約 input 6k、output 600，
約 **$0.045 一輪（新台幣 1.4 元）**。System prompt 與工具定義是固定不變的位元組並下了快取斷點，
重複問答時那一段以一折價計。每日額度 300000 對應每天約新台幣 50 元的天花板。

## 專案結構

```
cmd/
├── server/
│   ├── main.go             進入點：載入設定、開資料庫、啟動
│   ├── dependencies.go     組裝根：由下往上註冊每個功能
│   ├── repositories.go     所有 repository，各建一份
│   ├── proxies.go          所有外部資源的 proxy，各建一份
│   ├── background_jobs.go  這台分身要跑哪些背景工作
│   └── serve.go            對外服務與有序關機
└── migrate/                migration 指令：把 entity 定義同步進資料庫

internal/
├── <feature>/              一個業務功能一個資料夾，例如 kcandle、backtest、strategybot
│   ├── entity.go           資料表的欄位，沒有業務邏輯
│   ├── domain.go           業務規則與計算（XxxDomain）
│   ├── dto.go、vo.go       進出的資料、不可變的值
│   ├── repository.go       這個功能需要的介面；mock 產生在旁邊的 repository_mock.go
│   ├── usecase.go          用例
│   └── delivery.go         HTTP 路由與請求格式
├── job/                    背景工作：一工作一檔，統一由 JobScheduler 啟動與停止
├── config/                 環境變數的讀取、預設值與驗證
├── domainerror/            跨功能共用的錯誤
├── testsupport/            多個功能的測試共用的準備程式
├── utilities/              純技術工具
└── infrastructure/
    ├── binance/            幣安行情、下單與金鑰驗證的呼叫與電報格式正規化
    ├── claude/             行情助手的呼叫
    ├── fugle/              台股行情的呼叫與電報格式正規化
    ├── marketrouting/      依市場把呼叫分給對的行情來源
    ├── postgres/           GORM 連線、schema migrator 與 repository 實作
    ├── security/           密碼、token、密文封存與隨機識別碼
    ├── telegram/           送出推送訊息
    ├── venuehttp/          行情來源共用的連線與請求節拍
    └── yaegi/              指標算式的執行環境（內嵌直譯器與白名單）

tools/singleuse/            CI 檢查：只被一處使用的 private function
postman/                    API 的 collection 與 environment
```

一個檔案混了幾種職責時，依職責拆成 `<職責>_<角色>.go`（例：`sizing_domain.go`），所以不是每個功能都剛好是上面這幾個檔案。
依賴方向一律指向功能資料夾；裡面的用例與規則不認識 GORM 或任何 SDK。每個功能負責什麼、誰可以 import 誰，見
[架構檔](.claude/rules/architecture/go-package-by-feature.md)。

## 新增資料表（Code First）

1. 在該功能的 `internal/<feature>/entity.go` 定義 entity struct 與 `TableName()`。每個欄位寫明 `column:`，索引與外鍵寫明名稱，
   存成 JSON 的內容每個欄位寫明 `json:`。
2. 到 `internal/infrastructure/postgres/schema_migrator.go` 的 `migratedEntities` 補上它。
3. 同一個資料夾的 `schema_pins_test.go`，在 `persistedEntities` 也補上它。這份清單靠人維護，漏了就沒有測試檢查它的名稱有沒有寫明。
4. 需要讀寫時，在該功能的 `repository.go` 定義介面，實作放 `internal/infrastructure/postgres/`，並加進 `cmd/server/repositories.go`。
5. 執行 `make migrate`，GORM 自動同步 schema。沒有測試會連資料庫，所以要自己對一個真的 PostgreSQL 確認結果。

**不手寫 SQL 字串、不手寫 DDL、不從既有 DB 反向產生模型。**

## 新增可 mock 的介面

1. 介面放在**用到它**的功能的 `internal/<feature>/repository.go`，以能力命名，前面加 `I`。
2. 這個功能還沒列在 `.mockery.yml` 的 `packages` 時補上，寫 `all: true`。
3. 執行 `make mock`，把產生的 `repository_mock.go` 一起 commit。
4. 在組裝根（`cmd/server/dependencies.go`）把實作交給用例的建構子。

mock 的名稱是介面名去掉 `I`，前面加 `Mock`：

```go
package stock

type IStockProxy interface {
	Fetch(symbol string) (StockQuote, error)
}
```

測試裡這樣用，每個預期都寫明次數：

```go
stockProxy := NewMockStockProxy(t)
stockProxy.EXPECT().Fetch("2330").Return(quote, nil).Once()
```

## 新增背景工作

以 `internal/job/k_candle_summary_job.go` 為範本：

1. 工作要做的事寫成某個功能的用例；`internal/job/` 只管什麼時候跑。
2. 在 `internal/job/repository.go` 定義它需要的介面，執行 `make mock`。
3. 新增 `internal/job/<工作>_job.go`，型別以 `Job` 結尾，內嵌 `*repeatingRound`。全系統只該跑一份的用 `newRepeatingRoundOnDuty`
   （只在值班分身上跑），每台分身都要跑的用 `newRepeatingRound`。一輪失敗只記錄，不中斷其他工作。
4. 間隔在 `internal/config/` 讀環境變數，並補進 `.env.example`、上方的「環境變數」表與 `internal/config/every_setting_test.go`。
5. 在 `cmd/server/background_jobs.go` 組出它並加進清單；間隔可以用 `0` 停用的，大於零才加。

## 自訂指標計算

送出交易標的、要吃**多粗**的 K 線、要**幾根**、算到**哪個時間為止**，
算式產出的**指標值種類**，以及一段算式：

```bash
curl -X POST localhost:8080/indicator-calculations -H 'Content-Type: application/json' -d '{
  "symbol": "BTCUSDT",
  "aggregationInterval": "1h",
  "candleCount": 4,
  "endTime": "2026-08-29T09:00:00Z",
  "resultType": "float",
  "script": "package main\nimport \"indicator\"\nfunc Calculate(data []indicator.KCandle) map[string]float64 {\n sum := 0.0\n for _, c := range data { sum += c.Close }\n return map[string]float64{\"ma\": sum / float64(len(data))}\n}"
}'
# {"symbol":"BTCUSDT","interval":"1h","usedCandleCount":4,
#  "openTimes":["2026-08-29T05:00:00Z","2026-08-29T06:00:00Z","2026-08-29T07:00:00Z","2026-08-29T08:00:00Z"],
#  "resultType":"float","values":{"ma":115}}
```

**這三樣都不記在策略腳本身上。** 一支策略腳本只記著名稱、算式與指標值種類——
要多粗、要幾根、算到什麼時候，是**這一次執行**的事。所以同一支「二十根均線」
可以在一小時的刻度上看一次、再在一分鐘的刻度上看一次，不必存成兩支。

| 欄位 | 省略時 | 說明 |
| :--- | :--- | :--- |
| `aggregationInterval` | `1m` | 六選一：`1m`／`5m`／`15m`／`1h`／`4h`／`1d`，與彙總查詢共用同一組刻度 |
| `candleCount` | 必填 | 要幾根**彙總後**的 K 線；一小時 × 24 與一分鐘 × 1440 都是回看一天 |
| `endTime` | 現在 | 算到哪個時間為止；**指向未來時視同現在**，不拒絕 |

回覆多帶三樣：`interval`（這次實際用的刻度）、`usedCandleCount`、
以及 `openTimes`——**這次餵給算式的每一根從哪裡開始**，由早到晚。
`floatList` / `boolList` 的第 n 個值就對應 `openTimes` 的第 n 個，
所以要把一條線畫回圖上，不必自己從刻度與根數反推是哪幾根。

**指標值種類**（`resultType`）決定算式要回傳什麼形狀，五選一，**省略等同 `float`**：

| `resultType` | 算式要回傳 | 回應中的值長這樣 | 適合 |
| :--- | :--- | :--- | :--- |
| `float`（預設） | `map[string]float64` | `{"ma":115}` | 一個數字的指標，如均價 |
| `floatList` | `map[string][]float64` | `{"line":[110,112,115]}` | 一整條線，如逐根均線 |
| `bool` | `map[string]bool` | `{"crossed":true}` | 是非題，如黃金交叉發生了嗎 |
| `boolList` | `map[string][]bool` | `{"red":[true,false,true]}` | 逐根的是非，如每根是否收紅 |
| `signal` | `indicator.Signal` | `"signal":"buy"`（頂層，`values` 為空） | 一個買賣信號，回測用；`回測一律以這種種類執行` |

`signal` 種類的算式回傳 `indicator.Signal`，值只能是 `indicator.Buy` / `indicator.Sell` /
`indicator.Hold`——沒有第四種、也不能自己組一個。信號沒有指標名稱，直接以頂層 `signal` 欄位回傳。
方向沒設定、或設成三者以外，都是**算式的問題**（`422`）。

**一次計算只有一種**：同一次算出的所有指標都是同一種。要不同種類就分兩次算。

**算式的形狀**固定為（`map` 的值型別跟著 `resultType` 走）：

```go
package main

import "indicator"

func Calculate(data []indicator.KCandle) map[string]float64 {
    // 你的運算
}
```

算式回傳的形狀與宣告的種類不符時，會被當成**算式的問題**（`422`）擋下，
訊息會告訴你宣告的是哪一種、`Calculate` 該長什麼樣。

`indicator.KCandle` 有：`Symbol`、`OpenTimeUnixSeconds`、`Open`、`High`、`Low`、
`Close`、`Volume`、`QuoteVolume`、`TakerBuyBaseVolume`、`TakerBuyQuoteVolume`。

**合約算式**（`POST /contract-indicator-calculations`，策略腳本的 `marketDataKind` 為 `contractKCandle`）的形狀：

```go
func Calculate(data []indicator.ContractKCandle) map[string]float64 {
    last := data[len(data)-1]
    // last.Close、last.Volume……與現貨同名；last.KCandleVo 是內嵌的那一根現貨形狀
    // last.Mark.Close、last.Index.Close、last.PremiumIndex.Close（indicator.PriceLine）
    // last.FundingRate、last.FundingSettledInBar、last.OpenInterest……
}
```

- **資金費率**是結算時間早於這一格收盤的最近一次結算的費率；兩次結算之間每一格都延續上一次的費率，
  `FundingSettledInBar` 才說這一格內真的有結算（含起點、不含收盤那一刻）。一格內多次結算取最後一次。
- **持倉統計**是收盤前最近的一筆，但必須夠新：不比五分鐘細的格子要落在格內，一分鐘的格子要落在收盤前五分鐘內；不夠新就是零。
- **沒有值一律為零**：指數價格出現之前的舊合約 K 線、第一次結算之前、沒錄到持倉統計的時段。
- 策略腳本的 `marketDataKind` 建立後不得更換；指名一支吃另一種行情的策略腳本做計算回 `400`。

**幾條規則**

- **只採用走完的刻度區間。** 還在走的那一格不會被讀進來——它裝了一半，
  算出來的值會隨著時間自己變。`endTime` 剛好落在格子邊界上時，前一格已經走完，**要用**。
  這條**不分現在與過去**：`endTime` 指向去年某個時刻時，它落入的那一格同樣還沒走完。
  一分鐘刻度下，這剛好就是「排除最新一根」；一小時刻度下，它排掉的是一個只走了 35 分鐘的小時。
- `data` 依起始時間**由早到晚**排列，每一格一根，起始時間是**那一格的起點**（不是格子裡任何一根 K 線的）。
- **沒有資料的刻度區間不產出那一根**，也不補洞、不沿用前一格；有一根 K 線就算數，不要求裝滿。
- 回傳是**一組「名稱 → 值」**，值的形狀由 `resultType` 決定，放幾個由你決定；回空的也算成功，`floatList` / `boolList` 下某個名稱給空的一串也算成功。
- 單次最多用 `KCANDLE_QUERY_MAX_RESULTS` 根**彙總後**的 K 線，且不得為零或負數；與一根多粗無關。
- 走完的格子湊不滿要求的根數，會拒絕並告訴你**實際湊得出幾根**——
  十二根的二十根均線一樣算得出一個數字，而那個數字錯得看不出來。
- **「這支算法至少需要幾根」由算式自己把關**（`len(data)` 不夠就讓它失敗）。系統不替算式猜。

**算式能用什麼**

只有**純運算**：四則運算、比較、迴圈，加上 `math` 與 `sort` 兩個套件。
`os`、`net/http`、`time`、亂數一律 import 不到——這是白名單擋的，也是為了讓同一批 K 線
跑兩次結果必定相同。想放寬只要改
`internal/infrastructure/yaegi/indicator_script_runner.go` 裡的白名單一處（現貨與合約算式共用）。

**回應狀態**

| 狀況 | 狀態碼 |
| :--- | :--- |
| 成功（含空的結果） | `200` |
| 根數不對、K 線不夠 | `400` |
| 算式跑不動（無法解讀、執行失敗、越權） | `422` |
| 資料庫讀取失敗 | `502` |
| 算式隔間全數忙碌，等不到空位（body 帶 `compartmentsBusy: true`，稍後再試） | `503` |

**算不完會被砍掉。** 超過 `INDICATOR_SCRIPT_TIMEOUT_SECONDS`（預設 40 秒）即中止，
回 `422` 並告知逾時；被放棄的算式不會繼續佔用資源。算式隔間另有同樣長度的處理器時間上限，
就算服務自己的計時失靈，作業系統也會把它收掉。

## K 線自動抓取

把交易標的加進**觀察清單**（`POST /watchlist`）之後，系統會自己把 K 線抓回來，不必手動餵。
清單由系統自己保管，**每一輪開始前重讀一次**——所以改完最多等一輪（一分鐘）就生效，不必重開。
進行中的那一輪照它開始時的清單跑完。

**啟動時**先回補：每個交易標的從「最後一根的下一根」補到現在，最多往回
`KCANDLE_INGESTION_BACKFILL_LOOKBACK_HOURS` 小時。**回補全部跑完**才開始定時抓取——
兩邊同時跑會互相覆蓋同一根。

**之後每分鐘**一輪，每輪取回最近 `KCANDLE_INGESTION_ROUND_CANDLE_COUNT` 根**已收完**的
K 線。取多於一根有兩個用處：吸收行情來源事後修正的數字，以及自動補回上一輪失敗漏掉的。
重複的一律覆蓋，不會產生第二根。

**間隔沒有設定值**，固定一分鐘。它直接取自 K 線本身的長度，設成別的值會有 K 線永遠抓不到。
要停掉只有兩條路：`BACKGROUND_JOBS_ENABLED=false`，或觀察清單留空。

幾條刻意的行為：

- **進行中那一根不存。** 它的數字還會變，而且指標計算本來就不採用還在走的那一格。
- **各交易標的彼此獨立。** 一個取不到資料不影響其他，也不用人管——一分鐘後下一輪自然重試。
- **違反 K 線規則的逐根跳過。** 同一批其他合規的照常存入，並留下紀錄指出是哪一根、哪條規則。
- **只在出事時留紀錄。** 正常的輪次不寫任何東西。

換行情來源就是實作 `IMarketDataProxy` 再改組裝根一行，其餘一律不動。

## Postman

`postman/` 底下有一份完整的 collection 與一份本機環境檔。

```
postman/go-trading.postman_collection.json
postman/go-trading.postman_environment.json
```

**可以整包按順序跑**（Postman Runner 或 Newman）：

```bash
newman run postman/go-trading.postman_collection.json \
       -e postman/go-trading.postman_environment.json
```

二十五個資料夾、514 個請求、926 條斷言，含成功路徑與每一種被拒絕的情形。回測送出後先回一筆輪次，緊接著的「看成績單」請求以 `waitSeconds=60` 等它結束再驗成績單，所以整包照順序跑也不會碰到每人同時上限。
其中**永續合約 K 線**一個資料夾就佔 24 個請求 40 條斷言，可以單獨跑：

```bash
newman run postman/go-trading.postman_collection.json \
       -e postman/go-trading.postman_environment.json \
       --folder "永續合約 K 線"
```

**整包跑不過是正常的，而且不是程式壞了。** 需要登入的那一大半會回
`403 帳號尚未開通`——新建立的使用者一律待開通，而放行只在系統之外做
（見上方「帳號開通」）。所以要整包綠，得先開通 collection 建立的那位使用者。
行情那幾個資料夾的改動（新增、補齊、同步、追蹤名單）也要登入，單獨跑之前先讓 `accessToken` 帶著一位已開通使用者的憑證。

**兩個設計上的選擇：**

- **時間在執行當下算出來。** 所有起始時間由 collection 的 pre-request script
  對齊到一分鐘刻度、且一定落在過去，所以不會有寫死的日期過期。
- **CRUD 一律用 `TESTONLY` 這個交易標的**，刻意避開自動抓取的觀察清單，
  測試資料不會跟真實行情互相干擾。收尾資料夾會清掉自己建立的東西，
  所以整包可以重複跑。
- **觀察清單那一組會真的打到行情來源**（加之前要先確認代號存在）。
  沒設 `TAIWAN_STOCK_API_KEY` 時，那幾個請求會回 `502` 而不是 `204`——
  那是設定沒給，不是程式壞了。
- **合約那一組也會真的打到幣安合約場所**，而且其中一條刻意驗真實資料：
  「回補回來的合約 K 線帶著標記價格與成交筆數」斷言標記價格四欄都是正數、
  量不是標記那份的佔位零、成交筆數是正整數。前面那些驗的是規則，
  這一條驗的是**真的從合約場所拿回了現貨沒有的東西**。
- **合約的 CRUD 用 `CONTRACTTESTONLY`**，與現貨的 `TESTONLY` 分開，
  兩邊的測試資料不會互相干擾。

**新增或修改路由時，這份 collection 要同步更新。**

> **抓取本身沒有任何端點**：什麼時候跑、跑多久是背景工作的事，從外面碰不到。
> 能從外面改的只有**要抓哪些**（`POST /watchlist`、`DELETE /watchlist/{symbol}`）。
> 要看它做了什麼請看伺服器的執行紀錄。

## 兩個市場

系統認得兩個市場，每個交易標的登錄時就記著自己屬於哪一個。**不從代號長相猜**——
台股的 ETF、權證、興櫃有英數混合的代號，而加密貨幣的代號格式根本沒有規則，
用猜的等於埋一條「有一天會猜錯而且沒有人會發現」的規則。

|  | 加密貨幣 | 台股 |
| :--- | :--- | :--- |
| 交易時段 | 全天候 | 台北時間 09:00–13:30，週一至週五 |
| 同時跟得動幾檔 | 不設限 | 五檔（行情方案的限制） |
| 即時跟盤怎麼開 | **有人在看才跟**，最後一個人離開就停 | **固定跟觀察清單中最早登錄的那幾檔**，沒人看也照跟 |
| 成交額、主動買入量、主動買入額 | 有 | **沒有這一項**（不是零） |

台股那三格是**空的**，不是 `0`。零是一個合法的成交數字——某一分鐘真的可以一筆都沒成交——
把「這個市場沒有這一項」也寫成零，日後有人拿成交額寫一支指標，
台股會算出一串看起來合理、實際上全錯的數字，而且不會有任何地方報錯。

## 永續合約自成一條路徑

系統認得的加密貨幣行情有**兩種**：現貨與**永續合約**。它們從來源到儲存**零交集**——
兩張表、兩份追蹤名單、兩組設定、兩串同步輪次編號、兩個獨立的請求額度。

**分開不是偏好，是兩件事逼出來的。**

第一，**同一個代號在兩個場所是兩種不同的商品**。BTCUSDT 現貨與 BTCUSDT 永續合約
價格不同、成交量不同、歷史長度也不同，而 K 線以「交易標的 ＋ 起始時間」唯一辨識。
共用一張表的話，每分鐘那一輪會**安靜地互相覆蓋**：不報錯、不衝突，最後留下的那一根
來自哪一邊只看誰後寫。這與上面「切換 K 線長度時要先清掉舊資料」是同一種失敗。

第二，**合約 K 線帶著標記價格，而現貨沒有這個概念**。標記價格是市場用來判定一筆槓桿
部位撐不撐得住的參考價；現貨沒有借錢，就沒有東西需要被標記。那不是「某個市場不提供
的一項數字」（像台股的成交額），是一件在現貨那邊**不存在**的事。

|  | 現貨 | 永續合約 |
| :--- | :--- | :--- |
| 交易時段 | 全天候 | 全天候（**永不推定休市**） |
| 標記價格 | **沒有這個概念** | 每一根都有，**不得留白** |
| 成交筆數 | 不記 | 每一根都記（零是合法值） |
| 指數價格、溢價指數 | 沒有 | 每一根都有；溢價指數**可以是負的** |
| 每一根要問幾次來源 | 一次 | **四次**（價量、標記價格、指數價格、溢價指數），依起始時間對齊 |
| 欄位可不可以留白 | 成交額等三項可以（遷就不提供的市場） | **每一欄都不可以**（只有一個來源，而它每一項都給）。唯一的例外是指數價格與溢價指數出現之前存下的舊 K 線 |
| 代號宇宙 | 約 3700 個 | 約 900 個，其中**四百多個只有合約才有** |

### 一根合約 K 線由四份資料合成，缺一不存

價量、標記價格、指數價格、溢價指數是**分四次**向來源問的，依起始時間對齊成一根。
呼叫端只發一次請求——問了四次、對齊、丟掉佔位的零，全部藏在來源那一層。

**某一分鐘的任何一份沒問到，那一根就整根不存**，跳過並留下紀錄，同批其他完整的照常
存入。一根沒有標記價格的合約 K 線，缺的正是它與現貨 K 線唯一的差別。而它走的是既有
「違反規則的逐根跳過」那條路——**抓取流程一個新分支都沒有長出來**。

> 標記價格那份答案會把成交量、成交額、主動買入量一併填上零。**那是佔位，不是數字**：
> 一分鐘真的可能一筆都沒成交，照抄會造出沒有人分得出真假的假 K 線。它們在唯一知道
> 這件事的地方（來源那一層）被丟掉，只採用那四個價格。

### 合約的可用歷史，比 K 線的歷史短

**一根合約 K 線要兩份資料都齊才存得下來，而標記價格的歷史比價量的短。** BTCUSDT 永續的
價量回得到 2019 年 9 月，標記價格卻要到 **2019 年 12 月底**才開始有——中間那三個多月，
系統抓得到價量、卻永遠存不成合約 K 線。

這不是壞掉，是「缺一不存」的直接結果，而且輪次會照實說：那一段的**新增為 0、跳過數很大**，
狀態仍然是走完（succeeded）。要合約 K 線就從標記價格開始有的那天算起。

同一件事還有一個副作用：**那幾天永遠湊不滿一整天**，所以「已經齊全的那幾天連問都不問」
這條捷徑在那一段永遠不會生效——每次同步涵蓋到它，都會再問一次。代價是請求數，不是正確性。

### 代號會踩到的坑

現貨叫 `SHIBUSDT`、合約叫 `1000SHIBUSDT`，**價格差一千倍**（`1000000BOBUSDT` 差一百萬倍）。
系統視為**兩個毫不相干的標的**，不做任何換算、不建立任何關聯。抓錯不會報錯，圖也畫得出來。

合約的代號目錄**不接受只問一個代號**：帶了不存在的代號，它一樣回整份目錄與一個正常的
成功。所以合約的代號確認不能沿用現貨那套靠「被拒絕」判斷的做法，必須在整份目錄裡逐一比對。

### 指數價格與溢價指數出現之前存下的合約 K 線

它們**原封保留**，查得到；那兩組價格回 `null`——意思是「存下來的時候還沒有這一項」，不是零。
判斷一天齊不齊時**只算四份都有的**，所以一段歷史同步涵蓋到那些舊的日子會重問那一天，
**只把缺的兩組補上**，每一根原有的數字一個都不動。每分鐘那一輪與回補不回頭處理它們。

### 合約還有三種不是 K 線的資料

它們長得不一樣、節奏不一樣，所以**各有各的家、各有各的一輪**，彼此失敗互不牽連：

| 資料 | 是什麼 | 多久一輪 | 加入追蹤名單時 |
| :--- | :--- | :--- | :--- |
| **資金費率結算** | 每到結算時間點，多空之間收付一次；費率正負零都合法 | 每小時，接著上一筆問 | 補齊**上市第一天起**的完整歷史 |
| **持倉統計** | 持倉量、多空人數比、大戶多空持倉比，三份對齊成一筆，缺一不存 | 每五分鐘，接著上一筆問 | 補**最近三十天**——來源只留這麼久 |
| **交易規格** | 價格跳動、數量步進、最小下單量、最小名目、維持保證金率（最小那一級）、強平手續費率、結算間隔 | 每天刷新，系統認得的每一檔都刷 | 跟確認代號的同一份答案一起記下 |

**為什麼不塞進合約 K 線。** 資金費率一天只有幾筆，填進每一根就分不出哪一根才是真的結算；
持倉統計五分鐘一筆、只留三十天，三十天以前的 K 線那幾欄會永遠空著；交易規格是標的的屬性，
每分鐘存一次是在重複同一個值。

**持倉統計要持續錄。** 來源只回答最近三十天，今天不錄的就永遠沒有了。那一輪停用或系統停機多久，
中間就缺多久——這是來源的限制，不算失敗。

### 完整的維持保證金分級要帳戶金鑰

交易規格裡的維持保證金率只是**最小那一級**，公開資料就有。部位越大比例越高，而完整的每一級
（名目範圍、維持保證金率、速算額、最高槓桿）**來源只肯告訴帳戶本人**——所以要設定
`CONTRACT_ACCOUNT_API_KEY` 與 `CONTRACT_ACCOUNT_API_SECRET`，而且**只需要讀取權限**。

- 有金鑰：啟動時抓一次、之後每天刷新、加入追蹤名單時也抓一次；一次問回所有合約，只存已登錄的。
- 沒有金鑰：不抓、不報錯、那一輪不跑，其餘一切照常。
- 每個標的**整組替換**；某個標的的分級說不通（重疊、亂序、數字不合理）時**只有它**保留原本的。
- 一筆部位的維持保證金＝名目 × 那一級的維持保證金率 − 那一級的速算額。

### 合約策略機器人

策略機器人分成**現貨機器人**與**合約機器人**兩種，共用 `/strategy-bots` 這一組入口，
由機器人的 `marketDataKind` 區分（`kCandle`／`contractKCandle`，建立時沒給即 `kCandle`）：

- **行情種類建立後不得更換**：修改時沒給即維持，給另一種即拒絕（要換請另建一台）。
- **只能引用行情種類相同的交易策略**：現貨機器人引用 K 線交易策略，合約機器人引用合約交易策略。
- **合約機器人的標的必須在合約追蹤名單上**（`/contract-watchlist`），存檔時檢查；之後被移出不回頭作廢，
  行情不再進來時那一輪跳過、維持執行中。
- 每一輪用**合約指標計算**讀合約行情格，參考價是最後一根一分鐘合約 K 線的收盤價（最新價）。
- 訊息開頭依合約交易模式說 **做多／做空／平多／平空**，標的後標出「永續合約」並寫出交易模式。
- 部位規劃多一個 `positionPlan.leverage`：留白或零即一倍、小於一拒絕、超過標的最高那一級拒絕（沒有分級時不擋）；
  現貨機器人照舊拒絕大於一倍的槓桿。
- **建議部位照合約重演同一套開倉規則算**（以參考價為進場價、不計手續費與滑點）：
  - 數量照數量步進往下取整，保證金與名目照取整後的數量重算；止損止盈價對齊價格跳動單位，做空時止損在上。
  - 交易所不收（數量低於最小下單量、名目低於最小名目、名目那一級最高槓桿低於機器人的槓桿）時只說不收與原因。
  - 預估強平價用名目所在那一級的維持保證金率與速算額（沒有分級時用交易規格最小那一級並說明）；
    止損在預估強平價之外時警告「還沒到止損就會先被強制平倉」。
  - 資金費率成本以最近一次結算的費率估算每次結算付或收多少，標明是估算；還沒有結算紀錄時說沒有。
  - 合約標的還沒有交易規格時照舊建議、不取整不估強平，並說明原因（強平警告退回「停損距離 × 槓桿 ≥ 100%」）。
  - 只在合約機器人真的要建議部位的那一輪才讀交易規格、分級與資金費率。
- `GET /strategy-bots/{id}/runs`：合約那一輪有建議時多回 `suggestedDirection`（`long`／`short`）、
  `suggestedLeverage`、`suggestedNotional`；現貨那一輪與交易所不收的那一輪不回。
- `GET /strategy-bots?marketDataKind=contractKCandle` 只列合約機器人；不給即全部。
- 同時執行中的上限（每人 10 台）現貨與合約合併計算。

### 策略機器人的資金分配

- `positionPlan.capital` 是**整台機器人的總金額**；合約機器人指的是**保證金**，名目＝保證金 × 槓桿。
- 每個監聽標的有一個**分配比例**（`watchedSymbols[].allocationPercentage`，單位 %），只能用 總金額 × 分配比例 ÷ 100（不取整）；
  倉位大小模式（全押／百分比／固定金額）在那一份裡照舊運作。用不到的份額不借給別的標的。
- 建立／修改時以 `positionPlan.capitalAllocations: [{ "symbol", "allocationPercentage" }]` 給（選填）：
  每個監聽標的恰好一次、大於 0、不超過 100、最多兩位小數、合計不超過 100（剩下的不動用），否則 `400`。
- 沒給：建立時平均分配（100 ÷ 標的數，無條件捨去到兩位小數，零頭不分配）；修改時監聽標的與原本相同（順序不論）就保留原本的，否則平均分配。
- 建議部位訊息在分配不是 100% 時多一行「資金分配 X%：總金額 T 中的 A」；合約自動下單開的就是建議部位上的那個數量。
- 升級時只盯一個標的的機器人分配 100%，盯好幾個的平均分配；擁有者設過的合法分配不會被改。

### 什麼還沒做

合約機器人的建議部位不含手續費與滑點，預估強平價以最新價為進場價。

### 回測是背景工作，結果是一筆輪次

四個重演入口送出後只回一筆**回測輪次**：`queued` → `running` → `succeeded`｜`failed`｜`cancelled`，終態不再變。
排隊依送出先後、不分使用者；每台分身同時跑 `BACKTEST_RUN_WORKER_COUNT` 筆，以 `FOR UPDATE SKIP LOCKED`
認領，一筆只被一台跑。分身倒下時，它手上進行中的輪次由活著的分身清掃成失敗「被重新啟動打斷」，排隊中的不受影響；
正常關機時手上的輪次也收成同一句。重演在區間起點之前先讀腳本宣告的回看根數（沒宣告用
`BACKTEST_DEFAULT_WARMUP_BAR_COUNT`）當暖機，第一筆交易可以發生在區間第一天；暖機那一段不交易、不入成績單。
交易日誌的實盤 vs 回測與行情助手的回測仍當場算、不留輪次。

### 短線重演的三個選項（現貨與合約都有）

四個重演入口（`/backtests`、`/trading-strategies/{id}/backtests`、`/contract-backtests`、
`/trading-strategies/{id}/contract-backtests`）都另收：

- `fillTiming`：`close`（預設，說信號的那一格收盤成交）或 `nextOpen`（下一格開盤成交；最後一格的信號不成交；
  開倉那一格起就判出場價位；合約在那一格開盤那一刻的資金費率結算不收付給剛開的倉）。
- `slippagePercentage`：每一次成交往不利方向偏幾個百分點（買貴、賣便宜），選填、留白即不計，0 到 100；
  止損止盈價從偏過的進場價量起，估值不偏。現貨與合約同一套規則、同一句拒絕（指向 `slippage`）。
- `validationStartTime`：切出**調參段**與**驗證段**。回應多 `inSample` 與 `validation` 兩份同形狀的結果，
  兩段各自從初始資金、空手重演；算式在驗證段看得到驗證起點以前的歷史。只信驗證段。

成績單另有 `profitFactor`、`expectancy`、`averageHoldingSeconds`、`maximumConsecutiveLossCount`、
`costToGrossProfitRatio`（不適用時為 `null`；只算已平倉交易；合約的資金費用不算成本）。

成績單（整段、調參段、驗證段各算一次）也有**風險調整後報酬** `sharpeRatio`、`sortinoRatio`、`calmarRatio`，
用完整、沒有抽樣的資金曲線算：每一個 UTC 日曆日取最後一根收盤後的權益當日終權益，第一天從初始資金算起，
沒有 K 線的日子不算一天。無風險利率與目標報酬都是 0；夏普用樣本標準差，索提諾的下行偏差除以全部天數；
卡瑪＝複利年化報酬 ÷ 成績單上的最大回撤（帳戶歸零以下視為 −100%）。年化天數：台股 252，加密貨幣與合約 365，
沒登記市場的現貨標的當加密貨幣。每日報酬少於 2 個、或分母為 0 時該格為 `null`（不是 0，也不會是無限大）；
這個功能之前存下的輪次成績單沒有這三格，讀起來一樣是 `null`。期間太短時年化數字不穩定。

每一張成績單（四種重演皆然）也帶**買進持有對照** `buyAndHoldTotalReturnRate`、`buyAndHoldMaximumDrawdown`、`excessReturn`：
同標的、同期間、同初始資金，在那一段的**第一個成交時刻**（收盤成交＝第一格收盤；下一格開盤成交＝第二格開盤）全押做多、
抱到最後，以每格收盤計值。付與策略全押同樣的進場成本與滑點，**出場成本不預扣**；不跟倉位大小模式與交易模式；
合約為一倍做多，不收付資金費率、不判強平、不套交易規格。`excessReturn`＝（策略最後值多少 − 對照線最後值多少）÷ 初始資金，
與 `totalReturnRate` 同一個單位（`-0.05` 即落後 5 個百分點）。這個功能之前存下的輪次成績單**沒有這三個鍵**（不是 `null`、不補算）。

### 合約重演怎麼算

- **逐倉**：每一注有自己的一筆保證金，最多賠光它；名目 ＝ 保證金 × 槓桿。
- **一格裡的順序**：先收付這一格的資金費率結算（改動保證金與強平價）→ 開盤的標記價格已越過強平價就強平 →
  開盤的成交價已越過止損就以開盤價止損 → 盤中止損與強平誰離進場價近誰先 → 止盈 → 這一格的信號（收盤成交，套滑點）。
- **跳空的止損**（現貨與合約）：成交在開盤價與止損價中對倉位較不利的那一個，再套滑點；止盈仍成交在止盈價本身（再套滑點）。
- **強平價**：多倉 `(qE − M − c) / (q(1 − r))`、空倉 `(qE + M + c) / (q(1 + r))`，M 含收付過的資金費用。
- **分級沒有歷史**：重演過去用的是今天那一組，成績單的 `maintenanceMarginBasis` 會說出來。

### 收盤不是故障

台股一天開四個半小時，一天有十九個半小時是收盤的。系統認得這件事：
非交易時段那一輪對台股**直接跳過**，不去抓、**不留失敗紀錄**。
不認得的話，每天會累積兩百多筆假的失敗，真正的失敗就淹沒在裡面。

**休市日不維護名單**——一份沒人維護的假日表，會剛好在它重要的那幾天是錯的。
改由來源自己的回答推定：交易時段內來源**正常回覆卻一根 K 線都沒有**，就推定當日休市，
當日剩餘輪次跳過該市場，隔日重新判定。**來源連不上不算休市**——
「回答了但沒有東西」跟「回答不了」是這裡唯一可靠的分界，
所以壞掉的來源仍然會被記成壞掉。要整個市場的每一檔都空手而回才算數，
一檔冷門股安靜一分鐘關不掉整個市場。

### 哪幾檔有即時更新，是說得出口的

台股的行情來源同時只跟得動五檔。名額不發給「先開圖的人」——那樣搶輸的人拿到的是一張
看起來正常、其實不會動的圖，而且沒有人說得出現在到底哪幾檔是即時的。
名額按**登錄先後**發給觀察清單上的台股，所以「哪五檔」是一件可以說出口、也可以改的事
（改法就是加或拿掉觀察清單）。名額之內誰先誰後不重要——那幾檔是**同時**被跟的。

**那五檔走同一條即時通道。** 行情方案賣的是兩個數字：同時開得了幾條通道、一條通道跟得動
幾檔。免費方案是「一條、五檔」，所以名單上的每一檔都掛在同一條線上——一檔開一條會變成
四條打一條的名額，結果是連上就被踢、被踢就重連，一檔都拿不到穩定的更新。

通道是**由它承載的那份名單認出來的**。名單沒變，就是同一條線，不會有人被中斷；名單變了
（有標的加進來、被拿掉、或被擠出名額），那就是另一條線，舊的先結束、新的再開起來——方案
只准一條，先開新的會有那麼一瞬間變成兩條。重建的空窗由每分鐘一輪的自動抓取補上。

線斷掉時，**掛在它上面的每一檔**都會被告知即時更新已停止，並一起重新跟上。重試間隔以
通道為單位逐次拉長（最長 30 秒），而且只有**真的收到資料**才會回到最短——連得上卻不送
資料不算恢復。

排在名額之外的標的，觀看者照樣看得到已存入的 K 線，但會被明白告知
**它沒有即時更新**。這句話跟「即時更新斷了」是不同的兩句：斷了的意思是「等一下就會自己好」，
沒有名額的意思是「等到明天也一樣」。

## 看盤繪圖

看盤工作區畫的趨勢線、水平線、斐波那契回撤……存在服務裡：每一位使用者、每一個市場（`spot` 現貨／`contract` 合約）、
每一個交易標的各有一份**繪圖板**。同一個代號的現貨與合約是兩份；別人的繪圖板讀不到也改不到。

- **九種繪圖與點數**：`trendLine`、`ray`、`fibonacciRetracement`、`rectangle`、`dateAndPriceRange` 各 2 個錨點；
  `horizontalLine`、`horizontalRay`、`verticalLine` 各 1 個；**奇異筆** `brush` 是 2 到 200 個點依筆跡先後排列的自由曲線。
  錨點＝時間（RFC3339）＋價格（十進位字串，必須大於零）；奇異筆的點時間可以是任何時刻，不必是 K 線起始時間。
- **奇異筆只能手畫**：助手（站內助手與外掛）新增 `brush` 一律 `400`「奇異筆只能由使用者手畫，助手不能畫」，但讀得到。
- **兩個上限**：一份繪圖板最多 200 個繪圖、所有繪圖的錨點加總最多 4000 個（`CHART_DRAWING_BOARD_CAPACITY`／`CHART_DRAWING_BOARD_ANCHOR_CAPACITY`）。
- **樣式**：`color` 是調色盤名稱 `red`／`orange`／`yellow`／`green`／`teal`／`cyan`／`blue`／`indigo`／`purple`／`pink`／`gray`／`silver`（不是色碼，
  前端自己對到亮色／暗色）；`lineWidth` 1–4；`lineStyle` `solid`／`dashed`／`dotted`；`locked`、`visible`。沒給的取那一種繪圖的預設樣式
  （趨勢線、射線藍色線寬 2；水平線、水平射線、垂直線藍色線寬 1；矩形紫色；斐波那契回撤灰色；日期與價格範圍藍色；奇異筆橙色線寬 2；實線、不鎖定、顯示）。
- **來源**：`source` 是 `manual`（手畫）或 `assistant`（助手）；站內助手畫的另帶 `assistantConversationId` 與 `assistantTurnId`，外掛畫的這兩欄是 `null`。
  **來源由服務記，整份存回改不動**——帶著既有 `id` 的繪圖保留原本的來源與問答，助手畫的被使用者拖過仍是助手畫的；
  沒有 `id` 或 `id` 不認得的，一律是新的手畫繪圖、拿一個新編號。編號只在同一份繪圖板內有意義，用過不再發。
- **版本**：繪圖板每改一次版本加一（沒畫過是 `0`）。整份存回要說出根據第幾版（`revision`）；那之後若助手剛畫了線，
  回 `409`，body 是 `{"message": "...", "board": <現在那一份>}`——**不默默蓋掉助手的線**，前端拿 `board` 重新套用後再存。
- **整份存回只限網頁登入**：它可以抹掉手畫的線，所以外掛的憑證一律 `401`。外掛只能讀、新增助手繪圖、移除助手繪圖。
- **助手畫的要釘在真的 K 線上**：新增時給 `interval`（`1m`／`5m`／`15m`／`1h`／`4h`／`1d`），每個錨點的 `openTime` 必須正好是那個刻度上一根
  **存在的**彙總 K 線的起始時間（現貨看 K 線、合約看合約 K 線）。價格二選一：`price`，或 `snapTo`（`open`／`high`／`low`／`close`）
  吸附到那一根——兩個都給或都不給一律 `400`。手畫的整份存回**不**比對 K 線。
- **整批、整份生效**：任何一個繪圖不合規則（指出第幾個、哪裡不對）、超過上限，一律整份／整批拒絕，什麼都不寫。
- 繪圖不涉及錢，助手的新增與移除**直接生效**，不走待確認修改。

```bash
curl localhost:8080/users/me/chart-drawings/spot/BTCUSDT -H "Authorization: Bearer $TOKEN"
# {"market":"spot","symbol":"BTCUSDT","revision":0,"drawings":[]}

curl -X POST localhost:8080/users/me/chart-drawings/spot/BTCUSDT/assistant-drawings \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"interval":"1h","drawings":[{"kind":"horizontalLine","anchors":[{"openTime":"2026-10-19T08:00:00Z","snapTo":"low"}]}]}'
# 201 {"revision":1,"addedDrawings":[{"id":1,...,"source":"assistant"}]}

curl -X DELETE "localhost:8080/users/me/chart-drawings/spot/BTCUSDT/assistant-drawings" -H "Authorization: Bearer $TOKEN"
# {"revision":2,"removedCount":1,"removedDrawingIds":[1]}
```

## 預設交易標的

`make migrate` 除了建立資料表，還會把**預設交易標的**（`BTCUSDT`、`ETHUSDT`）登錄進
`TradingSymbols`，讓操作介面的交易標的選單在第一批 K 線抓回來之前就有東西可挑。

登錄前會先讀出已經登錄了哪些，**只寫還沒有的那些**，並印出這次新登錄了哪幾個：

```
migration applied to 2 table(s): KCandles, TradingSymbols
default trading symbols: registered 2 new (BTCUSDT, ETHUSDT)
```

重跑幾次都安全，第二次起會說 `already registered, nothing to add`。

## 切換 K 線長度時要先清掉舊資料

**K 線長度改了，既有的 K 線就得清掉，而且要在啟動新版之前清。** 系統不會自己做這件事。

理由是舊資料留著比刪掉危險：一根涵蓋五分鐘的 K 線和一根涵蓋一分鐘的，欄位、形狀、
起始時間刻度**完全相同**，分不出來。混在一起之後，指標計算與回測會把兩者當成同一種東西，
算出來的數字沒有人看得出是錯的。

順序不能反：

```bash
# 1. 停掉 server（Ctrl+C 或 SIGTERM）
# 2. 清掉 K 線——只清這一張，其他資料不要動
docker exec postgres psql -U postgres -d go_trading -c 'TRUNCATE "KCandles";'
# 3. 用新版啟動
make start
```

啟動回補會依 `KCANDLE_INGESTION_BACKFILL_LOOKBACK_HOURS`（預設 24 小時）把新長度的
K 線重新抓回來，不需要別的動作。**回補上限之外的歷史資料是真的沒了**——本專案不以長期
留存歷史為目的，判斷依據本來就只用到回補上限內的資料；真要留就自己先備份。

交易標的、策略腳本、使用者都存在別的資料表，不受影響。

預設清單寫在 `internal/tradingsymbol/usecase.go` 的 `defaultTradingSymbols`，
目前不可用環境變數設定。

## 開發規範

架構、命名、測試、風格規範全部寫在 [`.claude/rules/`](.claude/rules/)，
入口是 [`CLAUDE.md`](CLAUDE.md)（情境 → 該讀哪一份規則）。

動工前至少讀這三份：

- [architecture/go-package-by-feature.md](.claude/rules/architecture/go-package-by-feature.md) — 東西該放哪裡
- [naming.md](.claude/rules/naming.md) — 東西該叫什麼名字
- [code-style.md](.claude/rules/code-style.md) — 程式碼、註解與給人看的文字怎麼寫

commit 前請自行跑過：

```bash
go build ./... && go vet ./... && go test ./... -race
golangci-lint run            # 沒安裝就用 make lint
go run ./tools/singleuse
```

commit 訊息一律 **English Conventional Commits**。

## 即時跟盤

有人正在看某個交易標的時，系統就跟著那個市場，並把更新持續送給觀看者：

```
curl -N 'localhost:8080/k-candles/live?symbol=BTCUSDT'

data: {"symbol":"BTCUSDT","status":"forming","kCandle":{...}}
data: {"symbol":"BTCUSDT","status":"closed","kCandle":{...}}
data: {"symbol":"BTCUSDT","status":"stalled","kCandle":{...}}
```

每則更新的 `status` 是五者之一：

| `status` | 意思 |
| :--- | :--- |
| `forming` | 這一根還在走。**數字還會變，系統不會存它，指標計算也不會用它** |
| `closed` | 這一根走完了，這是它的最終數字。**送出的同一刻就被存進系統** |
| `stalled` | 即時更新已經停止。系統自己在重連，不需要人介入 |
| `unavailable` | 這個標的目前分不到這個市場的即時名額，除非有人改觀察清單，否則不會自己好 |
| `marketClosed` | 這個市場現在休市。開盤後會自己恢復，不需要人介入 |

後三種刻意分成三個字，因為它們要人做的事完全相反：`stalled` 要人等一下，
`unavailable` 要人去改設定，`marketClosed` 要人什麼都別做。

幾件值得先知道的事：

- **跟盤的單位是交易標的**：同一個標的無論多少人在看，系統只跟一份。
  最後一個觀看者離開就停——沒有人看的時候，跟盤買不到任何每分鐘那一輪不會補上的東西。
- **不限制同時跟幾檔的市場，跟的是觀看者要的那一個**，與觀察清單無關：
  清單管「長期要留下哪些市場的資料」，跟盤管「現在誰在看什麼」。
  **會限制的市場（台股）剛好相反**——名額由觀察清單上最早登記的那幾檔拿走，
  誰在看不影響，所以看一檔沒拿到名額的標的會收到 `unavailable`。
- **每分鐘一輪的自動抓取照常運作**，它補上沒人看時走完的每一根，
  並吸收行情來源事後對已收完 K 線的修正——兩件跟盤做不到的事。
- **即時完全不能用時，其他功能一律照常**：查詢、新增、修改、刪除、指標計算與自動抓取
  都不受影響，畫面退回原本的樣子（新資料一分鐘內出現）。

### 合約的即時跟盤

合約有自己一條即時跟盤，與現貨**完全分開**——自己的路、自己的來源連線、自己的觀看者名單；
同一個代號在現貨與合約兩邊各跟各的：

```
curl -N 'localhost:8080/contract-k-candles/live?symbol=BTCUSDT'

data: {"symbol":"BTCUSDT","status":"forming","kCandle":{...}}
data: {"symbol":"BTCUSDT","status":"closed","kCandle":{...}}
data: {"symbol":"BTCUSDT","status":"stalled","kCandle":{...}}
```

- **更新的形狀與現貨相同**：`kCandle` 是**最新價**那一份（開高低收、成交量、成交額、主動買入量），
  **不含標記價格、指數價格、溢價指數**——來源沒有這三份的即時一分鐘格，它們隨每分鐘那一輪存入的完整合約 K 線出現。
- **只跟合約追蹤名單上的**：系統不認得回 `404`；認得但不在名單上回 `409`，要先把它加進合約追蹤名單。
  只在開始看的當下檢查，看到一半被移出名單的照常看到離開為止。
- **`closed` 不代表已經存入**：一根合約 K 線由四份資料合成、缺一不存，即時只有價量那一份，
  所以走完的那一根**只給看**，由每分鐘那一輪以四份齊全存入（一分鐘內）。
- 合約永不休市、沒有名額，所以只會出現 `forming`、`closed`、`stalled` 三種。
- 節流（十秒）、靜默逾時、最長重試間隔與現貨共用 `LIVE_*` 三個設定；
  來源連線位址是合約自己的 `CONTRACT_MARKET_DATA_STREAM_URL`（預設 `wss://fstream.binance.com/market/ws`）。

## 策略腳本自己的旋鈕

一支策略腳本除了名稱、算式與指標值種類之外，還記著**它自己的參數**——
算式裡那些可以調的數字，例如均線的期數、布林通道的倍數。

```jsonc
{
  "name": "布林通道",
  "resultType": "floatList",
  "script": "...",
  "parameters": [
    { "name": "期數", "kind": "lookbackCount", "defaultValue": 20 },
    { "name": "倍數", "kind": "number",        "defaultValue": 2 }
  ]
}
```

種類只有兩種，而分成兩種**只有一個理由**——系統必須知道要拿多少 K 線：

| `kind` | 是什麼 | 系統怎麼用它 |
| :--- | :--- | :--- |
| `lookbackCount` | 大於零的**整數**，這條線要看過去多少根 | **拿所有這一種的最大值**去算要讀幾根 |
| `number` | 任何數字，含負數與小數 | 不解讀，原樣交給算式 |

算式以名字取用它們，拿到的就是那一種該有的樣子——沒有型別斷言：

```go
func Calculate(data []indicator.KCandle) map[string][]float64 {
    period := indicator.LookbackCount("期數")   // int，可以直接拿去切片
    factor := indicator.Number("倍數")          // float64
    ...
}
```

**取用一個沒有宣告的名字，這一次計算就失敗**，並指出是哪一個名字對不上。
它不會被說成「算式執行失敗」——把參數改了名卻忘了改算式，是很容易犯而且看不出來的錯，
說成算式壞了會讓人去讀錯的地方。

執行計算時：

```jsonc
{
  "symbol": "BTCUSDT",
  "candleCount": 12,          // 我要幾格有值，不是要拿幾根
  "parameters":      [ { "name": "期數", "kind": "lookbackCount", "defaultValue": 20 } ],
  "parameterValues": [ { "name": "期數", "value": 50 } ]   // 這一次改成 50
}
```

**要拿幾根不必也不能填**——它是算出來的：`要看的格數 + 最大回看根數 − 1`。
上面這個例子會去拿 61 根，算出 12 個值。沒有任何回看根數參數時就是 12 根，不多不少。

沒給值的參數用它宣告的預設值；給了一個沒有宣告的名字則整次拒絕——
安靜忽略會讓人以為調的那一格有作用，而它什麼都沒做。

> **部署提醒**：本功能新增一張資料表，部署前請執行 `make migrate`。
